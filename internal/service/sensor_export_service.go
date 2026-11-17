package service

import (
	"bytes"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"server-room-auth/internal/model"
	"server-room-auth/pkg/utils"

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
	Status      string
	Kondisi     string
	Keterangan  string
	RecordedAt  time.Time
}

// formatDisplaySensorValue memformat nilai sensor menjadi representasi ramah manusia
func formatDisplaySensorValue(sensorName, sensorType, unit string, val float64, status, kondisi string) string {
	if status == "Offline" || kondisi == "-" || kondisi == "Offline" {
		return "-"
	}

	switch sensorName {
	case "Deteksi Asap", "Deteksi Kebocoran Air", "Deteksi Getaran", "Deteksi Gerakan":
		if val >= 1.0 {
			return "Terdeteksi"
		}
		return "Tidak Terdeteksi"
	case "Pintu Ruang Server":
		if val >= 1.0 {
			return "Terbuka"
		}
		return "Tertutup"
	default:
		if sensorType == "Suhu" || sensorType == "Kelembapan" {
			if unit != "" {
				return fmt.Sprintf("%.1f %s", val, unit)
			}
			return fmt.Sprintf("%.1f", val)
		}
		if val == float64(int(val)) {
			return fmt.Sprintf("%d", int(val))
		}
		return fmt.Sprintf("%.2f", val)
	}
}

// GetExportTelemetryRows mengambil dan mengevaluasi rekaman telemetri untuk kebutuhan ekspor
func (s *SensorService) GetExportTelemetryRows(sensorQuery string, startDate, endDate *time.Time) ([]ExportTelemetryRow, error) {
	allSensors, err := s.sensorRepo.GetAllSensorsWithConfig()
	if err != nil {
		return nil, fmt.Errorf("gagal mengambil sensor: %w", err)
	}

	sensorMapByID := make(map[string]model.Sensor)
	for _, sen := range allSensors {
		sensorMapByID[sen.ID.String()] = sen
	}

	selectedSensors := s.resolveSelectedSensors(sensorQuery, allSensors)
	if len(selectedSensors) == 0 {
		return nil, fmt.Errorf("tidak ada sensor yang cocok dengan filter: %s", sensorQuery)
	}

	selectedSensorIDs := make([]string, 0, len(selectedSensors))
	for _, sen := range selectedSensors {
		selectedSensorIDs = append(selectedSensorIDs, sen.ID.String())
	}

	telemetries, err := s.sensorRepo.GetTelemetryForExport(selectedSensorIDs, startDate, endDate)
	if err != nil {
		return nil, fmt.Errorf("gagal mengambil riwayat telemetri: %w", err)
	}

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

	allConfigsMap, _ := s.sensorRepo.GetAllActiveConfigurations()
	var allRows []ExportTelemetryRow

	for _, tel := range telemetries {
		sensor := sensorMapByID[tel.SensorID.String()]
		code := SensorCodeMap[sensor.SensorName]
		if code == "" {
			code = "SENSOR"
		}

		val := tel.SensorValue
		kondisi := model.SeverityNormal
		status := model.DeviceStatusOnline

		if lvl, ok := alarmMap[tel.ID]; ok && lvl != "" {
			if lvl == model.DeviceStatusOffline {
				status = model.DeviceStatusOffline
				kondisi = "-"
			} else {
				kondisi = lvl
			}
		} else {
			kondisi, _, _ = EvaluateSensorWithConfigs(sensor.SensorType, val, 0, allConfigsMap[sensor.ID.String()])
		}

		keterangan := utils.GetNormalTelemetryMessage(sensor.SensorName, false)
		if msg, ok := alarmMsgMap[tel.ID]; ok && msg != "" {
			keterangan = msg
		} else if status == "Offline" {
			keterangan = utils.GetDeviceStatusTelemetryMessage(sensor.SensorName, "Offline", false)
		} else if kondisi != "Normal" && kondisi != "-" {
			keterangan = utils.GenerateTelemetryMessage(sensor.SensorName, sensor.SensorType, val, 0)
		}

		keterangan = regexp.MustCompile(`(?i)\s*Halaman\s+\d+(?:/\d+)?.*$`).ReplaceAllString(keterangan, "")
		keterangan = strings.TrimSpace(keterangan)

		row := ExportTelemetryRow{
			SensorID:    sensor.ID.String(),
			SensorCode:  code,
			SensorName:  sensor.SensorName,
			SensorType:  sensor.SensorType,
			SensorValue: val,
			Unit:        sensor.Unit,
			Status:      status,
			Kondisi:     kondisi,
			Keterangan:  keterangan,
			RecordedAt:  tel.RecordedAt,
		}

		allRows = append(allRows, row)
	}

	return allRows, nil
}

// ExportSensorHistory mengekspor data riwayat sensor ke format Excel (.xlsx) atau PDF (.pdf)
func (s *SensorService) ExportSensorHistory(sensorQuery, startDateStr, endDateStr, format string) ([]byte, string, string, error) {
	// 0. Validasi format ekspor ketat di awal (fail-fast: hanya xlsx dan pdf)
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "" {
		format = "xlsx"
	}
	if format != "xlsx" && format != "pdf" {
		return nil, "", "", fmt.Errorf("format ekspor tidak didukung (%s), format yang didukung: xlsx, pdf", format)
	}

	// 1. Ambil semua sensor dari database
	allSensors, err := s.sensorRepo.GetAllSensorsWithConfig()
	if err != nil {
		return nil, "", "", fmt.Errorf("gagal mengambil sensor: %w", err)
	}

	// 2. Filter sensor berdasarkan query
	selectedSensors := s.resolveSelectedSensors(sensorQuery, allSensors)
	if len(selectedSensors) == 0 {
		return nil, "", "", fmt.Errorf("tidak ada sensor yang cocok dengan filter: %s", sensorQuery)
	}

	// 3. Parse rentang tanggal (WIB)
	startDate, endDate := parseDateRange(startDateStr, endDateStr)

	// 4. Ambil telemetri dari database menggunakan fungsi terpadu
	allRows, err := s.GetExportTelemetryRows(sensorQuery, startDate, endDate)
	if err != nil {
		return nil, "", "", err
	}

	dataPerSensor := make(map[string][]ExportTelemetryRow)
	for _, row := range allRows {
		dataPerSensor[row.SensorCode] = append(dataPerSensor[row.SensorCode], row)
	}

	now := time.Now()

	// 7. Penamaan file ekspor yang deskriptif dan profesional
	// Contoh: Riwayat SHU-02 (22-05-2026 sd 25-06-2026).pdf / .xlsx
	var baseTitle string
	if len(selectedSensors) == 1 {
		code := SensorCodeMap[selectedSensors[0].SensorName]
		if code == "" {
			code = selectedSensors[0].SensorName
		}
		baseTitle = fmt.Sprintf("Riwayat %s", code)
	} else if len(selectedSensors) == 9 {
		baseTitle = "Riwayat Semua Sensor"
	} else {
		var codes []string
		for _, s := range selectedSensors {
			if c := SensorCodeMap[s.SensorName]; c != "" {
				codes = append(codes, c)
			}
		}
		baseTitle = fmt.Sprintf("Riwayat Sensor (%s)", strings.Join(codes, ", "))
	}

	var dateSuffix string
	if startDate != nil && endDate != nil {
		if startDate.Format("02-01-2006") == endDate.Format("02-01-2006") {
			dateSuffix = fmt.Sprintf("(%s)", startDate.Format("02-01-2006"))
		} else {
			dateSuffix = fmt.Sprintf("(%s sd %s)", startDate.Format("02-01-2006"), endDate.Format("02-01-2006"))
		}
	} else if startDate != nil {
		dateSuffix = fmt.Sprintf("(mulai %s)", startDate.Format("02-01-2006"))
	} else if endDate != nil {
		dateSuffix = fmt.Sprintf("(sampai %s)", endDate.Format("02-01-2006"))
	} else {
		dateSuffix = "(Semua Periode)"
	}

	fileBaseName := fmt.Sprintf("%s %s", baseTitle, dateSuffix)

	// 8. Generate sesuai format yang diminta
	if format == "pdf" {
		fileName := fmt.Sprintf("%s.pdf", fileBaseName)
		pdfBytes, err := s.generateExportPDF(allRows, selectedSensors, startDate, endDate, now)
		if err != nil {
			return nil, "", "", fmt.Errorf("gagal generate PDF: %w", err)
		}
		return pdfBytes, fileName, "application/pdf", nil
	}

	// Format Excel (.xlsx)
	fileName := fmt.Sprintf("%s.xlsx", fileBaseName)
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

func getKopSuratImagePath() string {
	candidates := []string{
		"assets/images/kop_surat.png",
		"../../assets/images/kop_surat.png",
		"../assets/images/kop_surat.png",
		"Backend/assets/images/kop_surat.png",
		"c:/Projek Magang/Backend/assets/images/kop_surat.png",
		"C:\\Projek Magang\\Backend\\assets\\images\\kop_surat.png",
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func (s *SensorService) generateExportExcel(dataPerSensor map[string][]ExportTelemetryRow, selectedSensors []model.Sensor, startDate, endDate *time.Time, now time.Time) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()

	kopImgPath := getKopSuratImagePath()

	// Styles - Times New Roman & Humanized Formal Hospital Palette
	headerStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#FFFFFF", Size: 10, Family: "Times New Roman"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#374151"}, Pattern: 1}, // Dark Slate / Charcoal
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true},
		Border: []excelize.Border{
			{Type: "left", Color: "#000000", Style: 1},
			{Type: "top", Color: "#000000", Style: 1},
			{Type: "bottom", Color: "#000000", Style: 1},
			{Type: "right", Color: "#000000", Style: 1},
		},
	})

	metaTitleStyle, _ := f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Size: 13, Color: "#111827", Family: "Times New Roman"},
	})

	metaLabelStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 9.5, Color: "#374151", Family: "Times New Roman"},
		Alignment: &excelize.Alignment{Horizontal: "left", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#000000", Style: 1},
			{Type: "top", Color: "#000000", Style: 1},
			{Type: "bottom", Color: "#000000", Style: 1},
			{Type: "right", Color: "#000000", Style: 1},
		},
	})

	metaValStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Size: 9.5, Color: "#1F2937", Family: "Times New Roman"},
		Alignment: &excelize.Alignment{Horizontal: "left", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#000000", Style: 1},
			{Type: "top", Color: "#000000", Style: 1},
			{Type: "bottom", Color: "#000000", Style: 1},
			{Type: "right", Color: "#000000", Style: 1},
		},
	})

	cellCenter, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Size: 9.5, Color: "#1F2937", Family: "Times New Roman"},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#000000", Style: 1},
			{Type: "top", Color: "#000000", Style: 1},
			{Type: "bottom", Color: "#000000", Style: 1},
			{Type: "right", Color: "#000000", Style: 1},
		},
	})

	cellLeft, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Size: 9.5, Color: "#1F2937", Family: "Times New Roman"},
		Alignment: &excelize.Alignment{Horizontal: "left", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#000000", Style: 1},
			{Type: "top", Color: "#000000", Style: 1},
			{Type: "bottom", Color: "#000000", Style: 1},
			{Type: "right", Color: "#000000", Style: 1},
		},
	})

	statusOnline, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#166534", Size: 9.5, Family: "Times New Roman"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#F0FDF4"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#000000", Style: 1},
			{Type: "top", Color: "#000000", Style: 1},
			{Type: "bottom", Color: "#000000", Style: 1},
			{Type: "right", Color: "#000000", Style: 1},
		},
	})

	statusOffline, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#991B1B", Size: 9.5, Family: "Times New Roman"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#FEE2E2"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#000000", Style: 1},
			{Type: "top", Color: "#000000", Style: 1},
			{Type: "bottom", Color: "#000000", Style: 1},
			{Type: "right", Color: "#000000", Style: 1},
		},
	})

	kondisiNormal, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#166534", Size: 9.5, Family: "Times New Roman"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#F0FDF4"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#000000", Style: 1},
			{Type: "top", Color: "#000000", Style: 1},
			{Type: "bottom", Color: "#000000", Style: 1},
			{Type: "right", Color: "#000000", Style: 1},
		},
	})

	kondisiPeringatan, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#92400E", Size: 9.5, Family: "Times New Roman"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#FEF3C7"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#000000", Style: 1},
			{Type: "top", Color: "#000000", Style: 1},
			{Type: "bottom", Color: "#000000", Style: 1},
			{Type: "right", Color: "#000000", Style: 1},
		},
	})

	kondisiKritis, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#991B1B", Size: 9.5, Family: "Times New Roman"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#FEE2E2"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#000000", Style: 1},
			{Type: "top", Color: "#000000", Style: 1},
			{Type: "bottom", Color: "#000000", Style: 1},
			{Type: "right", Color: "#000000", Style: 1},
		},
	})

	kondisiOffline, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#4B5563", Size: 9.5, Family: "Times New Roman"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#F3F4F6"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#000000", Style: 1},
			{Type: "top", Color: "#000000", Style: 1},
			{Type: "bottom", Color: "#000000", Style: 1},
			{Type: "right", Color: "#000000", Style: 1},
		},
	})

	periodeStr := "Semua Tanggal"
	if startDate != nil && endDate != nil {
		periodeStr = fmt.Sprintf("%s - %s", startDate.Format("02/01/2006"), endDate.Format("02/01/2006"))
	} else if startDate != nil {
		periodeStr = fmt.Sprintf("Mulai %s", startDate.Format("02/01/2006"))
	} else if endDate != nil {
		periodeStr = fmt.Sprintf("Sampai %s", endDate.Format("02/01/2006"))
	}

	totalRows := 0
	for _, rows := range dataPerSensor {
		totalRows += len(rows)
	}

	var sensorInfoStr string
	if len(selectedSensors) == 9 {
		sensorInfoStr = "Semua Sensor"
	} else if len(selectedSensors) == 1 {
		code := SensorCodeMap[selectedSensors[0].SensorName]
		if code != "" {
			sensorInfoStr = fmt.Sprintf("%s (%s)", selectedSensors[0].SensorName, code)
		} else {
			sensorInfoStr = selectedSensors[0].SensorName
		}
	} else {
		var codes []string
		for _, s := range selectedSensors {
			if c := SensorCodeMap[s.SensorName]; c != "" {
				codes = append(codes, c)
			}
		}
		sensorInfoStr = fmt.Sprintf("%d Sensor (%s)", len(selectedSensors), strings.Join(codes, ", "))
	}

	// === SHEET 1: RINGKASAN ===
	sheetRingkasan := "Ringkasan"
	f.SetSheetName("Sheet1", sheetRingkasan)

	// Kop Surat Image (menempati baris 1 s/d 7)
	if kopImgPath != "" {
		_ = f.AddPicture(sheetRingkasan, "A1", kopImgPath, &excelize.GraphicOptions{
			ScaleX: 0.72,
			ScaleY: 0.72,
		})
		for r := 1; r <= 7; r++ {
			f.SetRowHeight(sheetRingkasan, r, 20)
		}
	}
	f.SetRowHeight(sheetRingkasan, 8, 10)

	// Judul Dokumen (Baris 9)
	_ = f.MergeCell(sheetRingkasan, "A9", "I9")
	f.SetCellValue(sheetRingkasan, "A9", "LAPORAN DATA TELEMETRI PEMANTAUAN RUANG SERVER")
	f.SetCellStyle(sheetRingkasan, "A9", "A9", metaTitleStyle)
	f.SetRowHeight(sheetRingkasan, 9, 24)
	f.SetRowHeight(sheetRingkasan, 10, 8)

	// Info Metadata (Baris 11 & 12 dengan merged cells agar tidak terpotong)
	_ = f.MergeCell(sheetRingkasan, "A11", "B11")
	f.SetCellValue(sheetRingkasan, "A11", "Rentang Tanggal")
	_ = f.MergeCell(sheetRingkasan, "C11", "D11")
	f.SetCellValue(sheetRingkasan, "C11", ": "+periodeStr)

	_ = f.MergeCell(sheetRingkasan, "E11", "F11")
	f.SetCellValue(sheetRingkasan, "E11", "Tanggal Cetak")
	_ = f.MergeCell(sheetRingkasan, "G11", "I11")
	f.SetCellValue(sheetRingkasan, "G11", ": "+now.Format("02/01/2006 15:04:05")+" WIB")

	_ = f.MergeCell(sheetRingkasan, "A12", "B12")
	f.SetCellValue(sheetRingkasan, "A12", "Data Sensor")
	_ = f.MergeCell(sheetRingkasan, "C12", "D12")
	f.SetCellValue(sheetRingkasan, "C12", ": "+sensorInfoStr)

	_ = f.MergeCell(sheetRingkasan, "E12", "F12")
	f.SetCellValue(sheetRingkasan, "E12", "Jumlah Data")
	_ = f.MergeCell(sheetRingkasan, "G12", "I12")
	f.SetCellValue(sheetRingkasan, "G12", fmt.Sprintf(": %d Rekaman", totalRows))

	f.SetCellStyle(sheetRingkasan, "A11", "B12", metaLabelStyle)
	f.SetCellStyle(sheetRingkasan, "C11", "D12", metaValStyle)
	f.SetCellStyle(sheetRingkasan, "E11", "F12", metaLabelStyle)
	f.SetCellStyle(sheetRingkasan, "G11", "I12", metaValStyle)
	f.SetRowHeight(sheetRingkasan, 11, 20)
	f.SetRowHeight(sheetRingkasan, 12, 20)
	f.SetRowHeight(sheetRingkasan, 13, 6)
	f.SetRowHeight(sheetRingkasan, 14, 8)

	// Header Tabel Ringkasan (Row 15)
	summaryHeaders := []string{"No", "Kode Sensor", "Nama Sensor", "Satuan", "Total Rekaman", "Normal", "Peringatan", "Kritis", "Offline"}
	for colIdx, h := range summaryHeaders {
		cell, _ := excelize.CoordinatesToCellName(colIdx+1, 15)
		f.SetCellValue(sheetRingkasan, cell, h)
	}
	f.SetCellStyle(sheetRingkasan, "A15", "I15", headerStyle)
	f.SetRowHeight(sheetRingkasan, 15, 26)

	rIdx := 16
	for no, sensor := range selectedSensors {
		code := SensorCodeMap[sensor.SensorName]
		rows := dataPerSensor[code]
		normCount, warnCount, critCount, offCount := 0, 0, 0, 0
		for _, r := range rows {
			if r.Status == "Offline" || r.Kondisi == "Offline" {
				offCount++
				continue
			}
			switch r.Kondisi {
			case "Normal":
				normCount++
			case "Peringatan":
				warnCount++
			case "Kritis":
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
		f.SetCellValue(sheetRingkasan, fmt.Sprintf("I%d", rIdx), offCount)

		f.SetCellStyle(sheetRingkasan, fmt.Sprintf("A%d", rIdx), fmt.Sprintf("B%d", rIdx), cellCenter)
		f.SetCellStyle(sheetRingkasan, fmt.Sprintf("C%d", rIdx), fmt.Sprintf("C%d", rIdx), cellLeft)
		f.SetCellStyle(sheetRingkasan, fmt.Sprintf("D%d", rIdx), fmt.Sprintf("I%d", rIdx), cellCenter)
		f.SetRowHeight(sheetRingkasan, rIdx, 21)
		rIdx++
	}

	f.SetColWidth(sheetRingkasan, "A", "A", 6)
	f.SetColWidth(sheetRingkasan, "B", "B", 14)
	f.SetColWidth(sheetRingkasan, "C", "C", 28)
	f.SetColWidth(sheetRingkasan, "D", "D", 10)
	f.SetColWidth(sheetRingkasan, "E", "E", 16)
	f.SetColWidth(sheetRingkasan, "F", "I", 14)

	// === SHEET 2 S/D N: PER SENSOR (Wajib 100% Bahasa Manusia Title Case) ===
	tableHeaders := []string{"No", "Waktu", "Kode Sensor", "Nama Sensor", "Nilai", "Status", "Kondisi", "Keterangan"}

	for _, sensor := range selectedSensors {
		code := SensorCodeMap[sensor.SensorName]
		rows := dataPerSensor[code]

		sheetName := code
		f.NewSheet(sheetName)

		if kopImgPath != "" {
			_ = f.AddPicture(sheetName, "A1", kopImgPath, &excelize.GraphicOptions{
				ScaleX: 0.72,
				ScaleY: 0.72,
			})
			for r := 1; r <= 7; r++ {
				f.SetRowHeight(sheetName, r, 20)
			}
		}
		f.SetRowHeight(sheetName, 8, 10)

		// Header info sensor (Baris 9)
		_ = f.MergeCell(sheetName, "A9", "H9")
		f.SetCellValue(sheetName, "A9", fmt.Sprintf("RIWAYAT DATA TELEMETRI SENSOR: %s (%s)", strings.ToUpper(sensor.SensorName), code))
		f.SetCellStyle(sheetName, "A9", "A9", metaTitleStyle)
		f.SetRowHeight(sheetName, 9, 24)
		f.SetRowHeight(sheetName, 10, 8)

		// Metadata Baris 11
		_ = f.MergeCell(sheetName, "A11", "B11")
		f.SetCellValue(sheetName, "A11", "Rentang Tanggal")
		_ = f.MergeCell(sheetName, "C11", "D11")
		f.SetCellValue(sheetName, "C11", ": "+periodeStr)

		_ = f.MergeCell(sheetName, "E11", "F11")
		f.SetCellValue(sheetName, "E11", "Tanggal Cetak")
		_ = f.MergeCell(sheetName, "G11", "H11")
		f.SetCellValue(sheetName, "G11", ": "+now.Format("02/01/2006 15:04:05")+" WIB")

		// Metadata Baris 12
		_ = f.MergeCell(sheetName, "A12", "B12")
		f.SetCellValue(sheetName, "A12", "Tipe & Satuan")
		_ = f.MergeCell(sheetName, "C12", "D12")
		f.SetCellValue(sheetName, "C12", fmt.Sprintf(": %s (%s)", sensor.SensorType, sensor.Unit))

		_ = f.MergeCell(sheetName, "E12", "F12")
		f.SetCellValue(sheetName, "E12", "Jumlah Data")
		_ = f.MergeCell(sheetName, "G12", "H12")
		f.SetCellValue(sheetName, "G12", fmt.Sprintf(": %d Rekaman", len(rows)))

		f.SetCellStyle(sheetName, "A11", "B12", metaLabelStyle)
		f.SetCellStyle(sheetName, "C11", "D12", metaValStyle)
		f.SetCellStyle(sheetName, "E11", "F12", metaLabelStyle)
		f.SetCellStyle(sheetName, "G11", "H12", metaValStyle)
		f.SetRowHeight(sheetName, 11, 20)
		f.SetRowHeight(sheetName, 12, 20)
		f.SetRowHeight(sheetName, 13, 6)
		f.SetRowHeight(sheetName, 14, 8)

		// Header kolom tabel (Row 15)
		for colIdx, h := range tableHeaders {
			cell, _ := excelize.CoordinatesToCellName(colIdx+1, 15)
			f.SetCellValue(sheetName, cell, h)
		}
		f.SetCellStyle(sheetName, "A15", "H15", headerStyle)
		f.SetRowHeight(sheetName, 15, 26)

		rowIdx := 16
		for i, r := range rows {
			f.SetCellValue(sheetName, fmt.Sprintf("A%d", rowIdx), i+1)
			f.SetCellValue(sheetName, fmt.Sprintf("B%d", rowIdx), r.RecordedAt.Format("02/01/2006 15:04:05"))
			f.SetCellValue(sheetName, fmt.Sprintf("C%d", rowIdx), r.SensorCode)
			f.SetCellValue(sheetName, fmt.Sprintf("D%d", rowIdx), r.SensorName)

			dispVal := formatDisplaySensorValue(r.SensorName, r.SensorType, r.Unit, r.SensorValue, r.Status, r.Kondisi)
			f.SetCellValue(sheetName, fmt.Sprintf("E%d", rowIdx), dispVal)

			f.SetCellValue(sheetName, fmt.Sprintf("F%d", rowIdx), r.Status)

			displayKondisi := r.Kondisi
			if r.Status == "Offline" || r.Kondisi == "-" || r.Kondisi == "Offline" {
				displayKondisi = "-"
			}
			f.SetCellValue(sheetName, fmt.Sprintf("G%d", rowIdx), displayKondisi)

			f.SetCellValue(sheetName, fmt.Sprintf("H%d", rowIdx), r.Keterangan)

			f.SetCellStyle(sheetName, fmt.Sprintf("A%d", rowIdx), fmt.Sprintf("C%d", rowIdx), cellCenter)
			f.SetCellStyle(sheetName, fmt.Sprintf("D%d", rowIdx), fmt.Sprintf("D%d", rowIdx), cellLeft)
			f.SetCellStyle(sheetName, fmt.Sprintf("E%d", rowIdx), fmt.Sprintf("E%d", rowIdx), cellCenter)

			if r.Status == "Offline" {
				f.SetCellStyle(sheetName, fmt.Sprintf("F%d", rowIdx), fmt.Sprintf("F%d", rowIdx), statusOffline)
			} else {
				f.SetCellStyle(sheetName, fmt.Sprintf("F%d", rowIdx), fmt.Sprintf("F%d", rowIdx), statusOnline)
			}

			if displayKondisi == "-" {
				f.SetCellStyle(sheetName, fmt.Sprintf("G%d", rowIdx), fmt.Sprintf("G%d", rowIdx), kondisiOffline)
			} else {
				switch r.Kondisi {
				case "Normal":
					f.SetCellStyle(sheetName, fmt.Sprintf("G%d", rowIdx), fmt.Sprintf("G%d", rowIdx), kondisiNormal)
				case "Peringatan":
					f.SetCellStyle(sheetName, fmt.Sprintf("G%d", rowIdx), fmt.Sprintf("G%d", rowIdx), kondisiPeringatan)
				case "Kritis":
					f.SetCellStyle(sheetName, fmt.Sprintf("G%d", rowIdx), fmt.Sprintf("G%d", rowIdx), kondisiKritis)
				default:
					f.SetCellStyle(sheetName, fmt.Sprintf("G%d", rowIdx), fmt.Sprintf("G%d", rowIdx), cellCenter)
				}
			}

			f.SetCellStyle(sheetName, fmt.Sprintf("H%d", rowIdx), fmt.Sprintf("H%d", rowIdx), cellLeft)
			f.SetRowHeight(sheetName, rowIdx, 21)
			rowIdx++
		}

		f.SetColWidth(sheetName, "A", "A", 6)
		f.SetColWidth(sheetName, "B", "B", 22)
		f.SetColWidth(sheetName, "C", "C", 14)
		f.SetColWidth(sheetName, "D", "D", 26)
		f.SetColWidth(sheetName, "E", "E", 18)
		f.SetColWidth(sheetName, "F", "F", 12)
		f.SetColWidth(sheetName, "G", "G", 14)
		f.SetColWidth(sheetName, "H", "H", 42)

		_ = f.SetPanes(sheetName, &excelize.Panes{
			Freeze:      true,
			Split:       false,
			XSplit:      0,
			YSplit:      15,
			TopLeftCell: "A16",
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
		pdf.SetFont("Times", "I", 9)
		pdf.SetTextColor(107, 114, 128)
		// Clean formal hospital footer: page number only on bottom-right, NO AI/watermark text on bottom-left!
		pdf.CellFormat(186, 8, fmt.Sprintf("Halaman %d/{nb}", pdf.PageNo()), "", 0, "R", false, 0, "")
	})
	pdf.AliasNbPages("{nb}")

	pdf.AddPage()

	// 1. KOP SURAT RUMAH SAKIT CITRA HUSADA JEMBER
	kopImgPath := getKopSuratImagePath()
	if kopImgPath != "" {
		// Embed kop surat image (width 186mm matches printable area exactly, height auto-calculated)
		pdf.ImageOptions(kopImgPath, 12, 10, 186, 0, false, gofpdf.ImageOptions{ImageType: "PNG", ReadDpi: true}, 0, "")
		pdf.SetY(52)
	} else {
		// Text fallback with formal double underline
		pdf.SetY(12)
		pdf.SetFont("Times", "B", 14)
		pdf.SetTextColor(0, 0, 0)
		pdf.CellFormat(186, 6, tr("RUMAH SAKIT CITRA HUSADA JEMBER"), "", 1, "C", false, 0, "")
		pdf.SetFont("Times", "", 9.5)
		pdf.CellFormat(186, 5, tr("Jl. Teratai No. 22 Jember"), "", 1, "C", false, 0, "")
		pdf.CellFormat(186, 5, tr("Telp. (0331) 486200 Fax. (0331) 427088"), "", 1, "C", false, 0, "")
		pdf.CellFormat(186, 5, tr("Website : www.rscitrahusada.com  Email : rs_citrahusada@yahoo.co.id"), "", 1, "C", false, 0, "")
		pdf.SetDrawColor(0, 0, 0)
		pdf.SetLineWidth(0.8)
		pdf.Line(12, 34, 198, 34)
		pdf.SetLineWidth(0.3)
		pdf.Line(12, 35.2, 198, 35.2)
		pdf.SetY(38)
	}

	// 2. Judul Dokumen Resmi
	pdf.SetFont("Times", "B", 12.5)
	pdf.SetTextColor(31, 41, 55)
	pdf.CellFormat(186, 6.5, tr("LAPORAN DATA TELEMETRI PEMANTAUAN RUANG SERVER"), "", 1, "C", false, 0, "")
	pdf.Ln(2)

	// 3. Info Metadata
	periodeStr := "Semua Tanggal"
	if startDate != nil && endDate != nil {
		periodeStr = fmt.Sprintf("%s - %s", startDate.Format("02/01/2006"), endDate.Format("02/01/2006"))
	} else if startDate != nil {
		periodeStr = fmt.Sprintf("Mulai %s", startDate.Format("02/01/2006"))
	} else if endDate != nil {
		periodeStr = fmt.Sprintf("Sampai %s", endDate.Format("02/01/2006"))
	}

	var sensorInfoStr string
	if len(selectedSensors) == 9 {
		sensorInfoStr = "Semua Sensor"
	} else if len(selectedSensors) == 1 {
		code := SensorCodeMap[selectedSensors[0].SensorName]
		if code != "" {
			sensorInfoStr = fmt.Sprintf("%s (%s)", selectedSensors[0].SensorName, code)
		} else {
			sensorInfoStr = selectedSensors[0].SensorName
		}
	} else {
		var codes []string
		for _, s := range selectedSensors {
			if c := SensorCodeMap[s.SensorName]; c != "" {
				codes = append(codes, c)
			}
		}
		sensorInfoStr = fmt.Sprintf("%d Sensor (%s)", len(selectedSensors), strings.Join(codes, ", "))
	}

	pdf.SetFont("Times", "", 9)
	pdf.SetTextColor(55, 65, 81)

	// Baris 1: Rentang Tanggal & Tanggal Cetak
	pdf.CellFormat(36, 5, "Rentang Tanggal", "", 0, "L", false, 0, "")
	pdf.CellFormat(66, 5, ": "+periodeStr, "", 0, "L", false, 0, "")
	pdf.CellFormat(36, 5, "Tanggal Cetak", "", 0, "L", false, 0, "")
	pdf.CellFormat(48, 5, ": "+now.Format("02/01/2006 15:04")+" WIB", "", 1, "L", false, 0, "")

	// Baris 2: Data Sensor & Jumlah Data
	pdf.CellFormat(36, 5, "Data Sensor", "", 0, "L", false, 0, "")
	pdf.CellFormat(66, 5, ": "+sensorInfoStr, "", 0, "L", false, 0, "")
	pdf.CellFormat(36, 5, "Jumlah Data", "", 0, "L", false, 0, "")
	pdf.CellFormat(48, 5, fmt.Sprintf(": %d Rekaman", len(rows)), "", 1, "L", false, 0, "")

	pdf.Ln(4)

	// Helper function Header Tabel (Total 7+26+18+31+24+14+17+49 = 186mm)
	printHeader := func() {
		pdf.SetFillColor(55, 65, 81) // Dark Slate / Charcoal #374151
		pdf.SetTextColor(255, 255, 255)
		pdf.SetFont("Times", "B", 8.5)
		pdf.SetDrawColor(156, 163, 175)

		pdf.CellFormat(7, 7, "No", "1", 0, "C", true, 0, "")
		pdf.CellFormat(26, 7, "Waktu", "1", 0, "C", true, 0, "")
		pdf.CellFormat(18, 7, "Kode Sensor", "1", 0, "C", true, 0, "")
		pdf.CellFormat(31, 7, "Nama Sensor", "1", 0, "C", true, 0, "")
		pdf.CellFormat(24, 7, "Nilai", "1", 0, "C", true, 0, "")
		pdf.CellFormat(14, 7, "Status", "1", 0, "C", true, 0, "")
		pdf.CellFormat(17, 7, "Kondisi", "1", 0, "C", true, 0, "")
		pdf.CellFormat(49, 7, "Keterangan", "1", 1, "C", true, 0, "")
	}

	printHeader()

	pdf.SetFont("Times", "", 8.5)
	pdf.SetDrawColor(156, 163, 175)

	for i, r := range rows {
		if pdf.GetY() > 268 {
			pdf.AddPage()
			printHeader()
			pdf.SetFont("Times", "", 8.5)
			pdf.SetDrawColor(156, 163, 175)
		}

		if i%2 == 0 {
			pdf.SetFillColor(255, 255, 255)
		} else {
			pdf.SetFillColor(249, 250, 251) // Subtle institutional gray
		}

		pdf.SetTextColor(55, 65, 81)
		pdf.SetFont("Times", "", 8.0)
		pdf.CellFormat(7, 6, fmt.Sprintf("%d", i+1), "1", 0, "C", true, 0, "")
		pdf.CellFormat(26, 6, r.RecordedAt.Format("02/01/2006 15:04:05"), "1", 0, "C", true, 0, "")
		pdf.CellFormat(18, 6, r.SensorCode, "1", 0, "C", true, 0, "")

		// Nama Sensor dengan lebar 31mm & font auto-fit agar tidak terpotong
		nameStr := " " + tr(r.SensorName)
		pdf.SetFont("Times", "", 8.0)
		if pdf.GetStringWidth(nameStr) > 29 {
			pdf.SetFont("Times", "", 7.0)
		}
		pdf.CellFormat(31, 6, nameStr, "1", 0, "L", true, 0, "")
		pdf.SetFont("Times", "", 8.0)

		// Nilai
		valStr := formatDisplaySensorValue(r.SensorName, r.SensorType, r.Unit, r.SensorValue, r.Status, r.Kondisi)
		valTr := tr(valStr)
		if pdf.GetStringWidth(valTr) > 22 {
			pdf.SetFont("Times", "", 7.2)
		}
		pdf.CellFormat(24, 6, valTr, "1", 0, "C", true, 0, "")
		pdf.SetFont("Times", "", 8.0)

		// Status (Online / Offline)
		if r.Status == "Offline" {
			pdf.SetTextColor(185, 28, 28) // #B91C1C Red
			pdf.SetFont("Times", "B", 8.0)
			pdf.CellFormat(14, 6, "Offline", "1", 0, "C", true, 0, "")
		} else {
			pdf.SetTextColor(21, 128, 61) // #15803D Forest Green
			pdf.SetFont("Times", "B", 8.0)
			pdf.CellFormat(14, 6, "Online", "1", 0, "C", true, 0, "")
		}

		// Warna kondisi: Kritis = Merah, Peringatan = Amber, Normal = Hijau, Offline/- = Slate
		displayKondisi := r.Kondisi
		if r.Status == "Offline" || r.Kondisi == "Offline" || r.Kondisi == "-" {
			displayKondisi = "-"
			pdf.SetTextColor(75, 85, 99) // #4B5563 Slate Gray
		} else {
			switch r.Kondisi {
			case "Normal":
				pdf.SetTextColor(21, 128, 61) // #15803D Forest Green
			case "Peringatan":
				pdf.SetTextColor(180, 83, 9) // #B45309 Amber
			case "Kritis":
				pdf.SetTextColor(185, 28, 28) // #B91C1C Red
			default:
				pdf.SetTextColor(55, 65, 81)
			}
		}
		pdf.SetFont("Times", "B", 8.0)
		pdf.CellFormat(17, 6, displayKondisi, "1", 0, "C", true, 0, "")

		// Keterangan: teks lengkap tanpa pemotongan (...)
		pdf.SetTextColor(55, 65, 81)
		pdf.SetFont("Times", "", 7.5)
		ketStr := " " + tr(r.Keterangan)
		// Sesuaikan ukuran font dinamis jika teks sangat panjang agar tidak terpotong
		if pdf.GetStringWidth(ketStr) > 47 {
			pdf.SetFont("Times", "", 6.8)
			if pdf.GetStringWidth(ketStr) > 47 {
				pdf.SetFont("Times", "", 6.2)
			}
		}
		pdf.CellFormat(49, 6, ketStr, "1", 1, "L", true, 0, "")
		pdf.SetFont("Times", "", 8.5)
	}

	var buf bytes.Buffer
	err := pdf.Output(&buf)
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
