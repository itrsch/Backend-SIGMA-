package service

import (
	"bytes"
	"fmt"
	"sort"
	"strings"
	"time"

	"server-room-auth/internal/model"

	"github.com/google/uuid"
	"github.com/jung-kurt/gofpdf"
	"github.com/xuri/excelize/v2"
)

type ExportTelemetryRow struct {
	SensorID    string
	SensorCode  string
	SensorName  string
	SensorType  string
	SensorValue float64
	Unit        string
	Kondisi     string
	Keterangan  string
	RecordedAt  time.Time
}

// ExportSensorHistory mengekspor data riwayat sensor ke format Excel (.xlsx) atau PDF (.pdf)
func (s *SensorService) ExportSensorHistory(sensorQuery, startDateStr, endDateStr, format string) ([]byte, string, string, error) {
	// 1. Ambil semua sensor dari database
	allSensors, err := s.sensorRepo.GetAllSensorsWithConfig()
	if err != nil {
		return nil, "", "", fmt.Errorf("gagal mengambil sensor: %w", err)
	}

	sensorMapByName := make(map[string]model.Sensor)
	sensorMapByID := make(map[string]model.Sensor)
	for _, sen := range allSensors {
		sensorMapByName[sen.SensorName] = sen
		sensorMapByID[sen.ID.String()] = sen
	}

	// 2. Filter sensor berdasarkan query
	selectedSensors := s.resolveSelectedSensors(sensorQuery, allSensors)
	if len(selectedSensors) == 0 {
		return nil, "", "", fmt.Errorf("tidak ada sensor yang cocok dengan filter: %s", sensorQuery)
	}

	// Ambil daftar sensor IDs
	selectedSensorIDs := make([]string, 0, len(selectedSensors))
	for _, sen := range selectedSensors {
		selectedSensorIDs = append(selectedSensorIDs, sen.ID.String())
	}

	// 3. Parse rentang tanggal (WIB)
	startDate, endDate := parseDateRange(startDateStr, endDateStr)

	// 4. Ambil telemetri dari database
	telemetries, err := s.sensorRepo.GetTelemetryForExport(selectedSensorIDs, startDate, endDate)
	if err != nil {
		return nil, "", "", fmt.Errorf("gagal mengambil riwayat telemetri: %w", err)
	}

	// 5. Ambil data alarm terkait telemetri
	telemetryIDs := make([]uuid.UUID, 0, len(telemetries))
	for _, tel := range telemetries {
		telemetryIDs = append(telemetryIDs, tel.ID)
	}

	alarmMap := make(map[uuid.UUID]string)
	alarmMsgMap := make(map[uuid.UUID]string)
	if len(telemetryIDs) > 0 {
		if alarms, err := s.sensorRepo.GetAlarmsByTelemetryIDs(telemetryIDs); err == nil {
			for _, a := range alarms {
				alarmMap[a.SensorTelemetryID] = a.AlarmLevel
				if a.Message != "" {
					alarmMsgMap[a.SensorTelemetryID] = a.Message
				}
			}
		}
	}

	// 6. Evaluasi setiap baris telemetri
	dataPerSensor := make(map[string][]ExportTelemetryRow)
	var allRows []ExportTelemetryRow

	for _, tel := range telemetries {
		sensor := sensorMapByID[tel.SensorID.String()]
		code := SensorCodeMap[sensor.SensorName]
		if code == "" {
			code = "SENSOR"
		}

		val := tel.SensorValue
		kondisi := "Normal"

		if lvl, ok := alarmMap[tel.ID]; ok && lvl != "" {
			kondisi = lvl
		} else {
			switch sensor.SensorType {
			case "Suhu":
				if val >= 30.0 {
					kondisi = "Kritis"
				} else if val > 26.0 {
					kondisi = "Peringatan"
				}
			case "Kelembapan":
				if val <= 29.0 || val >= 71.0 {
					kondisi = "Kritis"
				} else if (val >= 30.0 && val < 40.0) || (val > 60.0 && val <= 70.0) {
					kondisi = "Peringatan"
				}
			case "Asap", "Kebocoran Air":
				if val > 0 {
					kondisi = "Darurat"
				}
			default:
				if val > 0 {
					kondisi = "Peringatan"
				}
			}
		}

		keterangan := "Data diterima"
		if msg, ok := alarmMsgMap[tel.ID]; ok && msg != "" {
			keterangan = msg
		} else if kondisi != "Normal" {
			keterangan = "Ambang batas terlampaui"
		}

		row := ExportTelemetryRow{
			SensorID:    sensor.ID.String(),
			SensorCode:  code,
			SensorName:  sensor.SensorName,
			SensorType:  sensor.SensorType,
			SensorValue: val,
			Unit:        sensor.Unit,
			Kondisi:     kondisi,
			Keterangan:  keterangan,
			RecordedAt:  tel.RecordedAt,
		}

		dataPerSensor[code] = append(dataPerSensor[code], row)
		allRows = append(allRows, row)
	}

	now := time.Now()
	timestampStr := now.Format("20060102-150405")

	// 7. Generate sesuai format yang diminta
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "pdf" {
		fileName := fmt.Sprintf("riwayat-sensor-%s.pdf", timestampStr)
		pdfBytes, err := s.generateExportPDF(allRows, selectedSensors, startDate, endDate, now)
		if err != nil {
			return nil, "", "", fmt.Errorf("gagal generate PDF: %w", err)
		}
		return pdfBytes, fileName, "application/pdf", nil
	}

	// Default: Excel (.xlsx)
	fileName := fmt.Sprintf("riwayat-sensor-%s.xlsx", timestampStr)
	excelBytes, err := s.generateExportExcel(dataPerSensor, selectedSensors, startDate, endDate, now)
	if err != nil {
		return nil, "", "", fmt.Errorf("gagal generate Excel: %w", err)
	}
	return excelBytes, fileName, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", nil
}

// Resolves query input to matched sensors sorted by standard order
func (s *SensorService) resolveSelectedSensors(query string, allSensors []model.Sensor) []model.Sensor {
	query = strings.TrimSpace(query)
	if query == "" || strings.EqualFold(query, "all") || strings.EqualFold(query, "semua sensor") {
		// Return all sorted
		sorted := make([]model.Sensor, len(allSensors))
		copy(sorted, allSensors)
		sort.Slice(sorted, func(i, j int) bool {
			oi := sensorOrderMap[sorted[i].SensorName]
			oj := sensorOrderMap[sorted[j].SensorName]
			if oi == 0 {
				oi = 99
			}
			if oj == 0 {
				oj = 99
			}
			return oi < oj
		})
		return sorted
	}

	tokens := strings.Split(query, ",")
	selectedMap := make(map[string]model.Sensor)

	for _, raw := range tokens {
		t := strings.TrimSpace(raw)
		if t == "" {
			continue
		}

		lower := strings.ToLower(t)
		upper := strings.ToUpper(t)

		for _, sensor := range allSensors {
			code := SensorCodeMap[sensor.SensorName]

			// Cek UUID
			if strings.EqualFold(sensor.ID.String(), t) {
				selectedMap[sensor.SensorName] = sensor
				continue
			}

			// Cek Kode Sensor (SHU-01, HUM-01, dll)
			if strings.EqualFold(code, upper) {
				selectedMap[sensor.SensorName] = sensor
				continue
			}

			// Cek Nama Sensor Lengkap
			if strings.EqualFold(sensor.SensorName, t) {
				selectedMap[sensor.SensorName] = sensor
				continue
			}

			// Cek Kategori dari UI (Suhu, Kelembapan, Pintu, Getaran, Asap, Kebocoran, Gerakan)
			if lower == "suhu" && sensor.SensorType == "Suhu" {
				selectedMap[sensor.SensorName] = sensor
			} else if lower == "kelembapan" && sensor.SensorType == "Kelembapan" {
				selectedMap[sensor.SensorName] = sensor
			} else if (lower == "pintu" || lower == "pintu ruang server") && strings.Contains(sensor.SensorName, "Pintu") {
				selectedMap[sensor.SensorName] = sensor
			} else if (lower == "gerakan" || lower == "deteksi gerakan") && strings.Contains(sensor.SensorName, "Gerakan") {
				selectedMap[sensor.SensorName] = sensor
			} else if (lower == "getaran" || lower == "deteksi getaran") && strings.Contains(sensor.SensorName, "Getaran") {
				selectedMap[sensor.SensorName] = sensor
			} else if (lower == "asap" || lower == "deteksi asap") && strings.Contains(sensor.SensorName, "Asap") {
				selectedMap[sensor.SensorName] = sensor
			} else if (lower == "kebocoran" || lower == "kebocoran air" || lower == "deteksi kebocoran") && strings.Contains(sensor.SensorName, "Kebocoran") {
				selectedMap[sensor.SensorName] = sensor
			}
		}
	}

	var results []model.Sensor
	for _, sen := range selectedMap {
		results = append(results, sen)
	}

	sort.Slice(results, func(i, j int) bool {
		oi := sensorOrderMap[results[i].SensorName]
		oj := sensorOrderMap[results[j].SensorName]
		if oi == 0 {
			oi = 99
		}
		if oj == 0 {
			oj = 99
		}
		return oi < oj
	})

	return results
}

func parseDateRange(startStr, endStr string) (*time.Time, *time.Time) {
	loc, _ := time.LoadLocation("Asia/Jakarta")
	if loc == nil {
		loc = time.Local
	}

	var startDate, endDate *time.Time

	parseTime := func(str string, isEnd bool) *time.Time {
		str = strings.TrimSpace(str)
		if str == "" {
			return nil
		}

		formats := []string{
			"2006-01-02",
			"02/01/2006",
			"02-01-2006",
			time.RFC3339,
			"2006-01-02 15:04:05",
		}

		for _, layout := range formats {
			if t, err := time.ParseInLocation(layout, str, loc); err == nil {
				if layout == "2006-01-02" || layout == "02/01/2006" || layout == "02-01-2006" {
					if isEnd {
						t = time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 59, 999999999, loc)
					} else {
						t = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
					}
				}
				return &t
			}
		}
		return nil
	}

	startDate = parseTime(startStr, false)
	endDate = parseTime(endStr, true)

	return startDate, endDate
}

func (s *SensorService) generateExportExcel(dataPerSensor map[string][]ExportTelemetryRow, selectedSensors []model.Sensor, startDate, endDate *time.Time, now time.Time) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()

	// Styles
	navyHeader, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#FFFFFF", Size: 11, Family: "Calibri"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#1E3A8A"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true},
		Border: []excelize.Border{
			{Type: "left", Color: "#D1D5DB", Style: 1},
			{Type: "top", Color: "#D1D5DB", Style: 1},
			{Type: "bottom", Color: "#D1D5DB", Style: 1},
			{Type: "right", Color: "#D1D5DB", Style: 1},
		},
	})

	metaTitleStyle, _ := f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Size: 16, Color: "#1E3A8A", Family: "Calibri"},
	})

	metaLabelStyle, _ := f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Size: 10, Color: "#4B5563", Family: "Calibri"},
	})

	cellCenter, _ := f.NewStyle(&excelize.Style{
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#E5E7EB", Style: 1},
			{Type: "top", Color: "#E5E7EB", Style: 1},
			{Type: "bottom", Color: "#E5E7EB", Style: 1},
			{Type: "right", Color: "#E5E7EB", Style: 1},
		},
	})

	cellLeft, _ := f.NewStyle(&excelize.Style{
		Alignment: &excelize.Alignment{Horizontal: "left", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#E5E7EB", Style: 1},
			{Type: "top", Color: "#E5E7EB", Style: 1},
			{Type: "bottom", Color: "#E5E7EB", Style: 1},
			{Type: "right", Color: "#E5E7EB", Style: 1},
		},
	})

	kondisiNormal, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#166534", Size: 10},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#DCFCE7"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#E5E7EB", Style: 1},
			{Type: "top", Color: "#E5E7EB", Style: 1},
			{Type: "bottom", Color: "#E5E7EB", Style: 1},
			{Type: "right", Color: "#E5E7EB", Style: 1},
		},
	})

	kondisiPeringatan, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#92400E", Size: 10},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#FEF3C7"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#E5E7EB", Style: 1},
			{Type: "top", Color: "#E5E7EB", Style: 1},
			{Type: "bottom", Color: "#E5E7EB", Style: 1},
			{Type: "right", Color: "#E5E7EB", Style: 1},
		},
	})

	kondisiKritis, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#991B1B", Size: 10},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#FEE2E2"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#E5E7EB", Style: 1},
			{Type: "top", Color: "#E5E7EB", Style: 1},
			{Type: "bottom", Color: "#E5E7EB", Style: 1},
			{Type: "right", Color: "#E5E7EB", Style: 1},
		},
	})

	// === SHEET 1: RINGKASAN ===
	sheetRingkasan := "Ringkasan"
	f.SetSheetName("Sheet1", sheetRingkasan)

	f.SetCellValue(sheetRingkasan, "A1", "LAPORAN RIWAYAT SENSOR - IOT SERVER ROOM SIGMA")
	f.SetCellStyle(sheetRingkasan, "A1", "A1", metaTitleStyle)

	periodeStr := "Semua Periode"
	if startDate != nil && endDate != nil {
		periodeStr = fmt.Sprintf("%s - %s (WIB)", startDate.Format("02/01/2006"), endDate.Format("02/01/2006"))
	} else if startDate != nil {
		periodeStr = fmt.Sprintf("Mulai %s (WIB)", startDate.Format("02/01/2006"))
	} else if endDate != nil {
		periodeStr = fmt.Sprintf("Sampai %s (WIB)", endDate.Format("02/01/2006"))
	}

	f.SetCellValue(sheetRingkasan, "A3", "Rentang Waktu:")
	f.SetCellValue(sheetRingkasan, "B3", periodeStr)
	f.SetCellValue(sheetRingkasan, "A4", "Waktu Ekspor:")
	f.SetCellValue(sheetRingkasan, "B4", now.Format("02/01/2006 15:04:05")+" WIB")
	f.SetCellStyle(sheetRingkasan, "A3", "A4", metaLabelStyle)

	// Header tabel ringkasan
	summaryHeaders := []string{"No", "Kode Sensor", "Nama Sensor", "Satuan", "Total Rekaman", "Normal", "Peringatan", "Kritis / Darurat"}
	for colIdx, h := range summaryHeaders {
		cell, _ := excelize.CoordinatesToCellName(colIdx+1, 6)
		f.SetCellValue(sheetRingkasan, cell, h)
	}
	f.SetCellStyle(sheetRingkasan, "A6", "H6", navyHeader)
	f.SetRowHeight(sheetRingkasan, 6, 26)

	rIdx := 7
	for no, sensor := range selectedSensors {
		code := SensorCodeMap[sensor.SensorName]
		rows := dataPerSensor[code]
		normCount, warnCount, critCount := 0, 0, 0
		for _, r := range rows {
			switch r.Kondisi {
			case "Normal":
				normCount++
			case "Peringatan":
				warnCount++
			case "Kritis", "Darurat":
				critCount++
			}
		}

		f.SetCellValue(sheetRingkasan, fmt.Sprintf("A%d", rIdx), no+1)
		f.SetCellValue(sheetRingkasan, fmt.Sprintf("B%d", rIdx), code)
		f.SetCellValue(sheetRingkasan, fmt.Sprintf("C%d", rIdx), sensor.SensorName)
		f.SetCellValue(sheetRingkasan, fmt.Sprintf("D%d", rIdx), sensor.Unit)
		f.SetCellValue(sheetRingkasan, fmt.Sprintf("E%d", rIdx), len(rows))
		f.SetCellValue(sheetRingkasan, fmt.Sprintf("F%d", rIdx), normCount)
		f.SetCellValue(sheetRingkasan, fmt.Sprintf("G%d", rIdx), warnCount)
		f.SetCellValue(sheetRingkasan, fmt.Sprintf("H%d", rIdx), critCount)

		f.SetCellStyle(sheetRingkasan, fmt.Sprintf("A%d", rIdx), fmt.Sprintf("B%d", rIdx), cellCenter)
		f.SetCellStyle(sheetRingkasan, fmt.Sprintf("C%d", rIdx), fmt.Sprintf("C%d", rIdx), cellLeft)
		f.SetCellStyle(sheetRingkasan, fmt.Sprintf("D%d", rIdx), fmt.Sprintf("H%d", rIdx), cellCenter)
		f.SetRowHeight(sheetRingkasan, rIdx, 20)
		rIdx++
	}

	f.SetColWidth(sheetRingkasan, "A", "A", 6)
	f.SetColWidth(sheetRingkasan, "B", "B", 14)
	f.SetColWidth(sheetRingkasan, "C", "C", 26)
	f.SetColWidth(sheetRingkasan, "D", "D", 10)
	f.SetColWidth(sheetRingkasan, "E", "E", 16)
	f.SetColWidth(sheetRingkasan, "F", "H", 16)

	// === SHEET 2 S/D N: PER SENSOR ===
	tableHeaders := []string{"No", "sensor_id", "sensor_code", "sensor_name", "sensor_value", "unit", "kondisi", "keterangan", "recorded_at", "waktu_wib"}

	for _, sensor := range selectedSensors {
		code := SensorCodeMap[sensor.SensorName]
		rows := dataPerSensor[code]

		sheetName := code
		f.NewSheet(sheetName)

		// Header info sensor
		f.SetCellValue(sheetName, "A1", fmt.Sprintf("RIWAYAT SENSOR: %s (%s)", sensor.SensorName, code))
		f.SetCellStyle(sheetName, "A1", "A1", metaTitleStyle)

		f.SetCellValue(sheetName, "A3", "ID Sensor (UUID):")
		f.SetCellValue(sheetName, "B3", sensor.ID.String())
		f.SetCellValue(sheetName, "A4", "Tipe & Satuan:")
		f.SetCellValue(sheetName, "B4", fmt.Sprintf("%s (%s)", sensor.SensorType, sensor.Unit))
		f.SetCellStyle(sheetName, "A3", "A4", metaLabelStyle)

		// Header kolom tabel
		for colIdx, h := range tableHeaders {
			cell, _ := excelize.CoordinatesToCellName(colIdx+1, 6)
			f.SetCellValue(sheetName, cell, h)
		}
		f.SetCellStyle(sheetName, "A6", "J6", navyHeader)
		f.SetRowHeight(sheetName, 6, 24)

		rowIdx := 7
		for i, r := range rows {
			f.SetCellValue(sheetName, fmt.Sprintf("A%d", rowIdx), i+1)
			f.SetCellValue(sheetName, fmt.Sprintf("B%d", rowIdx), r.SensorID)
			f.SetCellValue(sheetName, fmt.Sprintf("C%d", rowIdx), r.SensorCode)
			f.SetCellValue(sheetName, fmt.Sprintf("D%d", rowIdx), r.SensorName)
			f.SetCellValue(sheetName, fmt.Sprintf("E%d", rowIdx), r.SensorValue)
			f.SetCellValue(sheetName, fmt.Sprintf("F%d", rowIdx), r.Unit)
			f.SetCellValue(sheetName, fmt.Sprintf("G%d", rowIdx), r.Kondisi)
			f.SetCellValue(sheetName, fmt.Sprintf("H%d", rowIdx), r.Keterangan)
			f.SetCellValue(sheetName, fmt.Sprintf("I%d", rowIdx), r.RecordedAt.Format(time.RFC3339))
			f.SetCellValue(sheetName, fmt.Sprintf("J%d", rowIdx), r.RecordedAt.Format("02/01/2006 15:04:05"))

			f.SetCellStyle(sheetName, fmt.Sprintf("A%d", rowIdx), fmt.Sprintf("A%d", rowIdx), cellCenter)
			f.SetCellStyle(sheetName, fmt.Sprintf("B%d", rowIdx), fmt.Sprintf("D%d", rowIdx), cellLeft)
			f.SetCellStyle(sheetName, fmt.Sprintf("E%d", rowIdx), fmt.Sprintf("F%d", rowIdx), cellCenter)

			switch r.Kondisi {
			case "Normal":
				f.SetCellStyle(sheetName, fmt.Sprintf("G%d", rowIdx), fmt.Sprintf("G%d", rowIdx), kondisiNormal)
			case "Peringatan":
				f.SetCellStyle(sheetName, fmt.Sprintf("G%d", rowIdx), fmt.Sprintf("G%d", rowIdx), kondisiPeringatan)
			default:
				f.SetCellStyle(sheetName, fmt.Sprintf("G%d", rowIdx), fmt.Sprintf("G%d", rowIdx), kondisiKritis)
			}

			f.SetCellStyle(sheetName, fmt.Sprintf("H%d", rowIdx), fmt.Sprintf("H%d", rowIdx), cellLeft)
			f.SetCellStyle(sheetName, fmt.Sprintf("I%d", rowIdx), fmt.Sprintf("J%d", rowIdx), cellCenter)
			f.SetRowHeight(sheetName, rowIdx, 20)
			rowIdx++
		}

		f.SetColWidth(sheetName, "A", "A", 6)
		f.SetColWidth(sheetName, "B", "B", 38)
		f.SetColWidth(sheetName, "C", "C", 14)
		f.SetColWidth(sheetName, "D", "D", 26)
		f.SetColWidth(sheetName, "E", "E", 14)
		f.SetColWidth(sheetName, "F", "F", 10)
		f.SetColWidth(sheetName, "G", "G", 14)
		f.SetColWidth(sheetName, "H", "H", 38)
		f.SetColWidth(sheetName, "I", "I", 28)
		f.SetColWidth(sheetName, "J", "J", 22)

		_ = f.SetPanes(sheetName, &excelize.Panes{
			Freeze:      true,
			Split:       false,
			XSplit:      0,
			YSplit:      6,
			TopLeftCell: "A7",
			ActivePane:  "bottomLeft",
		})
	}

	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (s *SensorService) generateExportPDF(rows []ExportTelemetryRow, selectedSensors []model.Sensor, startDate, endDate *time.Time, now time.Time) ([]byte, error) {
	pdf := gofpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(12, 12, 12)
	pdf.SetAutoPageBreak(true, 18)

	tr := pdf.UnicodeTranslatorFromDescriptor("")

	pdf.SetFooterFunc(func() {
		pdf.SetY(-14)
		pdf.SetFont("Arial", "I", 8)
		pdf.SetTextColor(128, 128, 128)
		pdf.CellFormat(93, 8, tr("SIGMA IoT Monitoring System - Otomatis & Sah"), "", 0, "L", false, 0, "")
		pdf.CellFormat(93, 8, fmt.Sprintf("Halaman %d/{nb}", pdf.PageNo()), "", 0, "R", false, 0, "")
	})
	pdf.AliasNbPages("{nb}")

	pdf.AddPage()

	// 1. KOP Dokumen
	pdf.SetFont("Arial", "B", 14)
	pdf.SetTextColor(30, 58, 138)
	pdf.CellFormat(186, 7, tr("SIGMA - SISTEM MONITORING RUANG SERVER"), "", 1, "C", false, 0, "")

	pdf.SetFont("Arial", "B", 11)
	pdf.SetTextColor(75, 85, 99)
	pdf.CellFormat(186, 6, tr("LAPORAN RIWAYAT DATA TELEMETRI SENSOR"), "", 1, "C", false, 0, "")

	pdf.SetDrawColor(30, 58, 138)
	pdf.SetLineWidth(0.8)
	pdf.Line(12, 27, 198, 27)
	pdf.Ln(3)

	// 2. Info Metadata
	periodeStr := "Semua Periode"
	if startDate != nil && endDate != nil {
		periodeStr = fmt.Sprintf("%s - %s", startDate.Format("02/01/2006"), endDate.Format("02/01/2006"))
	} else if startDate != nil {
		periodeStr = fmt.Sprintf("Mulai %s", startDate.Format("02/01/2006"))
	} else if endDate != nil {
		periodeStr = fmt.Sprintf("Sampai %s", endDate.Format("02/01/2006"))
	}

	cakupanStr := fmt.Sprintf("%d Sensor Terpilih", len(selectedSensors))
	if len(selectedSensors) == 9 {
		cakupanStr = "Semua Sensor (9 Sensor Aktif)"
	}

	pdf.SetFont("Arial", "", 9)
	pdf.SetTextColor(55, 65, 81)
	pdf.CellFormat(35, 5, "Periode Pemantauan", "", 0, "L", false, 0, "")
	pdf.CellFormat(70, 5, ": "+periodeStr, "", 0, "L", false, 0, "")
	pdf.CellFormat(35, 5, "Tanggal Cetak", "", 0, "L", false, 0, "")
	pdf.CellFormat(46, 5, ": "+now.Format("02/01/2006 15:04")+" WIB", "", 1, "L", false, 0, "")

	pdf.CellFormat(35, 5, "Cakupan Sensor", "", 0, "L", false, 0, "")
	pdf.CellFormat(70, 5, ": "+cakupanStr, "", 0, "L", false, 0, "")
	pdf.CellFormat(35, 5, "Total Data", "", 0, "L", false, 0, "")
	pdf.CellFormat(46, 5, fmt.Sprintf(": %d Rekaman", len(rows)), "", 1, "L", false, 0, "")

	pdf.Ln(4)

	// Helper function Header Tabel
	printHeader := func() {
		pdf.SetFillColor(30, 58, 138)
		pdf.SetTextColor(255, 255, 255)
		pdf.SetFont("Arial", "B", 8)
		pdf.SetDrawColor(209, 213, 219)

		pdf.CellFormat(8, 7, "No", "1", 0, "C", true, 0, "")
		pdf.CellFormat(32, 7, "Waktu (WIB)", "1", 0, "C", true, 0, "")
		pdf.CellFormat(16, 7, "Kode", "1", 0, "C", true, 0, "")
		pdf.CellFormat(38, 7, "Nama Sensor", "1", 0, "C", true, 0, "")
		pdf.CellFormat(20, 7, "Nilai", "1", 0, "C", true, 0, "")
		pdf.CellFormat(22, 7, "Kondisi", "1", 0, "C", true, 0, "")
		pdf.CellFormat(50, 7, "Keterangan", "1", 1, "C", true, 0, "")
	}

	printHeader()

	pdf.SetFont("Arial", "", 8)
	pdf.SetDrawColor(229, 231, 235)

	for i, r := range rows {
		if pdf.GetY() > 270 {
			pdf.AddPage()
			printHeader()
			pdf.SetFont("Arial", "", 8)
			pdf.SetDrawColor(229, 231, 235)
		}

		if i%2 == 0 {
			pdf.SetFillColor(255, 255, 255)
		} else {
			pdf.SetFillColor(248, 250, 252)
		}

		pdf.SetTextColor(55, 65, 81)
		pdf.CellFormat(8, 6, fmt.Sprintf("%d", i+1), "1", 0, "C", true, 0, "")
		pdf.CellFormat(32, 6, r.RecordedAt.Format("02/01/2006 15:04"), "1", 0, "C", true, 0, "")
		pdf.CellFormat(16, 6, r.SensorCode, "1", 0, "C", true, 0, "")
		pdf.CellFormat(38, 6, " "+tr(r.SensorName), "1", 0, "L", true, 0, "")

		// Nilai: jika Suhu/Kelembapan tampilkan nilai desimal dan unit (tanpa error encoding Â)
		// jika digital/boolean, tampilkan angka murni 0 atau 1 sesuai permintaan user
		var valStr string
		if r.SensorType == "Suhu" || r.SensorType == "Kelembapan" {
			valStr = fmt.Sprintf("%.1f %s", r.SensorValue, r.Unit)
		} else {
			valStr = fmt.Sprintf("%d", int(r.SensorValue))
		}
		pdf.CellFormat(20, 6, tr(valStr), "1", 0, "C", true, 0, "")

		// Warna kondisi
		switch r.Kondisi {
		case "Normal":
			pdf.SetTextColor(22, 101, 52)
		case "Peringatan":
			pdf.SetTextColor(180, 83, 9)
		default:
			pdf.SetTextColor(185, 28, 28)
		}
		pdf.SetFont("Arial", "B", 8)
		pdf.CellFormat(22, 6, r.Kondisi, "1", 0, "C", true, 0, "")

		// Keterangan
		pdf.SetFont("Arial", "", 7.5)
		pdf.SetTextColor(55, 65, 81)

		ket := r.Keterangan
		if len(ket) > 34 {
			ket = ket[:31] + "..."
		}
		pdf.CellFormat(50, 6, " "+tr(ket), "1", 1, "L", true, 0, "")
		pdf.SetFont("Arial", "", 8)
	}

	var buf bytes.Buffer
	err := pdf.Output(&buf)
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
