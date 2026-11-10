package service

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"server-room-auth/internal/model"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
)

func TestParseFlexibleTimestamp(t *testing.T) {
	svc := &SensorService{}

	cases := []struct {
		input       string
		expectedDay int
		expectedHr  int
		expectedMin int
	}{
		{"2025-05-23T10:17:00+07:00", 23, 10, 17},
		{"2025-05-23 10:17:00", 23, 10, 17},
		{"23/05/2025 10:17:00", 23, 10, 17},
		{"23/05/2025 10:17", 23, 10, 17},
		{"23-05-2025 10:17:00", 23, 10, 17},
	}

	for _, c := range cases {
		ts, err := svc.parseFlexibleTimestamp(c.input)
		if err != nil {
			t.Errorf("parseFlexibleTimestamp(%s) error = %v", c.input, err)
			continue
		}
		if ts.Day() != c.expectedDay || ts.Hour() != c.expectedHr || ts.Minute() != c.expectedMin {
			t.Errorf("parseFlexibleTimestamp(%s) got %v; want day %d hr %d min %d",
				c.input, ts, c.expectedDay, c.expectedHr, c.expectedMin)
		}
	}
}

func TestParseNumericValue(t *testing.T) {
	svc := &SensorService{}

	cases := []struct {
		input    string
		expected float64
	}{
		{"28.3", 28.3},
		{"28,3", 28.3},
		{"28.3 °C", 28.3},
		{"52.0 %", 52.0},
		{"Terdeteksi", 1.0},
		{"Tidak Terdeteksi", 0.0},
		{"Terbuka", 1.0},
		{"Tertutup", 0.0},
		{"Aman", 0.0},
		{"1", 1.0},
		{"0", 0.0},
		{"", 0.0},
	}

	for _, c := range cases {
		val, err := svc.parseNumericValue(c.input)
		if err != nil {
			t.Errorf("parseNumericValue(%s) error = %v", c.input, err)
			continue
		}
		if val != c.expected {
			t.Errorf("parseNumericValue(%s) = %f; want %f", c.input, val, c.expected)
		}
	}
}

func TestImportFromExcel(t *testing.T) {
	svc := &SensorService{}
	now := time.Now()

	// 1. Buat file Excel dengan format yang sama persis seperti hasil Export
	f := excelize.NewFile()
	sheetName := "SHU-01"
	f.NewSheet(sheetName)

	headers := []string{"No", "sensor_id", "sensor_code", "sensor_name", "sensor_value", "unit", "kondisi", "keterangan", "recorded_at", "waktu_wib"}
	for colIdx, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(colIdx+1, 6)
		f.SetCellValue(sheetName, cell, h)
	}

	// Baris 7: Peringatan Suhu
	id1 := uuid.New().String()
	f.SetCellValue(sheetName, "A7", 1)
	f.SetCellValue(sheetName, "B7", id1)
	f.SetCellValue(sheetName, "C7", "SHU-01")
	f.SetCellValue(sheetName, "D7", "Suhu Ruang Server")
	f.SetCellValue(sheetName, "E7", 28.3)
	f.SetCellValue(sheetName, "F7", "°C")
	f.SetCellValue(sheetName, "G7", "Peringatan")
	f.SetCellValue(sheetName, "H7", "Suhu pada ruang server mencapai 28.3 °C")
	f.SetCellValue(sheetName, "I7", now.Format(time.RFC3339))
	f.SetCellValue(sheetName, "J7", now.Format("02/01/2006 15:04:05"))

	// Baris 8: Kritis Suhu
	id2 := uuid.New().String()
	f.SetCellValue(sheetName, "A8", 2)
	f.SetCellValue(sheetName, "B8", id2)
	f.SetCellValue(sheetName, "C8", "SHU-01")
	f.SetCellValue(sheetName, "D8", "Suhu Ruang Server")
	f.SetCellValue(sheetName, "E8", 30.5)
	f.SetCellValue(sheetName, "F8", "°C")
	f.SetCellValue(sheetName, "G8", "Kritis")
	f.SetCellValue(sheetName, "H8", "Suhu pada ruang server mencapai 30.5 °C")
	f.SetCellValue(sheetName, "I8", now.Add(1*time.Minute).Format(time.RFC3339))
	f.SetCellValue(sheetName, "J8", now.Add(1*time.Minute).Format("02/01/2006 15:04:05"))

	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatalf("f.Write error: %v", err)
	}

	// 2. Import Excel tanpa database (validasi parsing)
	result, err := svc.ImportSensorHistory(bytes.NewReader(buf.Bytes()), "riwayat-test.xlsx")
	if err != nil {
		t.Fatalf("ImportSensorHistory error: %v", err)
	}

	if result.TotalRows != 2 {
		t.Errorf("result.TotalRows = %d; want 2", result.TotalRows)
	}
	if result.Format != "Excel (.xlsx)" {
		t.Errorf("result.Format = %s; want Excel (.xlsx)", result.Format)
	}
}

func TestImportFromPDF(t *testing.T) {
	svc := &SensorService{}
	now := time.Now()

	selectedSensors := []model.Sensor{
		{
			SensorName: "Suhu Ruang Server",
			SensorType: "Suhu",
			Unit:       "°C",
		},
	}

	rows := []ExportTelemetryRow{
		{
			SensorCode:  "SHU-01",
			SensorName:  "Suhu Ruang Server",
			SensorType:  "Suhu",
			SensorValue: 28.3,
			Unit:        "°C",
			Kondisi:     "Peringatan",
			Keterangan:  "Suhu pada ruang server mencapai 28.3 °C",
			RecordedAt:  now,
		},
		{
			SensorCode:  "SHU-01",
			SensorName:  "Suhu Ruang Server",
			SensorType:  "Suhu",
			SensorValue: 30.5,
			Unit:        "°C",
			Kondisi:     "Kritis",
			Keterangan:  "Suhu pada ruang server mencapai 30.5 °C",
			RecordedAt:  now.Add(1 * time.Minute),
		},
	}

	// 1. Generate PDF dari export service
	pdfBytes, err := svc.generateExportPDF(rows, selectedSensors, nil, nil, now)
	if err != nil {
		t.Fatalf("generateExportPDF error: %v", err)
	}

	// 2. Import PDF kembali
	result, err := svc.ImportSensorHistory(bytes.NewReader(pdfBytes), "riwayat-test.pdf")
	if err != nil {
		t.Fatalf("ImportSensorHistory (PDF) error: %v", err)
	}

	if result.TotalRows != 2 {
		t.Errorf("result.TotalRows = %d; want 2", result.TotalRows)
	}
	if result.Format != "PDF (.pdf)" {
		t.Errorf("result.Format = %s; want PDF (.pdf)", result.Format)
	}
}

func TestImportFromGeneratedExcel(t *testing.T) {
	svc := &SensorService{}
	now := time.Now()

	selectedSensors := []model.Sensor{
		{
			SensorName: "Suhu Ruang Server",
			SensorType: "Suhu",
			Unit:       "°C",
		},
	}

	dataPerSensor := map[string][]ExportTelemetryRow{
		"SHU-01": {
			{
				SensorID:    uuid.New().String(),
				SensorCode:  "SHU-01",
				SensorName:  "Suhu Ruang Server",
				SensorType:  "Suhu",
				SensorValue: 28.3,
				Unit:        "°C",
				Kondisi:     "Peringatan",
				Keterangan:  "Suhu pada ruang server mencapai 28.3 °C",
				RecordedAt:  now,
			},
			{
				SensorID:    uuid.New().String(),
				SensorCode:  "SHU-01",
				SensorName:  "Suhu Ruang Server",
				SensorType:  "Suhu",
				SensorValue: 30.5,
				Unit:        "°C",
				Kondisi:     "Kritis",
				Keterangan:  "Suhu pada ruang server mencapai 30.5 °C",
				RecordedAt:  now.Add(1 * time.Minute),
			},
		},
	}

	// 1. Generate Excel via generateExportExcel (with Kop Surat, Times New Roman, Row 9 headers)
	excelBytes, err := svc.generateExportExcel(dataPerSensor, selectedSensors, nil, nil, now)
	if err != nil {
		t.Fatalf("generateExportExcel error: %v", err)
	}

	// 2. Import Excel kembali
	result, err := svc.ImportSensorHistory(bytes.NewReader(excelBytes), "riwayat-generated.xlsx")
	if err != nil {
		t.Fatalf("ImportSensorHistory (Generated Excel) error: %v", err)
	}

	if result.TotalRows != 2 {
		t.Errorf("result.TotalRows = %d; want 2", result.TotalRows)
	}
	if result.Format != "Excel (.xlsx)" {
		t.Errorf("result.Format = %s; want Excel (.xlsx)", result.Format)
	}
}

func TestRejectUnsupportedFileFormat(t *testing.T) {
	svc := &SensorService{}

	dummyContent := strings.NewReader("No,Sensor,Value\n1,SHU-01,25.0")
	_, err := svc.ImportSensorHistory(dummyContent, "data.csv")
	if err == nil {
		t.Errorf("ImportSensorHistory should reject .csv format")
	}

	dummyTxt := strings.NewReader("test data")
	_, err = svc.ImportSensorHistory(dummyTxt, "data.txt")
	if err == nil {
		t.Errorf("ImportSensorHistory should reject .txt format")
	}
}
