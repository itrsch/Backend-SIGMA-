package service

import (
	"bytes"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestReportStatistics_NilSafe(t *testing.T) {
	svc := NewReportService(nil, nil)
	stats, err := svc.GetReportStatistics("Semua Sensor", "", "")
	if err != nil {
		t.Fatalf("GetReportStatistics nil-safe gagal: %v", err)
	}

	if stats.TicketDistribution.TotalTickets != 0 {
		t.Errorf("Total tickets harus 0 saat repo nil, didapat: %d", stats.TicketDistribution.TotalTickets)
	}

	if stats.ConditionDistribution.TotalRecords != 0 {
		t.Errorf("Total records fallback harus 0 saat repo nil, didapat: %d", stats.ConditionDistribution.TotalRecords)
	}

	if len(stats.ConditionDistribution.Items) != 4 {
		t.Errorf("Jumlah kondisi sensor harus 4 (Normal, Peringatan, Kritis, Offline), didapat: %d", len(stats.ConditionDistribution.Items))
	}
}

func TestReportExportFormatStrictness(t *testing.T) {
	svc := NewReportService(nil, nil)

	// Format valid: xlsx
	_, _, errXlsx := svc.ExportReport("xlsx", "Semua Sensor", "", "")
	if errXlsx != nil {
		t.Errorf("Format xlsx harus didukung, error: %v", errXlsx)
	}

	// Format valid: pdf
	_, _, errPdf := svc.ExportReport("pdf", "Semua Sensor", "", "")
	if errPdf != nil {
		t.Errorf("Format pdf harus didukung, error: %v", errPdf)
	}

	// Format dilarang: csv
	_, _, errCsv := svc.ExportReport("csv", "Semua Sensor", "", "")
	if errCsv != ErrUnsupportedExportFormat {
		t.Errorf("Format csv harus ditolak dengan ErrUnsupportedExportFormat, didapat: %v", errCsv)
	}

	// Format dilarang: docx
	_, _, errDoc := svc.ExportReport("docx", "Semua Sensor", "", "")
	if errDoc != ErrUnsupportedExportFormat {
		t.Errorf("Format docx harus ditolak dengan ErrUnsupportedExportFormat, didapat: %v", errDoc)
	}
}

func TestReportExcelMultiSheetStructure(t *testing.T) {
	svc := NewReportService(nil, nil)

	fileBytes, filename, err := svc.ExportReport("xlsx", "Semua Sensor", "2026-11-01", "2026-11-16")
	if err != nil {
		t.Fatalf("Gagal menghasilkan berkas excel report: %v", err)
	}

	if !strings.HasPrefix(filename, "Riwayat Laporan Eksekutif Insiden") {
		t.Errorf("Pola penamaan berkas tidak sesuai standar institusional, didapat: %s", filename)
	}

	f, err := excelize.OpenReader(bytes.NewReader(fileBytes))
	if err != nil {
		t.Fatalf("Gagal membaca buffer excel: %v", err)
	}
	defer f.Close()

	sheets := f.GetSheetList()
	hasSheetSummary := false
	hasSheetDetail := false
	hasSheetTelemetry := false

	for _, s := range sheets {
		if s == "Ringkasan Eksekutif" {
			hasSheetSummary = true
		}
		if s == "Rincian Tiket Insiden" {
			hasSheetDetail = true
		}
		if s == "Rincian Telemetri Sensor" {
			hasSheetTelemetry = true
		}
	}

	if !hasSheetSummary {
		t.Errorf("Excel wajib memiliki Sheet 1 'Ringkasan Eksekutif', sheets: %v", sheets)
	}
	if !hasSheetDetail {
		t.Errorf("Excel wajib memiliki Sheet 2 'Rincian Tiket Insiden', sheets: %v", sheets)
	}
	if !hasSheetTelemetry {
		t.Errorf("Excel wajib memiliki Sheet 3 'Rincian Telemetri Sensor', sheets: %v", sheets)
	}

	// Periksa judul dan header tabel di Sheet 1
	valTitle, _ := f.GetCellValue("Ringkasan Eksekutif", "A9")
	if !strings.Contains(valTitle, "LAPORAN EKSEKUTIF PEMANTAUAN RUANG SERVER") {
		t.Errorf("Judul di Sheet 1 salah: %s", valTitle)
	}

	valHeader1, _ := f.GetCellValue("Ringkasan Eksekutif", "B16")
	if valHeader1 != "Kode Sensor" {
		t.Errorf("Header kolom B16 harus 'Kode Sensor', didapat: %s", valHeader1)
	}
}

func TestReportPDFGeneration(t *testing.T) {
	svc := NewReportService(nil, nil)

	fileBytes, filename, err := svc.ExportReport("pdf", "Semua Sensor", "2026-11-01", "2026-11-16")
	if err != nil {
		t.Fatalf("Gagal menghasilkan berkas PDF report: %v", err)
	}

	if !strings.HasSuffix(filename, ".pdf") {
		t.Errorf("Nama file harus berakhiran .pdf, didapat: %s", filename)
	}

	if len(fileBytes) < 500 {
		t.Errorf("Ukuran berkas PDF terlalu kecil (%d bytes)", len(fileBytes))
	}

	// Pastikan header PDF valid (%PDF)
	if !strings.HasPrefix(string(fileBytes[:5]), "%PDF-") {
		t.Errorf("Header berkas bukan PDF valid")
	}
}

func TestReportImportRoundtripAndIdempotency(t *testing.T) {
	// Buat berkas Excel simulasi
	f := excelize.NewFile()
	sheet := "Rincian Tiket Insiden"
	f.SetSheetName("Sheet1", sheet)

	headers := []string{"No", "Nomor Tiket", "Waktu Insiden", "Kode Sensor", "Nama Sensor", "Tingkat Bahaya", "Status", "Keterangan"}
	for i, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 15)
		f.SetCellValue(sheet, cell, h)
	}

	// Baris data 1
	f.SetCellValue(sheet, "A16", 1)
	f.SetCellValue(sheet, "B16", "TKT-IMPORT-01")
	f.SetCellValue(sheet, "C16", "16/11/2026 10:00:00")
	f.SetCellValue(sheet, "D16", "SHU-01")
	f.SetCellValue(sheet, "E16", "Suhu Ruang Server")
	f.SetCellValue(sheet, "F16", "Kritis")
	f.SetCellValue(sheet, "G16", "Selesai")
	f.SetCellValue(sheet, "H16", "Perbaikan AC ruang server")

	// Baris data 2 (duplikat di file yang sama)
	f.SetCellValue(sheet, "A17", 2)
	f.SetCellValue(sheet, "B17", "TKT-IMPORT-01")
	f.SetCellValue(sheet, "C17", "16/11/2026 10:00:00")
	f.SetCellValue(sheet, "D17", "SHU-01")
	f.SetCellValue(sheet, "E17", "Suhu Ruang Server")
	f.SetCellValue(sheet, "F17", "Kritis")
	f.SetCellValue(sheet, "G17", "Selesai")
	f.SetCellValue(sheet, "H17", "Perbaikan AC ruang server duplikat")

	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatalf("Gagal membuat buffer excel: %v", err)
	}

	svc := NewReportService(nil, nil)
	result, err := svc.ImportReport(buf.Bytes(), "laporan_insiden.xlsx")
	if err != nil {
		t.Fatalf("ImportReport gagal: %v", err)
	}

	if result.TotalRecords != 2 {
		t.Errorf("Total records harus 2, didapat: %d", result.TotalRecords)
	}
	if result.SkippedRecords != 1 {
		t.Errorf("Skipped records harus 1 (karena nomor tiket duplikat di batch), didapat: %d", result.SkippedRecords)
	}
}

func TestReportExcelTriSheetImport(t *testing.T) {
	f := excelize.NewFile()
	sheetTickets := "Rincian Tiket Insiden"
	f.SetSheetName("Sheet1", sheetTickets)

	tHeaders := []string{"No", "Nomor Tiket", "Waktu Insiden", "Kode Sensor", "Nama Sensor", "Tingkat Bahaya", "Status", "Keterangan"}
	for i, h := range tHeaders {
		cell, _ := excelize.CoordinatesToCellName(i+1, 15)
		f.SetCellValue(sheetTickets, cell, h)
	}
	f.SetCellValue(sheetTickets, "A16", 1)
	f.SetCellValue(sheetTickets, "B16", "TKT-TRISHEET-01")
	f.SetCellValue(sheetTickets, "C16", "17/11/2026 00:30:00")
	f.SetCellValue(sheetTickets, "D16", "SHU-01")
	f.SetCellValue(sheetTickets, "E16", "Suhu Ruang Server")
	f.SetCellValue(sheetTickets, "F16", "Kritis")
	f.SetCellValue(sheetTickets, "G16", "Selesai")
	f.SetCellValue(sheetTickets, "H16", "Perbaikan AC")

	// Sheet 3: Rincian Telemetri Sensor
	sheetTel := "Rincian Telemetri Sensor"
	f.NewSheet(sheetTel)
	telHeaders := []string{"No", "Waktu", "Kode Sensor", "Nama Sensor", "Nilai", "Status", "Kondisi", "Keterangan"}
	for i, h := range telHeaders {
		cell, _ := excelize.CoordinatesToCellName(i+1, 15)
		f.SetCellValue(sheetTel, cell, h)
	}
	f.SetCellValue(sheetTel, "A16", 1)
	f.SetCellValue(sheetTel, "B16", "17/11/2026 00:01:00")
	f.SetCellValue(sheetTel, "C16", "SHU-01")
	f.SetCellValue(sheetTel, "D16", "Suhu Ruang Server")
	f.SetCellValue(sheetTel, "E16", "23.5 °C")
	f.SetCellValue(sheetTel, "F16", "Online")
	f.SetCellValue(sheetTel, "G16", "Normal")
	f.SetCellValue(sheetTel, "H16", "Suhu pada ruang server online")

	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatalf("Gagal membuat buffer tri-sheet: %v", err)
	}

	svc := NewReportService(nil, nil)
	result, err := svc.ImportReport(buf.Bytes(), "laporan_trisheet.xlsx")
	if err != nil {
		t.Fatalf("ImportReport tri-sheet gagal: %v", err)
	}

	if result.TotalRecords < 1 {
		t.Errorf("Total records harus minimal 1, didapat: %d", result.TotalRecords)
	}
}

func TestReportImportRejectUnsupportedFormat(t *testing.T) {
	svc := NewReportService(nil, nil)
	dummyBytes := []byte("dummy text content")

	_, errCsv := svc.ImportReport(dummyBytes, "laporan.csv")
	if errCsv != ErrUnsupportedImportFormat {
		t.Errorf("Berkas CSV harus ditolak dengan ErrUnsupportedImportFormat, didapat: %v", errCsv)
	}

	_, errTxt := svc.ImportReport(dummyBytes, "laporan.txt")
	if errTxt != ErrUnsupportedImportFormat {
		t.Errorf("Berkas TXT harus ditolak dengan ErrUnsupportedImportFormat, didapat: %v", errTxt)
	}
}
