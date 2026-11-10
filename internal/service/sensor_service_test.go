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

func TestBuildSensorThresholdDetails(t *testing.T) {
	tests := []struct {
		name          string
		sensorType    string
		expectedItems int
	}{
		{
			name:          "Suhu Ruang Server",
			sensorType:    "Suhu",
			expectedItems: 3,
		},
		{
			name:          "Kelembapan Ruang Server",
			sensorType:    "Kelembapan",
			expectedItems: 5,
		},
		{
			name:          "Deteksi Asap",
			sensorType:    "Asap",
			expectedItems: 2,
		},
		{
			name:          "Pintu Ruang Server",
			sensorType:    "Pintu",
			expectedItems: 2,
		},
		{
			name:          "Deteksi Getaran",
			sensorType:    "Getaran",
			expectedItems: 2,
		},
		{
			name:          "Deteksi Kebocoran Air",
			sensorType:    "Kebocoran Air",
			expectedItems: 2,
		},
		{
			name:          "Deteksi Gerakan",
			sensorType:    "Gerakan",
			expectedItems: 2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			items := buildSensorThresholdDetails(tt.name, tt.sensorType, nil)
			if len(items) != tt.expectedItems {
				t.Errorf("buildSensorThresholdDetails(%s) items len = %d; want %d", tt.name, len(items), tt.expectedItems)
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

	// Verify metadata labels (Sheet 1 & Detail symmetrical at A11)
	lblRingkasan, _ := f.GetCellValue("Ringkasan", "A11")
	if lblRingkasan != "Rentang Tanggal" {
		t.Errorf("Ringkasan A11 = %s; want 'Rentang Tanggal'", lblRingkasan)
	}
	lblDetail, _ := f.GetCellValue("SHU-01", "A11")
	if lblDetail != "Rentang Tanggal" {
		t.Errorf("SHU-01 A11 = %s; want 'Rentang Tanggal'", lblDetail)
	}

	// Verify Detail sheet headers (Pure Mirror with PDF: 8 columns)
	hWaktu, _ := f.GetCellValue("SHU-01", "B15")
	hKode, _ := f.GetCellValue("SHU-01", "C15")
	hNilai, _ := f.GetCellValue("SHU-01", "E15")
	hKet, _ := f.GetCellValue("SHU-01", "H15")
	if hWaktu != "Waktu" {
		t.Errorf("SHU-01 B15 = %s; want 'Waktu'", hWaktu)
	}
	if hKode != "Kode Sensor" {
		t.Errorf("SHU-01 C15 = %s; want 'Kode Sensor'", hKode)
	}
	if hNilai != "Nilai" {
		t.Errorf("SHU-01 E15 = %s; want 'Nilai'", hNilai)
	}
	if hKet != "Keterangan" {
		t.Errorf("SHU-01 H15 = %s; want 'Keterangan'", hKet)
	}

	// Verify human-friendly display value on detail sheet
	valShu16, _ := f.GetCellValue("SHU-01", "E16")
	if valShu16 != "24.5 °C" {
		t.Errorf("SHU-01 E16 = %s; want '24.5 °C'", valShu16)
	}
	valSmk16, _ := f.GetCellValue("SMK-01", "E16")
	if valSmk16 != "Terdeteksi" {
		t.Errorf("SMK-01 E16 = %s; want 'Terdeteksi'", valSmk16)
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

func TestSensorExportFormatStrictness(t *testing.T) {
	svc := &SensorService{}

	// format = excel harus ditolak
	_, _, _, err := svc.ExportSensorHistory("", "", "", "excel")
	if err == nil {
		t.Error("expected error for format='excel', got nil")
	}

	// format = csv harus ditolak
	_, _, _, err = svc.ExportSensorHistory("", "", "", "csv")
	if err == nil {
		t.Error("expected error for format='csv', got nil")
	}
}

func TestDynamicThresholdDetailsAndEvaluation(t *testing.T) {
	// 1. Uji perubahan konfigurasi Suhu (Normal >= 0, Peringatan >= 28, Kritis >= 32)
	suhuConfigs := []model.SensorConfiguration{
		{SeverityLevel: model.SeverityNormal, MinThreshold: 0, MaxThreshold: 27},
		{SeverityLevel: model.SeverityPeringatan, MinThreshold: 28, MaxThreshold: 31},
		{SeverityLevel: model.SeverityKritis, MinThreshold: 32, MaxThreshold: 100},
	}

	suhuDetails := buildSensorThresholdDetails("Suhu Ruang Server", "Suhu", suhuConfigs)
	if len(suhuDetails) != 3 {
		t.Fatalf("expected 3 threshold items for Suhu, got %d", len(suhuDetails))
	}
	if suhuDetails[1].Value != 28 {
		t.Errorf("expected Peringatan value 28, got %v", suhuDetails[1].Value)
	}
	if suhuDetails[2].Value != 32 {
		t.Errorf("expected Kritis value 32, got %v", suhuDetails[2].Value)
	}

	// Evaluasi angka desimal dengan konfigurasi baru (27.5 °C sekarang harus masih Normal!)
	status, _, _ := EvaluateSensorWithConfigs("Suhu", 27.5, 0, suhuConfigs)
	if status != model.SeverityNormal {
		t.Errorf("expected 27.5 °C to be Normal when Peringatan is >= 28, got %s", status)
	}
	status, _, _ = EvaluateSensorWithConfigs("Suhu", 28.0, 0, suhuConfigs)
	if status != model.SeverityPeringatan {
		t.Errorf("expected 28.0 °C to be Peringatan, got %s", status)
	}
	status, _, _ = EvaluateSensorWithConfigs("Suhu", 32.0, 0, suhuConfigs)
	if status != model.SeverityKritis {
		t.Errorf("expected 32.0 °C to be Kritis, got %s", status)
	}

	// 2. Uji perubahan konfigurasi Kelembapan (Kritis <= 25, Peringatan >= 26, Normal >= 35, Peringatan >= 65, Kritis >= 75)
	humConfigs := []model.SensorConfiguration{
		{SeverityLevel: model.SeverityKritis, MinThreshold: 0, MaxThreshold: 25},
		{SeverityLevel: model.SeverityPeringatan, MinThreshold: 26, MaxThreshold: 34},
		{SeverityLevel: model.SeverityNormal, MinThreshold: 35, MaxThreshold: 64},
		{SeverityLevel: model.SeverityPeringatan, MinThreshold: 65, MaxThreshold: 74},
		{SeverityLevel: model.SeverityKritis, MinThreshold: 75, MaxThreshold: 100},
	}

	details := buildSensorThresholdDetails("Kelembapan Ruang Server", "Kelembapan", humConfigs)
	if len(details) != 5 {
		t.Fatalf("expected 5 threshold detail rows for Kelembapan, got %d", len(details))
	}
	if details[0].Operator != "<=" || details[0].Value != 25 {
		t.Errorf("expected first row <= 25, got %s %v", details[0].Operator, details[0].Value)
	}
	if details[1].Operator != ">=" || details[1].Value != 26 {
		t.Errorf("expected second row >= 26, got %s %v", details[1].Operator, details[1].Value)
	}
	if details[2].Operator != ">=" || details[2].Value != 35 {
		t.Errorf("expected third row >= 35, got %s %v", details[2].Operator, details[2].Value)
	}
	if details[3].Operator != ">=" || details[3].Value != 65 {
		t.Errorf("expected fourth row >= 65, got %s %v", details[3].Operator, details[3].Value)
	}
	if details[4].Operator != ">=" || details[4].Value != 75 {
		t.Errorf("expected fifth row >= 75, got %s %v", details[4].Operator, details[4].Value)
	}

	// Evaluasi pembacaan Kelembapan terhadap konfigurasi baru
	status, _, _ = EvaluateSensorWithConfigs("Kelembapan", 25.0, 0, humConfigs)
	if status != model.SeverityKritis {
		t.Errorf("expected 25.0 %% to be Kritis, got %s", status)
	}
	status, _, _ = EvaluateSensorWithConfigs("Kelembapan", 30.0, 0, humConfigs)
	if status != model.SeverityPeringatan {
		t.Errorf("expected 30.0 %% to be Peringatan, got %s", status)
	}
	status, _, _ = EvaluateSensorWithConfigs("Kelembapan", 64.5, 0, humConfigs)
	if status != model.SeverityNormal {
		t.Errorf("expected 64.5 %% to be Normal when Peringatan Atas is >= 65, got %s", status)
	}

	// 3. Uji Pintu (DOOR-01) & Getaran (VBR-01): Normal tidak bisa diedit, Peringatan/Kritis bisa diedit
	pintuConfigs := []model.SensorConfiguration{
		{SeverityLevel: model.SeverityNormal, MinThreshold: 0, MaxThreshold: 9},
		{SeverityLevel: model.SeverityPeringatan, MinThreshold: 10, MaxThreshold: 100},
	}
	pintuDetails := buildSensorThresholdDetails("Pintu Ruang Server", "Pintu", pintuConfigs)
	if !isSensorEditable("Pintu") {
		t.Errorf("expected Pintu to be editable")
	}
	if pintuDetails[0].IsEditable {
		t.Errorf("expected Pintu Normal row to be non-editable (is_editable=false)")
	}
	if !pintuDetails[1].IsEditable || pintuDetails[1].Value != 10 {
		t.Errorf("expected Pintu Peringatan row to be editable with value 10, got is_editable=%v value=%v", pintuDetails[1].IsEditable, pintuDetails[1].Value)
	}

	vbrConfigs := []model.SensorConfiguration{
		{SeverityLevel: model.SeverityNormal, MinThreshold: 0, MaxThreshold: 7},
		{SeverityLevel: model.SeverityKritis, MinThreshold: 8, MaxThreshold: 100},
	}
	vbrDetails := buildSensorThresholdDetails("Deteksi Getaran", "Getaran", vbrConfigs)
	if !isSensorEditable("Getaran") {
		t.Errorf("expected Getaran to be editable")
	}
	if vbrDetails[0].IsEditable {
		t.Errorf("expected Getaran Normal row to be non-editable (is_editable=false)")
	}
	if !vbrDetails[1].IsEditable || vbrDetails[1].Value != 8 {
		t.Errorf("expected Getaran Kritis row to be editable with value 8, got is_editable=%v value=%v", vbrDetails[1].IsEditable, vbrDetails[1].Value)
	}

	// 4. Uji Kebocoran Air, Gerakan, dan Asap: Read-only sepenuhnya (is_editable=false)
	for _, st := range []string{"Kebocoran Air", "Gerakan", "Asap"} {
		if isSensorEditable(st) {
			t.Errorf("expected %s to be non-editable (read-only)", st)
		}
		d := buildSensorThresholdDetails(st, st, nil)
		for _, row := range d {
			if row.IsEditable {
				t.Errorf("expected all rows in %s to have is_editable=false", st)
			}
		}
	}
}
