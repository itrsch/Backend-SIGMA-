package service

import (
	"bytes"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"server-room-auth/internal/model"
)

func TestSensorCodeMap(t *testing.T) {
	expected := map[string]string{
		"Suhu Ruang Server":       "SHU-01",
		"Suhu Rak Server":         "SHU-02",
		"Kelembapan Ruang Server": "HUM-01",
		"Kelembapan Rak Server":   "HUM-02",
		"Deteksi Asap":            "SMK-01",
		"Pintu Ruang Server":      "DOOR-01",
		"Deteksi Getaran":         "VBR-01",
		"Deteksi Kebocoran Air":   "LEAK-01",
		"Deteksi Gerakan":         "MOV-01",
	}

	for sensorName, code := range expected {
		if SensorCodeMap[sensorName] != code {
			t.Errorf("SensorCodeMap[%s] = %s; want %s", sensorName, SensorCodeMap[sensorName], code)
		}
		if CodeToSensorNameMap[code] != sensorName {
			t.Errorf("CodeToSensorNameMap[%s] = %s; want %s", code, CodeToSensorNameMap[code], sensorName)
		}
	}
}

func TestFormatSensorThreshold(t *testing.T) {
	tests := []struct {
		name          string
		expectedItems int
	}{
		{
			name:          "Suhu Ruang Server",
			expectedItems: 3,
		},
		{
			name:          "Kelembapan Ruang Server",
			expectedItems: 3,
		},
		{
			name:          "Deteksi Asap",
			expectedItems: 2,
		},
		{
			name:          "Pintu Ruang Server",
			expectedItems: 2,
		},
		{
			name:          "Deteksi Getaran",
			expectedItems: 2,
		},
		{
			name:          "Deteksi Kebocoran Air",
			expectedItems: 2,
		},
		{
			name:          "Deteksi Gerakan",
			expectedItems: 2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			items := formatSensorThreshold(tt.name)
			if len(items) != tt.expectedItems {
				t.Errorf("formatSensorThreshold(%s) items len = %d; want %d", tt.name, len(items), tt.expectedItems)
			}
		})
	}
}

func TestDurationSensorEvaluation(t *testing.T) {
	svc := &SensorService{}
	now := time.Now()

	// 1. Deteksi Gerakan: Langsung Kritis saat aktif
	svc.TriggerDetection("Deteksi Gerakan", now)
	val, status := svc.EvaluateDurationSensor("Deteksi Gerakan", now.Add(1*time.Second))
	if status != "Kritis" {
		t.Errorf("EvaluateDurationSensor (Gerakan aktif) status = %s; want Kritis", status)
	}
	if val != 1.0 {
		t.Errorf("EvaluateDurationSensor (Gerakan aktif) val = %f; want 1.0", val)
	}

	// 2. Deteksi Getaran: Di bawah 5 detik = Normal
	svc.TriggerDetection("Deteksi Getaran", now)
	val, status = svc.EvaluateDurationSensor("Deteksi Getaran", now.Add(2*time.Second))
	if status != "Normal" {
		t.Errorf("EvaluateDurationSensor (Getaran <5s) status = %s; want Normal", status)
	}
	if val != 0.0 {
		t.Errorf("EvaluateDurationSensor (Getaran <5s) val = %f; want 0.0", val)
	}

	// 3. Deteksi Getaran: Di atas 5 detik berkelanjutan = Kritis
	svc.TriggerDetection("Deteksi Getaran", now.Add(2*time.Second))
	svc.TriggerDetection("Deteksi Getaran", now.Add(4*time.Second))
	svc.TriggerDetection("Deteksi Getaran", now.Add(5500*time.Millisecond))
	val, status = svc.EvaluateDurationSensor("Deteksi Getaran", now.Add(5500*time.Millisecond))
	if status != "Kritis" {
		t.Errorf("EvaluateDurationSensor (Getaran >=5s) status = %s; want Kritis", status)
	}
	if val != 1.0 {
		t.Errorf("EvaluateDurationSensor (Getaran >=5s) val = %f; want 1.0", val)
	}

	// 4. Pintu Ruang Server: Terbuka >= 5 Menit (300s) = Peringatan
	pintuStart := now.Add(10 * time.Minute)
	for sec := 0; sec <= 310; sec += 5 {
		svc.TriggerDetection("Pintu Ruang Server", pintuStart.Add(time.Duration(sec)*time.Second))
	}
	val, status = svc.EvaluateDurationSensor("Pintu Ruang Server", pintuStart.Add(310*time.Second))
	if status != "Peringatan" {
		t.Errorf("EvaluateDurationSensor (Pintu >= 300s) status = %s; want Peringatan", status)
	}
	if val != 1.0 {
		t.Errorf("EvaluateDurationSensor (Pintu >= 300s) val = %f; want 1.0", val)
	}
}

func TestGenerateExportExcelAndPDF(t *testing.T) {
	svc := &SensorService{}
	now := time.Now()

	selectedSensors := []model.Sensor{
		{
			SensorName: "Suhu Ruang Server",
			SensorType: "Suhu",
			Unit:       "°C",
		},
		{
			SensorName: "Deteksi Asap",
			SensorType: "Asap",
			Unit:       "Boolean",
		},
	}

	dataPerSensor := map[string][]ExportTelemetryRow{
		"SHU-01": {
			{
				SensorCode:  "SHU-01",
				SensorName:  "Suhu Ruang Server",
				SensorType:  "Suhu",
				SensorValue: 24.5,
				Unit:        "°C",
				Kondisi:     "Normal",
				Keterangan:  "Data diterima",
				RecordedAt:  now,
			},
			{
				SensorCode:  "SHU-01",
				SensorName:  "Suhu Ruang Server",
				SensorType:  "Suhu",
				SensorValue: 42.0,
				Unit:        "°C",
				Kondisi:     "Kritis",
				Keterangan:  "Suhu di atas 40°C",
				RecordedAt:  now,
			},
		},
		"SMK-01": {
			{
				SensorCode:  "SMK-01",
				SensorName:  "Deteksi Asap",
				SensorType:  "Asap",
				SensorValue: 1.0,
				Unit:        "Boolean",
				Kondisi:     "Kritis",
				Keterangan:  "Asap pekat terdeteksi",
				RecordedAt:  now,
			},
		},
	}

	allRows := append(dataPerSensor["SHU-01"], dataPerSensor["SMK-01"]...)

	// 1. Test Excel Generation
	excelBytes, err := svc.generateExportExcel(dataPerSensor, selectedSensors, nil, nil, now)
	if err != nil {
		t.Fatalf("generateExportExcel error: %v", err)
	}
	if len(excelBytes) == 0 {
		t.Fatal("generateExportExcel produced empty bytes")
	}

	// Verify Excel sheet headers and counts
	f, err := excelize.OpenReader(bytes.NewReader(excelBytes))
	if err != nil {
		t.Fatalf("OpenReader error: %v", err)
	}
	defer f.Close()

	hNorm, _ := f.GetCellValue("Ringkasan", "F15")
	hWarn, _ := f.GetCellValue("Ringkasan", "G15")
	hCrit, _ := f.GetCellValue("Ringkasan", "H15")
	hOff, _ := f.GetCellValue("Ringkasan", "I15")

	if hNorm != "Normal" || hWarn != "Peringatan" || hCrit != "Kritis" || hOff != "Offline" {
		t.Errorf("Headers mismatch: F15=%s, G15=%s, H15=%s, I15=%s", hNorm, hWarn, hCrit, hOff)
	}

	// Row 16 (SHU-01): Normal=1, Kritis=1
	valNorm, _ := f.GetCellValue("Ringkasan", "F16")
	valCrit, _ := f.GetCellValue("Ringkasan", "H16")
	if valNorm != "1" || valCrit != "1" {
		t.Errorf("SHU-01 count mismatch: Normal=%s, Kritis=%s", valNorm, valCrit)
	}

	// Row 17 (SMK-01): Normal=0, Kritis=1
	valNormSmk, _ := f.GetCellValue("Ringkasan", "F17")
	valCritSmk, _ := f.GetCellValue("Ringkasan", "H17")
	if valNormSmk != "0" || valCritSmk != "1" {
		t.Errorf("SMK-01 count mismatch: Normal=%s, Kritis=%s", valNormSmk, valCritSmk)
	}

	// Verify metadata labels
	lblRingkasan, _ := f.GetCellValue("Ringkasan", "A11")
	if lblRingkasan != "Rentang Tanggal" {
		t.Errorf("Ringkasan A11 = %s; want 'Rentang Tanggal'", lblRingkasan)
	}
	lblDetail, _ := f.GetCellValue("SHU-01", "A13")
	if lblDetail != "Rentang Tanggal" {
		t.Errorf("SHU-01 A13 = %s; want 'Rentang Tanggal'", lblDetail)
	}

	// 2. Test PDF Generation
	pdfBytes, err := svc.generateExportPDF(allRows, selectedSensors, nil, nil, now)
	if err != nil {
		t.Fatalf("generateExportPDF error: %v", err)
	}
	if len(pdfBytes) == 0 {
		t.Fatal("generateExportPDF produced empty bytes")
	}
}

