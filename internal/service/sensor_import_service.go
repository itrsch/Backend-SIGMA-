package service

import (
	"bytes"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"server-room-auth/internal/model"
	"server-room-auth/pkg/utils"

	"github.com/google/uuid"
	"github.com/ledongthuc/pdf"
	"github.com/xuri/excelize/v2"
)

// SensorImportResult merepresentasikan hasil akhir operasi import riwayat sensor
type SensorImportResult struct {
	TotalRows    int                     `json:"total_rows"`
	ImportedRows int                     `json:"imported_rows"`
	SkippedRows  int                     `json:"skipped_rows"`
	Format       string                  `json:"format"`
	Details      []ImportedSensorSummary `json:"details,omitempty"`
}

type ImportedSensorSummary struct {
	SensorCode string `json:"sensor_code"`
	SensorName string `json:"sensor_name"`
	Count      int    `json:"count"`
}

// RawImportRow data mentah hasil pembacaan file sebelum validasi & penyimpanan ke DB
type RawImportRow struct {
	SensorID    string
	SensorCode  string
	SensorName  string
	SensorValue float64
	Unit        string
	Kondisi     string
	Keterangan  string
	RecordedAt  time.Time
}

// ImportSensorHistory membaca file .xlsx atau .pdf dan menyimpannya ke database
func (s *SensorService) ImportSensorHistory(reader io.Reader, fileName string) (*SensorImportResult, error) {
	ext := strings.ToLower(filepath.Ext(fileName))
	if ext != ".xlsx" && ext != ".pdf" {
		return nil, fmt.Errorf("format file tidak didukung (%s). Harap unggah file dengan format .xlsx atau .pdf", ext)
	}

	fileBytes, err := io.ReadAll(reader)
	if err != nil {
		return nil, fmt.Errorf("gagal membaca file: %w", err)
	}

	if len(fileBytes) == 0 {
		return nil, fmt.Errorf("file yang diunggah kosong")
	}

	var rawRows []RawImportRow
	var formatName string

	if ext == ".xlsx" {
		formatName = "Excel (.xlsx)"
		rawRows, err = s.parseExcelRows(fileBytes)
		if err != nil {
			return nil, fmt.Errorf("gagal memproses file Excel: %w", err)
		}
	} else {
		formatName = "PDF (.pdf)"
		rawRows, err = s.parsePDFRows(fileBytes)
		if err != nil {
			return nil, fmt.Errorf("gagal memproses file PDF: %w", err)
		}
	}

	if len(rawRows) == 0 {
		return nil, fmt.Errorf("tidak ditemukan data riwayat sensor yang valid di dalam file %s", fileName)
	}

	// Simpan ke database dengan deduplikasi
	return s.saveImportedRows(rawRows, formatName)
}

// parseExcelRows membaca seluruh baris data dari file Excel
func (s *SensorService) parseExcelRows(fileBytes []byte) ([]RawImportRow, error) {
	f, err := excelize.OpenReader(bytes.NewReader(fileBytes))
	if err != nil {
		return nil, err
	}
	defer f.Close()

	sheets := f.GetSheetList()
	var allRows []RawImportRow

	for _, sheet := range sheets {
		// Lewati sheet Ringkasan
		if strings.EqualFold(sheet, "Ringkasan") {
			continue
		}

		rows, err := f.GetRows(sheet)
		if err != nil || len(rows) < 2 {
			continue
		}

		// Cari header row
		headerIdx := -1
		colMap := make(map[string]int)

		for rIdx, row := range rows {
			rowColMap := make(map[string]int)
			for cIdx, colVal := range row {
				cleanVal := strings.ToLower(strings.TrimSpace(colVal))
				switch {
				case strings.Contains(cleanVal, "sensor_id") || strings.Contains(cleanVal, "id sensor"):
					rowColMap["sensor_id"] = cIdx
				case strings.Contains(cleanVal, "sensor_code") || strings.Contains(cleanVal, "kode"):
					rowColMap["sensor_code"] = cIdx
				case strings.Contains(cleanVal, "sensor_name") || strings.Contains(cleanVal, "nama sensor"):
					rowColMap["sensor_name"] = cIdx
				case strings.Contains(cleanVal, "sensor_value") || cleanVal == "nilai" || strings.Contains(cleanVal, "nilai sensor"):
					rowColMap["sensor_value"] = cIdx
				case cleanVal == "unit" || cleanVal == "satuan":
					rowColMap["unit"] = cIdx
				case cleanVal == "status":
					rowColMap["status"] = cIdx
				case strings.Contains(cleanVal, "kondisi"):
					rowColMap["kondisi"] = cIdx
				case strings.Contains(cleanVal, "keterangan") || strings.Contains(cleanVal, "pesan"):
					rowColMap["keterangan"] = cIdx
				case strings.Contains(cleanVal, "recorded_at") || strings.Contains(cleanVal, "utc"):
					rowColMap["recorded_at"] = cIdx
				case strings.Contains(cleanVal, "waktu_wib") || strings.Contains(cleanVal, "wib") || strings.Contains(cleanVal, "waktu"):
					rowColMap["waktu_wib"] = cIdx
				}
			}

			// Validasi jika baris ini adalah header tabel
			_, hasCode := rowColMap["sensor_code"]
			_, hasName := rowColMap["sensor_name"]
			_, hasVal := rowColMap["sensor_value"]
			if (hasCode || hasName) && hasVal {
				headerIdx = rIdx
				colMap = rowColMap
				break
			}
		}

		if headerIdx == -1 {
			continue
		}

		// Baca data baris setelah header
		for rIdx := headerIdx + 1; rIdx < len(rows); rIdx++ {
			row := rows[rIdx]
			if len(row) == 0 {
				continue
			}

			getCol := func(key string) string {
				idx, exists := colMap[key]
				if exists && idx < len(row) {
					return strings.TrimSpace(row[idx])
				}
				return ""
			}

			code := getCol("sensor_code")
			if code == "" && strings.HasPrefix(sheet, "SHU-") || strings.HasPrefix(sheet, "HUM-") ||
				strings.HasPrefix(sheet, "DOOR-") || strings.HasPrefix(sheet, "MOV-") ||
				strings.HasPrefix(sheet, "VBR-") || strings.HasPrefix(sheet, "SMK-") ||
				strings.HasPrefix(sheet, "LEAK-") {
				code = sheet
			}

			sensorName := getCol("sensor_name")
			if sensorName == "" && code != "" {
				sensorName = CodeToSensorNameMap[code]
			}

			valStr := getCol("sensor_value")
			val, _ := s.parseNumericValue(valStr)

			timeStr := getCol("recorded_at")
			if timeStr == "" {
				timeStr = getCol("waktu_wib")
			}
			t, err := s.parseFlexibleTimestamp(timeStr)
			if err != nil {
				continue // Skip baris tanpa timestamp valid
			}

			kondisi := getCol("kondisi")
			keterangan := getCol("keterangan")
			if kondisi == "" || kondisi == "-" {
				if strings.Contains(strings.ToLower(keterangan), "offline") || strings.EqualFold(getCol("status"), "offline") {
					kondisi = "Offline"
				} else {
					kondisi = "Normal"
				}
			}

			allRows = append(allRows, RawImportRow{
				SensorID:    getCol("sensor_id"),
				SensorCode:  code,
				SensorName:  sensorName,
				SensorValue: val,
				Unit:        getCol("unit"),
				Kondisi:     kondisi,
				Keterangan:  keterangan,
				RecordedAt:  t,
			})
		}
	}

	return allRows, nil
}

// parsePDFRows mengekstrak baris riwayat tabel dari dokumen PDF
func (s *SensorService) parsePDFRows(pdfBytes []byte) ([]RawImportRow, error) {
	reader, err := pdf.NewReader(bytes.NewReader(pdfBytes), int64(len(pdfBytes)))
	if err != nil {
		return nil, err
	}

	totalPage := reader.NumPage()
	var allRows []RawImportRow

	// Regex mendeteksi header setiap baris data tabel riwayat sensor:
	// Contoh: "1 27/10/2026 07:20 SHU-01" atau "10 23/05/2025 10:17:00 SHU-01"
	rowHeaderRegex := regexp.MustCompile(`(?:\b|\s+)\d+\s+(\d{2}/\d{2}/\d{4}\s+\d{2}:\d{2}(?::\d{2})?)\s+(SHU-01|SHU-02|HUM-01|HUM-02|DOOR-01|MOV-01|VBR-01|SMK-01|LEAK-01)\b`)

	for pageIdx := 1; pageIdx <= totalPage; pageIdx++ {
		p := reader.Page(pageIdx)
		if p.V.IsNull() || p.V.Key("Contents").Kind() == pdf.Null {
			continue
		}

		rows, err := p.GetTextByRow()
		if err != nil {
			continue
		}

		// Kumpulkan seluruh teks pada halaman ini secara terurut horizontal & vertikal
		var pageBuilder strings.Builder
		for _, row := range rows {
			sort.Slice(row.Content, func(i, j int) bool {
				return row.Content[i].X < row.Content[j].X
			})
			for _, item := range row.Content {
				str := strings.TrimSpace(item.S)
				if str != "" {
					pageBuilder.WriteString(str)
					pageBuilder.WriteString(" ")
				}
			}
			pageBuilder.WriteString("\n")
		}
		pageText := pageBuilder.String()

		// Cari seluruh kemunculan baris tabel pada halaman ini
		matches := rowHeaderRegex.FindAllStringSubmatchIndex(pageText, -1)
		if len(matches) == 0 {
			continue
		}

		for mIdx, loc := range matches {
			// Batas akhir segmen baris ini adalah awal dari baris berikutnya
			endSeg := len(pageText)
			if mIdx+1 < len(matches) {
				endSeg = matches[mIdx+1][0]
			}
			seg := pageText[loc[0]:endSeg]

			// Ambil grup tanggal dan kode sensor
			dateStr := pageText[loc[2]:loc[3]]
			codeStr := pageText[loc[4]:loc[5]]

			t, err := s.parseFlexibleTimestamp(dateStr)
			if err != nil {
				continue
			}

			sensorName := CodeToSensorNameMap[codeStr]
			if sensorName == "" {
				continue
			}

			// Ambil bagian setelah Kode Sensor
			afterCodeIdx := strings.Index(seg, codeStr)
			if afterCodeIdx == -1 {
				continue
			}
			rem := strings.TrimSpace(seg[afterCodeIdx+len(codeStr):])

			// Bersihkan teks footer halaman PDF (seperti "Halaman 1/6", "Halaman 3/6", dsb.)
			pageFooterRegex := regexp.MustCompile(`(?i)\s*Halaman\s+\d+(?:/\d+)?.*$`)
			rem = pageFooterRegex.ReplaceAllString(rem, "")
			if footIdx := strings.Index(rem, "SIGMA IoT Monitoring System"); footIdx != -1 {
				rem = strings.TrimSpace(rem[:footIdx])
			}

			// Cari kondisi (Kritis, Peringatan, Normal, Offline)
			kondisi := "Normal"
			kondisiIdx := -1
			for _, k := range []string{"Kritis", "Peringatan", "Normal", "Offline"} {
				if idx := strings.Index(rem, k); idx != -1 {
					kondisi = k
					kondisiIdx = idx
					break
				}
			}

			var val float64
			var keterangan string

			if kondisiIdx != -1 {
				beforeKondisi := strings.TrimSpace(rem[:kondisiIdx])
				afterKondisi := strings.TrimSpace(rem[kondisiIdx+len(kondisi):])
				keterangan = afterKondisi
				val, _ = s.extractValueFromSegment(beforeKondisi)
			} else {
				if strings.Contains(strings.ToLower(rem), "offline") {
					kondisi = "Offline"
				}
				val, _ = s.extractValueFromSegment(rem)
				keterangan = rem
			}

			keterangan = strings.TrimSpace(pageFooterRegex.ReplaceAllString(keterangan, ""))

			allRows = append(allRows, RawImportRow{
				SensorCode:  codeStr,
				SensorName:  sensorName,
				SensorValue: val,
				Kondisi:     kondisi,
				Keterangan:  keterangan,
				RecordedAt:  t,
			})
		}
	}

	return allRows, nil
}

// saveImportedRows menyimpan baris data ke database dengan proteksi deduplikasi
func (s *SensorService) saveImportedRows(rawRows []RawImportRow, formatName string) (*SensorImportResult, error) {
	if s.sensorRepo == nil {
		return &SensorImportResult{
			TotalRows:    len(rawRows),
			ImportedRows: len(rawRows),
			SkippedRows:  0,
			Format:       formatName,
		}, nil
	}

	allSensors, err := s.sensorRepo.GetAllSensorsWithConfig()
	if err != nil {
		return nil, fmt.Errorf("gagal memuat data sensor: %w", err)
	}

	sensorMapByCode := make(map[string]model.Sensor)
	sensorMapByName := make(map[string]model.Sensor)
	sensorMapByID := make(map[string]model.Sensor)

	for _, sn := range allSensors {
		code := SensorCodeMap[sn.SensorName]
		if code != "" {
			sensorMapByCode[code] = sn
		}
		sensorMapByName[strings.ToLower(sn.SensorName)] = sn
		sensorMapByID[sn.ID.String()] = sn
	}

	importedCount := 0
	skippedCount := 0
	sensorSummaryCount := make(map[string]int)
	batchSeen := make(map[string]int)

	for _, r := range rawRows {
		// Cari sensor yang cocok
		var targetSensor *model.Sensor

		if sn, ok := sensorMapByID[r.SensorID]; ok {
			targetSensor = &sn
		} else if sn, ok := sensorMapByCode[r.SensorCode]; ok {
			targetSensor = &sn
		} else if sn, ok := sensorMapByName[strings.ToLower(r.SensorName)]; ok {
			targetSensor = &sn
		}

		if targetSensor == nil {
			skippedCount++
			continue
		}

		recTime := r.RecordedAt
		batchKey := fmt.Sprintf("%s_%s", targetSensor.ID.String(), recTime.Format("20060102150405"))
		if count, seen := batchSeen[batchKey]; seen {
			// Jika ada data di detik/menit yang sama dalam satu batch (misal dari file PDF),
			// berikan penyesuaian detik agar baris data sah tidak terbuang/dianggap duplikat
			recTime = recTime.Add(time.Duration(count) * time.Second)
			batchSeen[batchKey] = count + 1
		} else {
			batchSeen[batchKey] = 1
		}

		// Cek apakah data pada timestamp ini sudah ada di database (deduplikasi data yang sudah ada sebelumnya)
		exists, err := s.sensorRepo.CheckTelemetryExists(targetSensor.ID, recTime)
		if err == nil && exists {
			skippedCount++
			continue
		}

		// Insert telemetry
		telID := uuid.New()
		telemetry := model.SensorTelemetry{
			ID:          telID,
			SensorID:    targetSensor.ID,
			SensorValue: r.SensorValue,
			RecordedAt:  recTime,
		}

		if err := s.sensorRepo.SaveTelemetry(&telemetry); err != nil {
			skippedCount++
			continue
		}

		// Jika kondisi selain Normal atau memiliki pesan khusus (Offline / Anomali / Pemulihan), buat alarm terkait
		if r.Kondisi != "Normal" || r.Keterangan != "" {
			msg := r.Keterangan
			if msg == "" {
				if r.Kondisi == "Offline" {
					msg = utils.GetDeviceStatusTelemetryMessage(targetSensor.SensorName, "Offline", false)
				} else {
					msg = utils.GenerateTelemetryMessage(targetSensor.SensorName, targetSensor.SensorType, r.SensorValue, 0)
				}
			}

			resolvedTime := recTime.Add(10 * time.Minute)
			status := "Selesai"

			alarm := model.Alarm{
				ID:                uuid.New(),
				SensorID:          targetSensor.ID,
				SensorTelemetryID: telID,
				AlarmLevel:        r.Kondisi,
				Message:           msg,
				Status:            status,
				TriggeredAt:       recTime,
				ResolvedAt:        &resolvedTime,
			}
			_ = s.sensorRepo.SaveAlarm(&alarm)
		}

		importedCount++
		code := SensorCodeMap[targetSensor.SensorName]
		sensorSummaryCount[code]++
	}

	// Buat rincian summary
	var summaries []ImportedSensorSummary
	for code, count := range sensorSummaryCount {
		summaries = append(summaries, ImportedSensorSummary{
			SensorCode: code,
			SensorName: CodeToSensorNameMap[code],
			Count:      count,
		})
	}
	sort.Slice(summaries, func(i, j int) bool {
		return summaries[i].SensorCode < summaries[j].SensorCode
	})

	return &SensorImportResult{
		TotalRows:    len(rawRows),
		ImportedRows: importedCount,
		SkippedRows:  skippedCount,
		Format:       formatName,
		Details:      summaries,
	}, nil
}

// Helper: parse string angka/desimal atau representasi diskrit ramah manusia
func (s *SensorService) parseNumericValue(valStr string) (float64, error) {
	valStr = strings.TrimSpace(valStr)
	lower := strings.ToLower(valStr)

	// Dukungan nilai diskrit ramah manusia
	if strings.Contains(lower, "tidak") || strings.Contains(lower, "tertutup") || strings.Contains(lower, "aman") {
		return 0.0, nil
	}
	if strings.Contains(lower, "terdeteksi") || strings.Contains(lower, "terbuka") || strings.Contains(lower, "aktif") || strings.Contains(lower, "bocor") || strings.Contains(lower, "bahaya") {
		return 1.0, nil
	}

	valStr = strings.ReplaceAll(valStr, ",", ".")
	// Hilangkan unit jika ada (misal °C, %, dll)
	clean := regexp.MustCompile(`[-+]?[0-9]*\.?[0-9]+`).FindString(valStr)
	if clean == "" {
		return 0.0, nil
	}
	return strconv.ParseFloat(clean, 64)
}

// Helper: ekstrak nilai float atau representasi diskrit dari teks segmen PDF
func (s *SensorService) extractValueFromSegment(seg string) (float64, error) {
	lower := strings.ToLower(seg)

	// Cek teks diskrit ramah manusia
	if strings.Contains(lower, "tidak terdeteksi") || strings.Contains(lower, "tertutup") || strings.Contains(lower, "aman") {
		return 0.0, nil
	}
	if strings.Contains(lower, "terdeteksi") || strings.Contains(lower, "terbuka") || strings.Contains(lower, "aktif") || strings.Contains(lower, "bocor") || strings.Contains(lower, "bahaya") {
		return 1.0, nil
	}

	matches := regexp.MustCompile(`[-+]?[0-9]*\.?[0-9]+`).FindAllString(seg, -1)
	if len(matches) == 0 {
		return 0.0, nil
	}
	// Ambil angka terakhir sebelum kolom kondisi (biasanya nilai sensor)
	lastNum := matches[len(matches)-1]
	return strconv.ParseFloat(lastNum, 64)
}

// Helper: parse timestamp dengan beragam format standar
func (s *SensorService) parseFlexibleTimestamp(ts string) (time.Time, error) {
	ts = strings.TrimSpace(ts)
	if ts == "" {
		return time.Time{}, fmt.Errorf("timestamp kosong")
	}

	loc := time.FixedZone("WIB", 7*3600)

	formats := []string{
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"02/01/2006 15:04:05",
		"02/01/2006 15:04",
		"02-01-2006 15:04:05",
		"02-01-2006 15:04",
	}

	for _, layout := range formats {
		if t, err := time.ParseInLocation(layout, ts, loc); err == nil {
			return t, nil
		}
		if t, err := time.Parse(layout, ts); err == nil {
			return t.In(loc), nil
		}
	}

	return time.Time{}, fmt.Errorf("format timestamp tidak dikenali: %s", ts)
}
