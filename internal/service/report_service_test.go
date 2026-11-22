package service

import (
	"bytes"
	"encoding/csv"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"server-room-auth/internal/repository"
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

	// 1. Format valid: png (atau kosong default png)
	_, fnDefault, errDef := svc.ExportReport("", "Semua Sensor", "", "")
	if errDef != nil {
		t.Errorf("Format default (png) harus didukung, error: %v", errDef)
	}
	if !strings.HasSuffix(fnDefault, ".png") {
		t.Errorf("Nama file default harus berakhiran .png, didapat: %s", fnDefault)
	}

	_, fnPng, errPng := svc.ExportReport("png", "Semua Sensor", "2026-11-01", "2026-11-20")
	if errPng != nil {
		t.Errorf("Format png harus didukung, error: %v", errPng)
	}
	if fnPng != "Riwayat Laporan Tiket Insiden dan Kondisi Sensor (01-11-2026 sd 20-11-2026).png" {
		t.Errorf("Nama file tidak sesuai standar, didapat: %s", fnPng)
	}

	_, fnCsv, errCsv := svc.ExportReport("csv", "Semua Sensor", "2026-11-01", "2026-11-20")
	if errCsv != nil {
		t.Errorf("Format csv harus didukung, error: %v", errCsv)
	}
	if fnCsv != "Riwayat Laporan Tiket Insiden dan Kondisi Sensor (01-11-2026 sd 20-11-2026).csv" {
		t.Errorf("Nama file CSV tidak sesuai standar, didapat: %s", fnCsv)
	}

	// 2. Format dilarang: xlsx, pdf, docx, jpg, excel
	for _, invalidFmt := range []string{"xlsx", "pdf", "docx", "jpg", "excel"} {
		_, _, err := svc.ExportReport(invalidFmt, "Semua Sensor", "", "")
		if err != ErrUnsupportedExportFormat {
			t.Errorf("Format '%s' harus ditolak dengan ErrUnsupportedExportFormat, didapat: %v", invalidFmt, err)
		}
	}
}

func TestReportPNGChartGeneration(t *testing.T) {
	svc := NewReportService(nil, nil)
	loc := time.FixedZone("WIB", 7*3600)
	now := time.Date(2026, 11, 19, 14, 0, 0, 0, loc)

	stats := &ReportStatisticsResponse{}
	stats.TicketDistribution.TotalTickets = 10
	stats.TicketDistribution.Items = []repository.IncidentDistributionItem{
		{SensorCode: "SHU-01", SensorName: "Suhu Ruang Server", Count: 5, Percentage: 50.0},
		{SensorCode: "HUM-01", SensorName: "Kelembapan Ruang Server", Count: 3, Percentage: 30.0},
		{SensorCode: "SMK-01", SensorName: "Deteksi Asap", Count: 2, Percentage: 20.0},
	}
	stats.ConditionDistribution.TotalRecords = 100
	stats.ConditionDistribution.Items = []repository.ConditionDistributionItem{
		{Condition: "Normal", Count: 80, Percentage: 80.0},
		{Condition: "Peringatan", Count: 12, Percentage: 12.0},
		{Condition: "Kritis", Count: 5, Percentage: 5.0},
		{Condition: "Offline", Count: 3, Percentage: 3.0},
	}

	pngBytes, err := svc.generateReportPNG(stats, "Semua Sensor", "01/11/2026 s/d 20/11/2026", now)
	if err != nil {
		t.Fatalf("Gagal menghasilkan berkas PNG grafik report: %v", err)
	}

	// Pastikan magic bytes PNG valid (\x89PNG\r\n\x1a\n)
	pngHeader := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	if len(pngBytes) < 8 || !bytes.Equal(pngBytes[:8], pngHeader) {
		t.Fatalf("Output bukan berkas PNG valid")
	}

	img, errDec := png.Decode(bytes.NewReader(pngBytes))
	if errDec != nil {
		t.Fatalf("Gagal mendekode PNG hasil export report: %v", errDec)
	}

	bounds := img.Bounds()
	if bounds.Dx() != 1240 || bounds.Dy() != 1754 {
		t.Errorf("Dimensi PNG diharapkan 1240x1754 (A4 Portrait), didapat %dx%d", bounds.Dx(), bounds.Dy())
	}

	// Simpan contoh berkas untuk preview visual
	previewPath := "C:/Users/khayr/.gemini/antigravity/brain/b7a4297f-9cd1-4eb8-9efd-6fb8b1d33e35/report_portrait_preview.png"
	_ = os.WriteFile(previewPath, pngBytes, 0644)
}

func TestReportCSVGeneration(t *testing.T) {
	svc := NewReportService(nil, nil)
	csvBytes, fnCsv, err := svc.ExportReport("csv", "Semua Sensor", "2026-11-01", "2026-11-20")
	if err != nil {
		t.Fatalf("Gagal menghasilkan berkas CSV report: %v", err)
	}

	expectedFn := "Riwayat Laporan Tiket Insiden dan Kondisi Sensor (01-11-2026 sd 20-11-2026).csv"
	if fnCsv != expectedFn {
		t.Errorf("Nama berkas CSV diharapkan '%s', didapat: '%s'", expectedFn, fnCsv)
	}

	// 1. Validasi UTF-8 BOM (\xEF\xBB\xBF) dan direktif sep=, di awal byte stream
	if len(csvBytes) < 10 || csvBytes[0] != 0xEF || csvBytes[1] != 0xBB || csvBytes[2] != 0xBF {
		t.Fatalf("Berkas CSV wajib diawali UTF-8 BOM untuk kompatibilitas Microsoft Excel")
	}
	if !strings.HasPrefix(string(csvBytes[3:]), "sep=,\r\n") {
		t.Errorf("Berkas CSV wajib diawali direktif 'sep=,\\r\\n' untuk memecah kolom otomatis di Excel Windows")
	}

	// 2. Validasi pembacaan struktur CSV oleh parser RFC 4180
	r := csv.NewReader(bytes.NewReader(csvBytes[3:])) // Lewati 3 byte BOM
	r.FieldsPerRecord = -1                            // Mengizinkan jumlah kolom berbeda antar-bagian (metadata vs tabel)
	records, errRead := r.ReadAll()
	if errRead != nil {
		t.Fatalf("Berkas CSV gagal dibaca oleh parser CSV Go: %v", errRead)
	}

	if len(records) < 15 {
		t.Errorf("Jumlah baris CSV diharapkan minimal 15 baris, didapat: %d", len(records))
	}

	// 3. Validasi konten kunci pada baris CSV
	csvStr := string(csvBytes)
	requiredPhrases := []string{
		"BAGIAN 1: DISTRIBUSI TIKET INSIDEN PER SENSOR",
		"BAGIAN 2: DISTRIBUSI KONDISI SENSOR",
		"TOTAL TIKET INSIDEN",
		"TOTAL KONDISI SENSOR",
	}

	for _, phrase := range requiredPhrases {
		if !strings.Contains(csvStr, phrase) {
			t.Errorf("Berkas CSV tidak memuat frasa wajib: '%s'", phrase)
		}
	}

	if strings.Contains(csvStr, "RUMAH SAKIT CITRA HUSADA JEMBER") {
		t.Errorf("Kop surat institusi tidak boleh ada di berkas CSV sesuai permintaan pengguna")
	}

	// Simpan contoh berkas CSV untuk inspeksi visual
	previewCSVPath := "C:/Users/khayr/.gemini/antigravity/brain/b7a4297f-9cd1-4eb8-9efd-6fb8b1d33e35/report_preview.csv"
	_ = os.WriteFile(previewCSVPath, csvBytes, 0644)
}
