package service

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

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
	if fnPng != "Laporan SIGMA (01-11-2026 sd 20-11-2026).png" {
		t.Errorf("Nama file tidak sesuai standar, didapat: %s", fnPng)
	}

	_, fnXlsx, errXlsx := svc.ExportReport("xlsx", "Semua Sensor", "2026-11-01", "2026-11-20")
	if errXlsx != nil {
		t.Errorf("Format xlsx harus didukung, error: %v", errXlsx)
	}
	if fnXlsx != "Laporan SIGMA (01-11-2026 sd 20-11-2026).xlsx" {
		t.Errorf("Nama file XLSX tidak sesuai standar, didapat: %s", fnXlsx)
	}

	// 2. Format dilarang: csv, pdf, docx, jpg, excel
	for _, invalidFmt := range []string{"csv", "pdf", "docx", "jpg", "excel"} {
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
}

func TestDrawModernDonutChart_NoSlicePercentageText(t *testing.T) {
	fonts, err := initReportFonts()
	if err != nil {
		t.Fatalf("gagal inisialisasi font laporan: %v", err)
	}
	defer fonts.Close()

	img := image.NewRGBA(image.Rect(0, 0, 400, 400))
	white := color.RGBA{255, 255, 255, 255}
	fillRect(img, 0, 0, 400, 400, white)

	sliceColor := color.RGBA{16, 185, 129, 255}
	slices := []chartSlice{
		{
			Label:      "Normal",
			Count:      100,
			Percentage: 100.0,
			Color:      sliceColor,
		},
	}

	drawModernDonutChart(img, 200, 200, 125, 78, slices, 100, "TOTAL KONDISI", "100", fonts)

	// Titik tengah busur bawah (angle +pi/2 => x=200, y=301) sebelumnya ditimpa teks putih "100%"
	for py := 295; py <= 310; py++ {
		for px := 190; px <= 210; px++ {
			got := img.RGBAAt(px, py)
			if got != sliceColor {
				t.Fatalf("piksel irisan donat pada (%d,%d) seharusnya tetap solid %v tanpa teks persentase, didapat %v", px, py, sliceColor, got)
			}
		}
	}

	// Pastikan teks nilai dan label di tengah donat tetap dirender
	hasCenterTextPixel := false
	for py := 180; py <= 235; py++ {
		for px := 165; px <= 235; px++ {
			if img.RGBAAt(px, py) != white {
				hasCenterTextPixel = true
				break
			}
		}
		if hasCenterTextPixel {
			break
		}
	}
	if !hasCenterTextPixel {
		t.Error("label angka dan teks di tengah donat seharusnya tetap dirender")
	}
}

func TestReportXLSXGeneration(t *testing.T) {
	svc := NewReportService(nil, nil)
	xlsxBytes, fnXlsx, err := svc.ExportReport("xlsx", "Semua Sensor", "2026-11-01", "2026-11-20")
	if err != nil {
		t.Fatalf("Gagal menghasilkan berkas XLSX report: %v", err)
	}

	expectedFn := "Laporan SIGMA (01-11-2026 sd 20-11-2026).xlsx"
	if fnXlsx != expectedFn {
		t.Errorf("Nama berkas XLSX diharapkan '%s', didapat: '%s'", expectedFn, fnXlsx)
	}

	// 1. Buka workbook menggunakan excelize untuk memvalidasi struktur Kop Surat, Tabel, dan Grafik
	f, errOpen := excelize.OpenReader(bytes.NewReader(xlsxBytes))
	if errOpen != nil {
		t.Fatalf("Berkas XLSX gagal dibuka oleh excelize: %v", errOpen)
	}
	defer f.Close()

	sheetName := "Laporan Sensor"
	kopA1, _ := f.GetCellValue(sheetName, "A1")
	if kopA1 != "RUMAH SAKIT CITRA HUSADA JEMBER" {
		t.Errorf("Kop surat A1 diharapkan 'RUMAH SAKIT CITRA HUSADA JEMBER', didapat: '%s'", kopA1)
	}

	titleA7, _ := f.GetCellValue(sheetName, "A7")
	if titleA7 != "LAPORAN TIKET INSIDEN DAN KONDISI SENSOR" {
		t.Errorf("Judul A7 diharapkan 'LAPORAN TIKET INSIDEN DAN KONDISI SENSOR', didapat: '%s'", titleA7)
	}

	sec1, _ := f.GetCellValue(sheetName, "A12")
	if sec1 != "BAGIAN 1: DISTRIBUSI TIKET INSIDEN PER SENSOR" {
		t.Errorf("Judul Bagian 1 tidak sesuai, didapat: '%s'", sec1)
	}

	sec2, _ := f.GetCellValue(sheetName, "A26")
	if sec2 != "BAGIAN 2: DISTRIBUSI KONDISI SENSOR" {
		t.Errorf("Judul Bagian 2 tidak sesuai, didapat: '%s'", sec2)
	}

	// 2. Pastikan rumus native Excel (SUM & IF) untuk 10 sensor dan objek grafik native Excel (chart1.xml & chart2.xml) telah terbentuk
	formulaD24, _ := f.GetCellFormula(sheetName, "D24")
	if formulaD24 != "SUM(D14:D23)" {
		t.Errorf("Rumus D24 diharapkan 'SUM(D14:D23)', didapat: '%s'", formulaD24)
	}
	formulaE14, _ := f.GetCellFormula(sheetName, "E14")
	if formulaE14 != "IF($D$24=0,0,D14/$D$24)" {
		t.Errorf("Rumus E14 diharapkan 'IF($D$24=0,0,D14/$D$24)', didapat: '%s'", formulaE14)
	}
	formulaD32, _ := f.GetCellFormula(sheetName, "D32")
	if formulaD32 != "SUM(D28:D31)" {
		t.Errorf("Rumus D32 diharapkan 'SUM(D28:D31)', didapat: '%s'", formulaD32)
	}
	if !bytes.Contains(xlsxBytes, []byte("xl/charts/chart1.xml")) || !bytes.Contains(xlsxBytes, []byte("xl/charts/chart2.xml")) {
		t.Errorf("Objek grafik bulat native Excel (chart1.xml & chart2.xml) wajib terbentuk di dalam berkas XLSX")
	}
}
