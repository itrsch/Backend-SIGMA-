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
	case "Deteksi Asap", "Deteksi Kebocoran Air", "Deteksi Getaran Plafon", "Deteksi Getaran Rak", "Deteksi Gerakan":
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
				return fmt.Sprintf("%.2f %s", val, unit)
			}
			return fmt.Sprintf("%.2f", val)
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

// ExportSensorHistory mengekspor data riwayat sensor ke format PDF (.pdf) resmi rumah sakit
func (s *SensorService) ExportSensorHistory(sensorQuery, startDateStr, endDateStr, format string, actorID ...uuid.UUID) ([]byte, string, string, error) {
	// 0. Validasi format ekspor ketat di awal (fail-fast: hanya pdf)
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "" {
		format = "pdf"
	}
	if format != "pdf" {
		return nil, "", "", fmt.Errorf("format ekspor tidak didukung (%s), riwayat sensor hanya mendukung format: pdf", format)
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

	now := time.Now()

	// 5. Penamaan file ekspor yang ringkas dan seragam
	// Contoh: Riwayat Sensor SHU-02 (22-05-2026 sd 25-06-2026).pdf
	isAllSensors := len(selectedSensors) >= len(allSensors)
	var baseTitle string
	if isAllSensors {
		baseTitle = "Riwayat Sensor Semua"
	} else if len(selectedSensors) == 1 {
		code := SensorCodeMap[selectedSensors[0].SensorName]
		if code == "" {
			code = selectedSensors[0].SensorName
		}
		baseTitle = fmt.Sprintf("Riwayat Sensor %s", code)
	} else {
		baseTitle = fmt.Sprintf("Riwayat Sensor %d Terpilih", len(selectedSensors))
	}

	var dateSuffix string
	if startDate != nil && endDate != nil {
		if startDate.Format("02-01-2006") == endDate.Format("02-01-2006") {
			dateSuffix = fmt.Sprintf("(%s)", startDate.Format("02-01-2006"))
		} else {
			dateSuffix = fmt.Sprintf("(%s sd %s)", startDate.Format("02-01-2006"), endDate.Format("02-01-2006"))
		}
	} else if startDate != nil {
		dateSuffix = fmt.Sprintf("(Mulai %s)", startDate.Format("02-01-2006"))
	} else if endDate != nil {
		dateSuffix = fmt.Sprintf("(Sampai %s)", endDate.Format("02-01-2006"))
	} else {
		dateSuffix = "(Semua Periode)"
	}

	fileBaseName := fmt.Sprintf("%s %s", baseTitle, dateSuffix)

	// 6. Generate berkas PDF resmi
	fileName := fmt.Sprintf("%s.pdf", fileBaseName)
	pdfBytes, err := s.generateExportPDF(allRows, selectedSensors, isAllSensors, startDate, endDate, now)
	if err != nil {
		return nil, "", "", fmt.Errorf("gagal generate PDF: %w", err)
	}
	if s.notificationService != nil {
		s.notificationService.NotifyExportSuccess(firstActorID(actorID...), model.NotificationEventSensorExported, "Riwayat Sensor")
	}
	return pdfBytes, fileName, "application/pdf", nil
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
			} else if (lower == "getaran plafon" || lower == "deteksi getaran plafon") && strings.EqualFold(sensor.SensorName, "Deteksi Getaran Plafon") {
				selectedMap[sensor.SensorName] = sensor
			} else if (lower == "getaran rak" || lower == "deteksi getaran rak") && strings.EqualFold(sensor.SensorName, "Deteksi Getaran Rak") {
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

func (s *SensorService) generateExportPDF(rows []ExportTelemetryRow, selectedSensors []model.Sensor, isAllSensors bool, startDate, endDate *time.Time, now time.Time) ([]byte, error) {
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
	if isAllSensors {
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
		if len(codes) > 3 {
			sensorInfoStr = fmt.Sprintf("%d Sensor (%s, +%d)", len(selectedSensors), strings.Join(codes[:3], ", "), len(codes)-3)
		} else if len(codes) > 0 {
			sensorInfoStr = fmt.Sprintf("%d Sensor (%s)", len(selectedSensors), strings.Join(codes, ", "))
		} else {
			sensorInfoStr = fmt.Sprintf("%d Sensor Terpilih", len(selectedSensors))
		}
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

	// Helper function Header Tabel (Total 7+24+18+35+24+14+17+47 = 186mm)
	printHeader := func() {
		pdf.SetFillColor(55, 65, 81) // Dark Slate / Charcoal #374151
		pdf.SetTextColor(255, 255, 255)
		pdf.SetFont("Times", "B", 8.5)
		pdf.SetDrawColor(156, 163, 175)

		pdf.CellFormat(7, 7, "No", "1", 0, "C", true, 0, "")
		pdf.CellFormat(24, 7, "Waktu", "1", 0, "C", true, 0, "")
		pdf.CellFormat(18, 7, "Kode Sensor", "1", 0, "C", true, 0, "")
		pdf.CellFormat(35, 7, "Nama Sensor", "1", 0, "C", true, 0, "")
		pdf.CellFormat(24, 7, "Nilai", "1", 0, "C", true, 0, "")
		pdf.CellFormat(14, 7, "Status", "1", 0, "C", true, 0, "")
		pdf.CellFormat(17, 7, "Kondisi", "1", 0, "C", true, 0, "")
		pdf.CellFormat(47, 7, "Keterangan", "1", 1, "C", true, 0, "")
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
		pdf.SetFont("Times", "", 7.5)
		pdf.CellFormat(7, 6, fmt.Sprintf("%d", i+1), "1", 0, "C", true, 0, "")
		pdf.CellFormat(24, 6, r.RecordedAt.Format("02/01/2006 15:04:05"), "1", 0, "C", true, 0, "")
		pdf.SetFont("Times", "", 8.0)
		pdf.CellFormat(18, 6, r.SensorCode, "1", 0, "C", true, 0, "")

		// Nama Sensor dengan lebar 35mm & font auto-fit agar tidak tumpang tindih
		nameStr := " " + tr(r.SensorName)
		for _, sz := range []float64{8.0, 7.2, 6.5, 6.0} {
			pdf.SetFont("Times", "", sz)
			if pdf.GetStringWidth(nameStr) <= 33 {
				break
			}
		}
		pdf.CellFormat(35, 6, nameStr, "1", 0, "L", true, 0, "")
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
		if pdf.GetStringWidth(ketStr) > 45 {
			pdf.SetFont("Times", "", 6.8)
			if pdf.GetStringWidth(ketStr) > 45 {
				pdf.SetFont("Times", "", 6.2)
			}
		}
		pdf.CellFormat(47, 6, ketStr, "1", 1, "L", true, 0, "")
		pdf.SetFont("Times", "", 8.5)
	}

	var buf bytes.Buffer
	err := pdf.Output(&buf)
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
