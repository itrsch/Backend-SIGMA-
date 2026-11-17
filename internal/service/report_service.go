package service

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"

	"github.com/google/uuid"
	"github.com/jung-kurt/gofpdf"
	"github.com/ledongthuc/pdf"
	"github.com/xuri/excelize/v2"
)

var (
	ErrUnsupportedExportFormat = errors.New("format ekspor tidak didukung (hanya xlsx dan pdf)")
	ErrUnsupportedImportFormat = errors.New("format berkas tidak didukung (hanya xlsx dan pdf)")
)

type ReportStatisticsResponse struct {
	TicketDistribution struct {
		TotalTickets int64                                 `json:"total_tickets"`
		Items        []repository.IncidentDistributionItem `json:"items"`
	} `json:"ticket_distribution"`
	ConditionDistribution struct {
		TotalRecords int64                                  `json:"total_records"`
		Items        []repository.ConditionDistributionItem `json:"items"`
	} `json:"condition_distribution"`
}

type ReportImportResult struct {
	TotalRecords    int64 `json:"total_records"`
	ImportedRecords int64 `json:"imported_records"`
	SkippedRecords  int64 `json:"skipped_records"`
	FailedRecords   int64 `json:"failed_records"`
}

type ReportService struct {
	repo          *repository.ReportRepository
	sensorService *SensorService
}

func NewReportService(repo *repository.ReportRepository, sensorService ...*SensorService) *ReportService {
	var ss *SensorService
	if len(sensorService) > 0 && sensorService[0] != nil {
		ss = sensorService[0]
	}
	return &ReportService{
		repo:          repo,
		sensorService: ss,
	}
}

// GetReportStatistics mengambil data statistik lengkap untuk kedua diagram donat
func (s *ReportService) GetReportStatistics(sensorFilter, startDateStr, endDateStr string) (*ReportStatisticsResponse, error) {
	loc := time.FixedZone("WIB", 7*3600)

	var startPtr, endPtr *time.Time
	if strings.TrimSpace(startDateStr) != "" {
		if t, err := parseFlexTime(startDateStr, loc); err == nil {
			start := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
			startPtr = &start
		}
	}
	if strings.TrimSpace(endDateStr) != "" {
		if t, err := parseFlexTime(endDateStr, loc); err == nil {
			end := time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 59, 999999999, loc)
			endPtr = &end
		}
	}

	res := &ReportStatisticsResponse{}

	// 1. Distribusi Tiket Insiden per Sensor dari Database
	if s.repo != nil {
		items, total, err := s.repo.GetIncidentTicketDistribution(sensorFilter, startPtr, endPtr)
		if err != nil {
			return nil, fmt.Errorf("gagal memuat distribusi tiket insiden: %w", err)
		}
		res.TicketDistribution.TotalTickets = total
		res.TicketDistribution.Items = items
	} else {
		res.TicketDistribution.TotalTickets = 0
		res.TicketDistribution.Items = []repository.IncidentDistributionItem{}
	}

	// 2. Distribusi Kondisi Sensor dari Database (Riwayat Telemetri & Alarm)
	if s.repo != nil {
		cItems, totalCond, err := s.repo.GetConditionDistribution(sensorFilter, startPtr, endPtr)
		if err != nil {
			return nil, fmt.Errorf("gagal memuat distribusi kondisi sensor: %w", err)
		}
		res.ConditionDistribution.TotalRecords = totalCond
		res.ConditionDistribution.Items = cItems
	} else {
		conditionsOrder := []string{model.SeverityNormal, model.SeverityPeringatan, model.SeverityKritis, "Offline"}
		cItems := make([]repository.ConditionDistributionItem, 0, len(conditionsOrder))
		for _, cName := range conditionsOrder {
			cItems = append(cItems, repository.ConditionDistributionItem{
				Condition:  cName,
				Count:      0,
				Percentage: 0.0,
			})
		}
		res.ConditionDistribution.TotalRecords = 0
		res.ConditionDistribution.Items = cItems
	}

	return res, nil
}

// ExportReport mengekspor laporan eksekutif ke berkas resmi .xlsx atau .pdf
func (s *ReportService) ExportReport(format, sensorFilter, startDateStr, endDateStr string) ([]byte, string, error) {
	fmtClean := strings.ToLower(strings.TrimSpace(format))
	if fmtClean == "" {
		fmtClean = "xlsx" // Format default resmi
	}
	if fmtClean != "xlsx" && fmtClean != "pdf" {
		return nil, "", ErrUnsupportedExportFormat
	}

	loc := time.FixedZone("WIB", 7*3600)
	now := time.Now().In(loc)

	var startPtr, endPtr *time.Time
	periodeStr := "Semua Periode"
	filenamePeriode := "Semua Periode"

	if strings.TrimSpace(startDateStr) != "" {
		if t, err := parseFlexTime(startDateStr, loc); err == nil {
			start := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
			startPtr = &start
		}
	}
	if strings.TrimSpace(endDateStr) != "" {
		if t, err := parseFlexTime(endDateStr, loc); err == nil {
			end := time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 59, 999999999, loc)
			endPtr = &end
		}
	}

	if startPtr != nil && endPtr != nil {
		periodeStr = fmt.Sprintf("%s sd %s", startPtr.Format("02/01/2006"), endPtr.Format("02/01/2006"))
		filenamePeriode = fmt.Sprintf("%s sd %s", startPtr.Format("02-01-2006"), endPtr.Format("02-01-2006"))
	} else if startPtr != nil {
		periodeStr = fmt.Sprintf("Mulai %s", startPtr.Format("02/01/2006"))
		filenamePeriode = fmt.Sprintf("Mulai %s", startPtr.Format("02-01-2006"))
	}

	stats, err := s.GetReportStatistics(sensorFilter, startDateStr, endDateStr)
	if err != nil {
		return nil, "", err
	}

	var tickets []model.HelpdeskTicket
	if s.repo != nil {
		tickets, _ = s.repo.GetIncidentTicketsForReport(sensorFilter, startPtr, endPtr)
	}

	var telemetries []ExportTelemetryRow
	if s.sensorService != nil {
		telemetries, _ = s.sensorService.GetExportTelemetryRows(sensorFilter, startPtr, endPtr)
	}

	filename := fmt.Sprintf("Riwayat Laporan Eksekutif Insiden (%s).%s", filenamePeriode, fmtClean)

	if fmtClean == "xlsx" {
		bytes, err := s.generateExcelReport(stats, tickets, telemetries, sensorFilter, periodeStr, now)
		return bytes, filename, err
	}

	bytes, err := s.generatePDFReport(stats, tickets, telemetries, sensorFilter, periodeStr, now)
	return bytes, filename, err
}

func (s *ReportService) generateExcelReport(stats *ReportStatisticsResponse, tickets []model.HelpdeskTicket, telemetries []ExportTelemetryRow, sensorFilter, periodeStr string, now time.Time) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()

	kopImgPath := getKopSuratImagePath()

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
		Font:      &excelize.Font{Size: 9.5, Color: "#111827", Family: "Times New Roman"},
		Alignment: &excelize.Alignment{Horizontal: "left", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#000000", Style: 1},
			{Type: "top", Color: "#000000", Style: 1},
			{Type: "bottom", Color: "#000000", Style: 1},
			{Type: "right", Color: "#000000", Style: 1},
		},
	})

	dataCenterStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Size: 9.5, Family: "Times New Roman"},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#000000", Style: 1},
			{Type: "top", Color: "#000000", Style: 1},
			{Type: "bottom", Color: "#000000", Style: 1},
			{Type: "right", Color: "#000000", Style: 1},
		},
	})

	dataLeftStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Size: 9.5, Family: "Times New Roman"},
		Alignment: &excelize.Alignment{Horizontal: "left", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#000000", Style: 1},
			{Type: "top", Color: "#000000", Style: 1},
			{Type: "bottom", Color: "#000000", Style: 1},
			{Type: "right", Color: "#000000", Style: 1},
		},
	})

	filterDisplay := strings.TrimSpace(sensorFilter)
	if filterDisplay == "" {
		filterDisplay = "Semua Sensor"
	}

	// ==========================================
	// SHEET 1: RINGKASAN EKSEKUTIF
	// ==========================================
	sheetSummary := "Ringkasan Eksekutif"
	f.SetSheetName("Sheet1", sheetSummary)

	if kopImgPath != "" {
		_ = f.AddPicture(sheetSummary, "A1", kopImgPath, &excelize.GraphicOptions{
			ScaleX: 0.72,
			ScaleY: 0.72,
		})
	}
	for r := 1; r <= 7; r++ {
		f.SetRowHeight(sheetSummary, r, 20)
	}
	f.SetRowHeight(sheetSummary, 8, 10)

	// Judul Laporan
	f.SetCellValue(sheetSummary, "A9", "LAPORAN EKSEKUTIF PEMANTAUAN RUANG SERVER DAN DISTRIBUSI TIKET INSIDEN")
	f.SetCellStyle(sheetSummary, "A9", "A9", metaTitleStyle)
	f.SetRowHeight(sheetSummary, 9, 24)
	f.SetRowHeight(sheetSummary, 10, 8)

	// Metadata Box (Baris 11-12)
	_ = f.MergeCell(sheetSummary, "A11", "B11")
	f.SetCellValue(sheetSummary, "A11", "Rentang Tanggal")
	f.SetCellValue(sheetSummary, "C11", ": "+periodeStr)

	_ = f.MergeCell(sheetSummary, "D11", "E11")
	f.SetCellValue(sheetSummary, "D11", "Tanggal Cetak")
	f.SetCellValue(sheetSummary, "F11", ": "+now.Format("02/01/2006 15:04:05")+" WIB")

	_ = f.MergeCell(sheetSummary, "A12", "B12")
	f.SetCellValue(sheetSummary, "A12", "Filter Sensor")
	f.SetCellValue(sheetSummary, "C12", ": "+filterDisplay)

	_ = f.MergeCell(sheetSummary, "D12", "E12")
	f.SetCellValue(sheetSummary, "D12", "Total Tiket Insiden")
	f.SetCellValue(sheetSummary, "F12", fmt.Sprintf(": %d Tiket", stats.TicketDistribution.TotalTickets))

	f.SetCellStyle(sheetSummary, "A11", "B12", metaLabelStyle)
	f.SetCellStyle(sheetSummary, "C11", "C12", metaValStyle)
	f.SetCellStyle(sheetSummary, "D11", "E12", metaLabelStyle)
	f.SetCellStyle(sheetSummary, "F11", "F12", metaValStyle)

	f.SetRowHeight(sheetSummary, 11, 20)
	f.SetRowHeight(sheetSummary, 12, 20)
	f.SetRowHeight(sheetSummary, 13, 6)
	f.SetRowHeight(sheetSummary, 14, 8)

	// Sub-judul 1: Tabel Distribusi Tiket
	f.SetCellValue(sheetSummary, "A15", "I. DISTRIBUSI TIKET INSIDEN PER SENSOR")
	f.SetCellStyle(sheetSummary, "A15", "A15", metaTitleStyle)
	f.SetRowHeight(sheetSummary, 15, 20)

	headersTkt := []string{"No", "Kode Sensor", "Nama Sensor", "Jumlah Tiket", "Persentase"}
	for i, h := range headersTkt {
		cell, _ := excelize.CoordinatesToCellName(i+1, 16)
		f.SetCellValue(sheetSummary, cell, h)
	}
	f.SetCellStyle(sheetSummary, "A16", "E16", headerStyle)
	f.SetRowHeight(sheetSummary, 16, 26)

	rowIdx := 17
	for i, it := range stats.TicketDistribution.Items {
		f.SetCellValue(sheetSummary, fmt.Sprintf("A%d", rowIdx), i+1)
		f.SetCellValue(sheetSummary, fmt.Sprintf("B%d", rowIdx), it.SensorCode)
		f.SetCellValue(sheetSummary, fmt.Sprintf("C%d", rowIdx), it.SensorName)
		f.SetCellValue(sheetSummary, fmt.Sprintf("D%d", rowIdx), it.Count)
		f.SetCellValue(sheetSummary, fmt.Sprintf("E%d", rowIdx), fmt.Sprintf("%.2f %%", it.Percentage))

		f.SetCellStyle(sheetSummary, fmt.Sprintf("A%d", rowIdx), fmt.Sprintf("B%d", rowIdx), dataCenterStyle)
		f.SetCellStyle(sheetSummary, fmt.Sprintf("C%d", rowIdx), fmt.Sprintf("C%d", rowIdx), dataLeftStyle)
		f.SetCellStyle(sheetSummary, fmt.Sprintf("D%d", rowIdx), fmt.Sprintf("E%d", rowIdx), dataCenterStyle)
		f.SetRowHeight(sheetSummary, rowIdx, 20)
		rowIdx++
	}

	// Baris Total Tiket
	f.SetCellValue(sheetSummary, fmt.Sprintf("A%d", rowIdx), "")
	_ = f.MergeCell(sheetSummary, fmt.Sprintf("B%d", rowIdx), fmt.Sprintf("C%d", rowIdx))
	f.SetCellValue(sheetSummary, fmt.Sprintf("B%d", rowIdx), "Total Keseluruhan")
	f.SetCellValue(sheetSummary, fmt.Sprintf("D%d", rowIdx), stats.TicketDistribution.TotalTickets)
	f.SetCellValue(sheetSummary, fmt.Sprintf("E%d", rowIdx), "100.00 %")
	f.SetCellStyle(sheetSummary, fmt.Sprintf("A%d", rowIdx), fmt.Sprintf("E%d", rowIdx), headerStyle)
	f.SetRowHeight(sheetSummary, rowIdx, 22)
	rowIdx += 2

	// Sub-judul 2: Tabel Distribusi Kondisi Sensor
	f.SetCellValue(sheetSummary, fmt.Sprintf("A%d", rowIdx), "II. DISTRIBUSI KONDISI SENSOR SAAT INI")
	f.SetCellStyle(sheetSummary, fmt.Sprintf("A%d", rowIdx), fmt.Sprintf("A%d", rowIdx), metaTitleStyle)
	f.SetRowHeight(sheetSummary, rowIdx, 20)
	rowIdx++

	headersCond := []string{"No", "Kondisi Sensor", "Jumlah Sensor", "Persentase"}
	for i, h := range headersCond {
		cell, _ := excelize.CoordinatesToCellName(i+1, rowIdx)
		f.SetCellValue(sheetSummary, cell, h)
	}
	f.SetCellStyle(sheetSummary, fmt.Sprintf("A%d", rowIdx), fmt.Sprintf("D%d", rowIdx), headerStyle)
	f.SetRowHeight(sheetSummary, rowIdx, 26)
	rowIdx++

	for i, cd := range stats.ConditionDistribution.Items {
		f.SetCellValue(sheetSummary, fmt.Sprintf("A%d", rowIdx), i+1)
		f.SetCellValue(sheetSummary, fmt.Sprintf("B%d", rowIdx), cd.Condition)
		f.SetCellValue(sheetSummary, fmt.Sprintf("C%d", rowIdx), cd.Count)
		f.SetCellValue(sheetSummary, fmt.Sprintf("D%d", rowIdx), fmt.Sprintf("%.2f %%", cd.Percentage))

		f.SetCellStyle(sheetSummary, fmt.Sprintf("A%d", rowIdx), fmt.Sprintf("A%d", rowIdx), dataCenterStyle)
		f.SetCellStyle(sheetSummary, fmt.Sprintf("B%d", rowIdx), fmt.Sprintf("B%d", rowIdx), dataLeftStyle)
		f.SetCellStyle(sheetSummary, fmt.Sprintf("C%d", rowIdx), fmt.Sprintf("D%d", rowIdx), dataCenterStyle)
		f.SetRowHeight(sheetSummary, rowIdx, 20)
		rowIdx++
	}

	// Baris Total Kondisi Sensor
	f.SetCellValue(sheetSummary, fmt.Sprintf("A%d", rowIdx), "")
	f.SetCellValue(sheetSummary, fmt.Sprintf("B%d", rowIdx), "Total Rekaman")
	f.SetCellValue(sheetSummary, fmt.Sprintf("C%d", rowIdx), stats.ConditionDistribution.TotalRecords)
	f.SetCellValue(sheetSummary, fmt.Sprintf("D%d", rowIdx), "100.00 %")
	f.SetCellStyle(sheetSummary, fmt.Sprintf("A%d", rowIdx), fmt.Sprintf("D%d", rowIdx), headerStyle)
	f.SetRowHeight(sheetSummary, rowIdx, 22)

	// Lebar kolom Sheet 1
	_ = f.SetColWidth(sheetSummary, "A", "A", 8)
	_ = f.SetColWidth(sheetSummary, "B", "B", 18)
	_ = f.SetColWidth(sheetSummary, "C", "C", 32)
	_ = f.SetColWidth(sheetSummary, "D", "D", 18)
	_ = f.SetColWidth(sheetSummary, "E", "E", 18)
	_ = f.SetColWidth(sheetSummary, "F", "F", 25)

	// ==========================================
	// SHEET 2: RINCIAN TIKET INSIDEN
	// ==========================================
	sheetDetail := "Rincian Tiket Insiden"
	f.NewSheet(sheetDetail)

	if kopImgPath != "" {
		_ = f.AddPicture(sheetDetail, "A1", kopImgPath, &excelize.GraphicOptions{
			ScaleX: 0.72,
			ScaleY: 0.72,
		})
	}
	for r := 1; r <= 7; r++ {
		f.SetRowHeight(sheetDetail, r, 20)
	}
	f.SetRowHeight(sheetDetail, 8, 10)

	f.SetCellValue(sheetDetail, "A9", "RINCIAN TIKET INSIDEN PEMANTAUAN RUANG SERVER")
	f.SetCellStyle(sheetDetail, "A9", "A9", metaTitleStyle)
	f.SetRowHeight(sheetDetail, 9, 24)
	f.SetRowHeight(sheetDetail, 10, 8)

	// Metadata Sheet 2
	_ = f.MergeCell(sheetDetail, "A11", "B11")
	f.SetCellValue(sheetDetail, "A11", "Rentang Tanggal")
	f.SetCellValue(sheetDetail, "C11", ": "+periodeStr)

	_ = f.MergeCell(sheetDetail, "E11", "F11")
	f.SetCellValue(sheetDetail, "E11", "Tanggal Cetak")
	f.SetCellValue(sheetDetail, "G11", ": "+now.Format("02/01/2006 15:04:05")+" WIB")

	_ = f.MergeCell(sheetDetail, "A12", "B12")
	f.SetCellValue(sheetDetail, "A12", "Filter Sensor")
	f.SetCellValue(sheetDetail, "C12", ": "+filterDisplay)

	_ = f.MergeCell(sheetDetail, "E12", "F12")
	f.SetCellValue(sheetDetail, "E12", "Total Rekaman")
	f.SetCellValue(sheetDetail, "G12", fmt.Sprintf(": %d Tiket", len(tickets)))

	f.SetCellStyle(sheetDetail, "A11", "B12", metaLabelStyle)
	f.SetCellStyle(sheetDetail, "C11", "D12", metaValStyle)
	f.SetCellStyle(sheetDetail, "E11", "F12", metaLabelStyle)
	f.SetCellStyle(sheetDetail, "G11", "H12", metaValStyle)

	f.SetRowHeight(sheetDetail, 11, 20)
	f.SetRowHeight(sheetDetail, 12, 20)
	f.SetRowHeight(sheetDetail, 13, 6)
	f.SetRowHeight(sheetDetail, 14, 8)

	detailHeaders := []string{"No", "Nomor Tiket", "Waktu Insiden", "Kode Sensor", "Nama Sensor", "Tingkat Bahaya", "Status", "Keterangan"}
	for i, h := range detailHeaders {
		cell, _ := excelize.CoordinatesToCellName(i+1, 15)
		f.SetCellValue(sheetDetail, cell, h)
	}
	f.SetCellStyle(sheetDetail, "A15", "H15", headerStyle)
	f.SetRowHeight(sheetDetail, 15, 26)

	rIdx := 16
	for i, t := range tickets {
		sName := ""
		sCode := ""
		if t.Alarm != nil && t.Alarm.Sensor != nil {
			sName = t.Alarm.Sensor.SensorName
			sCode = ResolveSensorCode(sName)
		} else {
			sCode = ResolveSensorCode(t.Title)
			sName = ResolveSensorNameFromFilter(sCode)
		}

		desc := t.Description
		if desc == "" {
			desc = t.Title
		}

		f.SetCellValue(sheetDetail, fmt.Sprintf("A%d", rIdx), i+1)
		f.SetCellValue(sheetDetail, fmt.Sprintf("B%d", rIdx), t.TicketNumber)
		f.SetCellValue(sheetDetail, fmt.Sprintf("C%d", rIdx), t.CreatedAt.Format("02/01/2006 15:04:05"))
		f.SetCellValue(sheetDetail, fmt.Sprintf("D%d", rIdx), sCode)
		f.SetCellValue(sheetDetail, fmt.Sprintf("E%d", rIdx), sName)
		f.SetCellValue(sheetDetail, fmt.Sprintf("F%d", rIdx), t.Severity)
		f.SetCellValue(sheetDetail, fmt.Sprintf("G%d", rIdx), t.Status)
		f.SetCellValue(sheetDetail, fmt.Sprintf("H%d", rIdx), desc)

		f.SetCellStyle(sheetDetail, fmt.Sprintf("A%d", rIdx), fmt.Sprintf("D%d", rIdx), dataCenterStyle)
		f.SetCellStyle(sheetDetail, fmt.Sprintf("E%d", rIdx), fmt.Sprintf("E%d", rIdx), dataLeftStyle)
		f.SetCellStyle(sheetDetail, fmt.Sprintf("F%d", rIdx), fmt.Sprintf("G%d", rIdx), dataCenterStyle)
		f.SetCellStyle(sheetDetail, fmt.Sprintf("H%d", rIdx), fmt.Sprintf("H%d", rIdx), dataLeftStyle)

		f.SetRowHeight(sheetDetail, rIdx, 20)
		rIdx++
	}

	_ = f.SetColWidth(sheetDetail, "A", "A", 6)
	_ = f.SetColWidth(sheetDetail, "B", "B", 16)
	_ = f.SetColWidth(sheetDetail, "C", "C", 22)
	_ = f.SetColWidth(sheetDetail, "D", "D", 14)
	_ = f.SetColWidth(sheetDetail, "E", "E", 28)
	_ = f.SetColWidth(sheetDetail, "F", "F", 16)
	_ = f.SetColWidth(sheetDetail, "G", "G", 14)
	_ = f.SetColWidth(sheetDetail, "H", "H", 40)

	// ==========================================
	// SHEET 3: RINCIAN TELEMETRI SENSOR
	// ==========================================
	sheetTelemetry := "Rincian Telemetri Sensor"
	f.NewSheet(sheetTelemetry)

	if kopImgPath != "" {
		_ = f.AddPicture(sheetTelemetry, "A1", kopImgPath, &excelize.GraphicOptions{
			ScaleX: 0.72,
			ScaleY: 0.72,
		})
	}
	for r := 1; r <= 7; r++ {
		f.SetRowHeight(sheetTelemetry, r, 20)
	}
	f.SetRowHeight(sheetTelemetry, 8, 10)

	// Judul Laporan Sheet 3
	f.SetCellValue(sheetTelemetry, "A9", "LAPORAN RINCIAN DATA TELEMETRI PEMANTAUAN RUANG SERVER")
	f.SetCellStyle(sheetTelemetry, "A9", "A9", metaTitleStyle)
	f.SetRowHeight(sheetTelemetry, 9, 24)
	f.SetRowHeight(sheetTelemetry, 10, 8)

	// Metadata Sheet 3
	_ = f.MergeCell(sheetTelemetry, "A11", "B11")
	f.SetCellValue(sheetTelemetry, "A11", "Rentang Tanggal")
	f.SetCellValue(sheetTelemetry, "C11", ": "+periodeStr)

	_ = f.MergeCell(sheetTelemetry, "E11", "F11")
	f.SetCellValue(sheetTelemetry, "E11", "Tanggal Cetak")
	f.SetCellValue(sheetTelemetry, "G11", ": "+now.Format("02/01/2006 15:04:05")+" WIB")

	_ = f.MergeCell(sheetTelemetry, "A12", "B12")
	f.SetCellValue(sheetTelemetry, "A12", "Filter Sensor")
	f.SetCellValue(sheetTelemetry, "C12", ": "+filterDisplay)

	_ = f.MergeCell(sheetTelemetry, "E12", "F12")
	f.SetCellValue(sheetTelemetry, "E12", "Total Rekaman")
	f.SetCellValue(sheetTelemetry, "G12", fmt.Sprintf(": %d Data", len(telemetries)))

	f.SetCellStyle(sheetTelemetry, "A11", "B12", metaLabelStyle)
	f.SetCellStyle(sheetTelemetry, "C11", "D12", metaValStyle)
	f.SetCellStyle(sheetTelemetry, "E11", "F12", metaLabelStyle)
	f.SetCellStyle(sheetTelemetry, "G11", "H12", metaValStyle)

	f.SetRowHeight(sheetTelemetry, 11, 20)
	f.SetRowHeight(sheetTelemetry, 12, 20)
	f.SetRowHeight(sheetTelemetry, 13, 6)
	f.SetRowHeight(sheetTelemetry, 14, 8)

	telemetryHeaders := []string{"No", "Waktu", "Kode Sensor", "Nama Sensor", "Nilai", "Status", "Kondisi", "Keterangan"}
	for i, h := range telemetryHeaders {
		cell, _ := excelize.CoordinatesToCellName(i+1, 15)
		f.SetCellValue(sheetTelemetry, cell, h)
	}
	f.SetCellStyle(sheetTelemetry, "A15", "H15", headerStyle)
	f.SetRowHeight(sheetTelemetry, 15, 26)

	rTelIdx := 16
	for i, tel := range telemetries {
		valStr := formatDisplaySensorValue(tel.SensorName, tel.SensorType, tel.Unit, tel.SensorValue, tel.Status, tel.Kondisi)

		f.SetCellValue(sheetTelemetry, fmt.Sprintf("A%d", rTelIdx), i+1)
		f.SetCellValue(sheetTelemetry, fmt.Sprintf("B%d", rTelIdx), tel.RecordedAt.Format("02/01/2006 15:04:05"))
		f.SetCellValue(sheetTelemetry, fmt.Sprintf("C%d", rTelIdx), tel.SensorCode)
		f.SetCellValue(sheetTelemetry, fmt.Sprintf("D%d", rTelIdx), tel.SensorName)
		f.SetCellValue(sheetTelemetry, fmt.Sprintf("E%d", rTelIdx), valStr)
		f.SetCellValue(sheetTelemetry, fmt.Sprintf("F%d", rTelIdx), tel.Status)
		f.SetCellValue(sheetTelemetry, fmt.Sprintf("G%d", rTelIdx), tel.Kondisi)
		f.SetCellValue(sheetTelemetry, fmt.Sprintf("H%d", rTelIdx), tel.Keterangan)

		f.SetCellStyle(sheetTelemetry, fmt.Sprintf("A%d", rTelIdx), fmt.Sprintf("C%d", rTelIdx), dataCenterStyle)
		f.SetCellStyle(sheetTelemetry, fmt.Sprintf("D%d", rTelIdx), fmt.Sprintf("D%d", rTelIdx), dataLeftStyle)
		f.SetCellStyle(sheetTelemetry, fmt.Sprintf("E%d", rTelIdx), fmt.Sprintf("G%d", rTelIdx), dataCenterStyle)
		f.SetCellStyle(sheetTelemetry, fmt.Sprintf("H%d", rTelIdx), fmt.Sprintf("H%d", rTelIdx), dataLeftStyle)

		f.SetRowHeight(sheetTelemetry, rTelIdx, 20)
		rTelIdx++
	}

	_ = f.SetColWidth(sheetTelemetry, "A", "A", 6)
	_ = f.SetColWidth(sheetTelemetry, "B", "B", 22)
	_ = f.SetColWidth(sheetTelemetry, "C", "C", 14)
	_ = f.SetColWidth(sheetTelemetry, "D", "D", 28)
	_ = f.SetColWidth(sheetTelemetry, "E", "E", 16)
	_ = f.SetColWidth(sheetTelemetry, "F", "F", 14)
	_ = f.SetColWidth(sheetTelemetry, "G", "G", 16)
	_ = f.SetColWidth(sheetTelemetry, "H", "H", 42)

	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, fmt.Errorf("gagal merender berkas excel: %w", err)
	}

	return buf.Bytes(), nil
}

func (s *ReportService) generatePDFReport(stats *ReportStatisticsResponse, tickets []model.HelpdeskTicket, telemetries []ExportTelemetryRow, sensorFilter, periodeStr string, now time.Time) ([]byte, error) {
	pdfDoc := gofpdf.New("P", "mm", "A4", "")
	pdfDoc.SetMargins(12, 10, 12)
	pdfDoc.SetAutoPageBreak(false, 15)

	kopImgPath := getKopSuratImagePath()

	filterDisplay := strings.TrimSpace(sensorFilter)
	if filterDisplay == "" {
		filterDisplay = "Semua Sensor"
	}

	printHeader := func() {
		pdfDoc.AddPage()
		if kopImgPath != "" {
			pdfDoc.ImageOptions(kopImgPath, 12, 10, 186, 0, false, gofpdf.ImageOptions{ImageType: "PNG"}, 0, "")
		}
		pdfDoc.SetY(48)
	}

	printHeader()

	// Judul Laporan
	pdfDoc.SetFont("Times", "B", 12)
	pdfDoc.SetTextColor(17, 24, 39)
	pdfDoc.CellFormat(186, 7, "LAPORAN EKSEKUTIF PEMANTAUAN RUANG SERVER DAN TIKET INSIDEN", "", 1, "C", false, 0, "")
	pdfDoc.Ln(2)

	// Kotak Metadata
	pdfDoc.SetFont("Times", "B", 8)
	pdfDoc.SetTextColor(55, 65, 81)
	pdfDoc.SetDrawColor(209, 213, 219)
	pdfDoc.SetFillColor(249, 250, 251)

	pdfDoc.CellFormat(35, 6, "  Rentang Tanggal", "1", 0, "L", true, 0, "")
	pdfDoc.SetFont("Times", "", 8)
	pdfDoc.CellFormat(58, 6, "  : "+periodeStr, "1", 0, "L", false, 0, "")

	pdfDoc.SetFont("Times", "B", 8)
	pdfDoc.CellFormat(35, 6, "  Tanggal Cetak", "1", 0, "L", true, 0, "")
	pdfDoc.SetFont("Times", "", 8)
	pdfDoc.CellFormat(58, 6, "  : "+now.Format("02/01/2006 15:04:05")+" WIB", "1", 1, "L", false, 0, "")

	pdfDoc.SetFont("Times", "B", 8)
	pdfDoc.CellFormat(35, 6, "  Filter Sensor", "1", 0, "L", true, 0, "")
	pdfDoc.SetFont("Times", "", 8)
	pdfDoc.CellFormat(58, 6, "  : "+filterDisplay, "1", 0, "L", false, 0, "")

	pdfDoc.SetFont("Times", "B", 8)
	pdfDoc.CellFormat(35, 6, "  Total Tiket Insiden", "1", 0, "L", true, 0, "")
	pdfDoc.SetFont("Times", "", 8)
	pdfDoc.CellFormat(58, 6, fmt.Sprintf("  : %d Tiket", stats.TicketDistribution.TotalTickets), "1", 1, "L", false, 0, "")

	pdfDoc.Ln(4)

	// Tabel 1: Distribusi Tiket Insiden per Sensor
	pdfDoc.SetFont("Times", "B", 9.5)
	pdfDoc.SetTextColor(17, 24, 39)
	pdfDoc.CellFormat(186, 6, "I. DISTRIBUSI TIKET INSIDEN PER SENSOR", "", 1, "L", false, 0, "")
	pdfDoc.Ln(1)

	// Header Tabel 1
	pdfDoc.SetFont("Times", "B", 8)
	pdfDoc.SetTextColor(255, 255, 255)
	pdfDoc.SetFillColor(55, 65, 81) // Dark Slate
	pdfDoc.SetDrawColor(156, 163, 175)

	cols1 := []struct {
		title string
		w     float64
		align string
	}{
		{"No", 12, "C"},
		{"Kode Sensor", 30, "C"},
		{"Nama Sensor", 74, "L"},
		{"Jumlah Tiket", 35, "C"},
		{"Persentase", 35, "C"},
	}

	for _, c := range cols1 {
		pdfDoc.CellFormat(c.w, 6.5, c.title, "1", 0, "C", true, 0, "")
	}
	pdfDoc.Ln(-1)

	pdfDoc.SetFont("Times", "", 8)
	pdfDoc.SetTextColor(55, 65, 81)

	for i, it := range stats.TicketDistribution.Items {
		fill := (i % 2 == 1)
		if fill {
			pdfDoc.SetFillColor(249, 250, 251)
		} else {
			pdfDoc.SetFillColor(255, 255, 255)
		}

		pdfDoc.CellFormat(cols1[0].w, 5.5, fmt.Sprintf("%d", i+1), "1", 0, "C", true, 0, "")
		pdfDoc.CellFormat(cols1[1].w, 5.5, it.SensorCode, "1", 0, "C", true, 0, "")
		pdfDoc.CellFormat(cols1[2].w, 5.5, " "+it.SensorName, "1", 0, "L", true, 0, "")
		pdfDoc.CellFormat(cols1[3].w, 5.5, fmt.Sprintf("%d", it.Count), "1", 0, "C", true, 0, "")
		pdfDoc.CellFormat(cols1[4].w, 5.5, fmt.Sprintf("%.2f %%", it.Percentage), "1", 1, "C", true, 0, "")
	}

	pdfDoc.Ln(4)

	// Tabel 2: Distribusi Kondisi Sensor Saat Ini
	if pdfDoc.GetY() > 220 {
		printHeader()
	}

	pdfDoc.SetFont("Times", "B", 9.5)
	pdfDoc.SetTextColor(17, 24, 39)
	pdfDoc.CellFormat(186, 6, "II. DISTRIBUSI KONDISI SENSOR SAAT INI", "", 1, "L", false, 0, "")
	pdfDoc.Ln(1)

	cols2 := []struct {
		title string
		w     float64
	}{
		{"No", 12},
		{"Kondisi Sensor", 64},
		{"Jumlah Sensor", 55},
		{"Persentase", 55},
	}

	pdfDoc.SetFont("Times", "B", 8)
	pdfDoc.SetTextColor(255, 255, 255)
	pdfDoc.SetFillColor(55, 65, 81)
	for _, c := range cols2 {
		pdfDoc.CellFormat(c.w, 6.5, c.title, "1", 0, "C", true, 0, "")
	}
	pdfDoc.Ln(-1)

	pdfDoc.SetFont("Times", "", 8)
	pdfDoc.SetTextColor(55, 65, 81)

	for i, cd := range stats.ConditionDistribution.Items {
		fill := (i % 2 == 1)
		if fill {
			pdfDoc.SetFillColor(249, 250, 251)
		} else {
			pdfDoc.SetFillColor(255, 255, 255)
		}

		pdfDoc.CellFormat(cols2[0].w, 5.5, fmt.Sprintf("%d", i+1), "1", 0, "C", true, 0, "")
		pdfDoc.CellFormat(cols2[1].w, 5.5, " "+cd.Condition, "1", 0, "L", true, 0, "")
		pdfDoc.CellFormat(cols2[2].w, 5.5, fmt.Sprintf("%d", cd.Count), "1", 0, "C", true, 0, "")
		pdfDoc.CellFormat(cols2[3].w, 5.5, fmt.Sprintf("%.2f %%", cd.Percentage), "1", 1, "C", true, 0, "")
	}

	// Tabel 3: Rincian Tiket Insiden
	if len(tickets) > 0 {
		printHeader()

		pdfDoc.SetFont("Times", "B", 9.5)
		pdfDoc.SetTextColor(17, 24, 39)
		pdfDoc.CellFormat(186, 6, "III. RINCIAN TIKET INSIDEN PEMANTAUAN RUANG SERVER", "", 1, "L", false, 0, "")
		pdfDoc.Ln(1)

		cols3 := []struct {
			title string
			w     float64
		}{
			{"No", 10},
			{"Nomor Tiket", 24},
			{"Waktu Insiden", 34},
			{"Kode", 18},
			{"Nama Sensor", 40},
			{"Tingkat", 20},
			{"Status", 18},
			{"Keterangan", 22},
		}

		pdfDoc.SetFont("Times", "B", 7.5)
		pdfDoc.SetTextColor(255, 255, 255)
		pdfDoc.SetFillColor(55, 65, 81)
		for _, c := range cols3 {
			pdfDoc.CellFormat(c.w, 6, c.title, "1", 0, "C", true, 0, "")
		}
		pdfDoc.Ln(-1)

		pdfDoc.SetFont("Times", "", 7)
		pdfDoc.SetTextColor(55, 65, 81)

		for i, t := range tickets {
			if pdfDoc.GetY() > 270 {
				printHeader()
				pdfDoc.SetFont("Times", "B", 7.5)
				pdfDoc.SetTextColor(255, 255, 255)
				pdfDoc.SetFillColor(55, 65, 81)
				for _, c := range cols3 {
					pdfDoc.CellFormat(c.w, 6, c.title, "1", 0, "C", true, 0, "")
				}
				pdfDoc.Ln(-1)
				pdfDoc.SetFont("Times", "", 7)
				pdfDoc.SetTextColor(55, 65, 81)
			}

			fill := (i % 2 == 1)
			if fill {
				pdfDoc.SetFillColor(249, 250, 251)
			} else {
				pdfDoc.SetFillColor(255, 255, 255)
			}

			sName := ""
			sCode := ""
			if t.Alarm != nil && t.Alarm.Sensor != nil {
				sName = t.Alarm.Sensor.SensorName
				sCode = ResolveSensorCode(sName)
			} else {
				sCode = ResolveSensorCode(t.Title)
				sName = ResolveSensorNameFromFilter(sCode)
			}

			desc := t.Description
			if desc == "" {
				desc = t.Title
			}
			if len(desc) > 20 {
				desc = desc[:17] + "..."
			}

			pdfDoc.CellFormat(cols3[0].w, 5, fmt.Sprintf("%d", i+1), "1", 0, "C", true, 0, "")
			pdfDoc.CellFormat(cols3[1].w, 5, t.TicketNumber, "1", 0, "C", true, 0, "")
			pdfDoc.CellFormat(cols3[2].w, 5, t.CreatedAt.Format("02/01/2006 15:04:05"), "1", 0, "C", true, 0, "")
			pdfDoc.CellFormat(cols3[3].w, 5, sCode, "1", 0, "C", true, 0, "")
			pdfDoc.CellFormat(cols3[4].w, 5, " "+sName, "1", 0, "L", true, 0, "")
			pdfDoc.CellFormat(cols3[5].w, 5, t.Severity, "1", 0, "C", true, 0, "")
			pdfDoc.CellFormat(cols3[6].w, 5, t.Status, "1", 0, "C", true, 0, "")
			pdfDoc.CellFormat(cols3[7].w, 5, " "+desc, "1", 1, "L", true, 0, "")
		}
	}

	// Tabel 4: Rincian Data Telemetri Sensor
	if len(telemetries) > 0 {
		printHeader()

		pdfDoc.SetFont("Times", "B", 9.5)
		pdfDoc.SetTextColor(17, 24, 39)
		pdfDoc.CellFormat(186, 6, "IV. RINCIAN DATA TELEMETRI SENSOR", "", 1, "L", false, 0, "")
		pdfDoc.Ln(1)

		cols4 := []struct {
			title string
			w     float64
		}{
			{"No", 8},
			{"Waktu", 32},
			{"Kode", 16},
			{"Nama Sensor", 38},
			{"Nilai", 16},
			{"Status", 16},
			{"Kondisi", 18},
			{"Keterangan", 42},
		}

		printTableHeader4 := func() {
			pdfDoc.SetFont("Times", "B", 7.5)
			pdfDoc.SetTextColor(255, 255, 255)
			pdfDoc.SetFillColor(55, 65, 81)
			for _, c := range cols4 {
				pdfDoc.CellFormat(c.w, 6, c.title, "1", 0, "C", true, 0, "")
			}
			pdfDoc.Ln(-1)
			pdfDoc.SetFont("Times", "", 7)
			pdfDoc.SetTextColor(55, 65, 81)
		}

		printTableHeader4()

		for i, tel := range telemetries {
			if pdfDoc.GetY() > 270 {
				printHeader()
				pdfDoc.SetFont("Times", "B", 9.5)
				pdfDoc.SetTextColor(17, 24, 39)
				pdfDoc.CellFormat(186, 6, "IV. RINCIAN DATA TELEMETRI SENSOR (Lanjutan)", "", 1, "L", false, 0, "")
				pdfDoc.Ln(1)
				printTableHeader4()
			}

			fill := (i%2 == 1)
			if fill {
				pdfDoc.SetFillColor(249, 250, 251)
			} else {
				pdfDoc.SetFillColor(255, 255, 255)
			}

			valStr := formatDisplaySensorValue(tel.SensorName, tel.SensorType, tel.Unit, tel.SensorValue, tel.Status, tel.Kondisi)
			desc := tel.Keterangan
			if len(desc) > 36 {
				desc = desc[:33] + "..."
			}

			pdfDoc.CellFormat(cols4[0].w, 5, fmt.Sprintf("%d", i+1), "1", 0, "C", true, 0, "")
			pdfDoc.CellFormat(cols4[1].w, 5, tel.RecordedAt.Format("02/01/2006 15:04:05"), "1", 0, "C", true, 0, "")
			pdfDoc.CellFormat(cols4[2].w, 5, tel.SensorCode, "1", 0, "C", true, 0, "")
			pdfDoc.CellFormat(cols4[3].w, 5, " "+tel.SensorName, "1", 0, "L", true, 0, "")
			pdfDoc.CellFormat(cols4[4].w, 5, valStr, "1", 0, "C", true, 0, "")
			pdfDoc.CellFormat(cols4[5].w, 5, tel.Status, "1", 0, "C", true, 0, "")
			pdfDoc.CellFormat(cols4[6].w, 5, tel.Kondisi, "1", 0, "C", true, 0, "")
			pdfDoc.CellFormat(cols4[7].w, 5, " "+desc, "1", 1, "L", true, 0, "")
		}
	}

	var buf bytes.Buffer
	if err := pdfDoc.Output(&buf); err != nil {
		return nil, fmt.Errorf("gagal menghasilkan berkas pdf: %w", err)
	}

	return buf.Bytes(), nil
}

// ImportReport menguraikan berkas laporan (.xlsx atau .pdf) dan memasukkan tiket insiden baru secara idempoten
func (s *ReportService) ImportReport(fileBytes []byte, filename string) (*ReportImportResult, error) {
	if len(fileBytes) == 0 {
		return nil, errors.New("isi berkas tidak boleh kosong")
	}

	ext := strings.ToLower(filepath.Ext(filename))
	if ext != ".xlsx" && ext != ".pdf" {
		return nil, ErrUnsupportedImportFormat
	}

	if ext == ".xlsx" {
		return s.importFromExcel(fileBytes)
	}
	return s.importFromPDF(fileBytes)
}

func (s *ReportService) importFromExcel(fileBytes []byte) (*ReportImportResult, error) {
	f, err := excelize.OpenReader(bytes.NewReader(fileBytes))
	if err != nil {
		return nil, fmt.Errorf("gagal membaca berkas excel: %w", err)
	}
	defer f.Close()

	// Prioritaskan sheet "Rincian Tiket Insiden", fallback ke sheet pertama
	sheetName := "Rincian Tiket Insiden"
	sheetList := f.GetSheetList()
	hasSheet := false
	for _, name := range sheetList {
		if strings.EqualFold(name, sheetName) {
			sheetName = name
			hasSheet = true
			break
		}
	}
	if !hasSheet && len(sheetList) > 0 {
		sheetName = sheetList[0]
	}

	rows, err := f.GetRows(sheetName)
	if err != nil {
		return nil, fmt.Errorf("gagal mengambil baris dari sheet %s: %w", sheetName, err)
	}

	loc := time.FixedZone("WIB", 7*3600)
	var total, imported, skipped, failed int64

	// Cari baris header
	headerRowIdx := -1
	colTicketNo := -1
	colWaktu := -1
	colKode := -1
	colNama := -1
	colSeverity := -1
	colStatus := -1
	colDesc := -1

	for rIdx, r := range rows {
		for cIdx, cell := range r {
			val := strings.ToLower(strings.TrimSpace(cell))
			if strings.Contains(val, "nomor tiket") || strings.Contains(val, "no tiket") {
				colTicketNo = cIdx
				headerRowIdx = rIdx
			} else if strings.Contains(val, "waktu") {
				colWaktu = cIdx
			} else if strings.Contains(val, "kode sensor") || strings.Contains(val, "kode") {
				colKode = cIdx
			} else if strings.Contains(val, "nama sensor") || strings.Contains(val, "sensor") {
				colNama = cIdx
			} else if strings.Contains(val, "tingkat") || strings.Contains(val, "severity") {
				colSeverity = cIdx
			} else if strings.Contains(val, "status") {
				colStatus = cIdx
			} else if strings.Contains(val, "keterangan") || strings.Contains(val, "deskripsi") {
				colDesc = cIdx
			}
		}
		if headerRowIdx != -1 && colTicketNo != -1 {
			break
		}
	}

	if headerRowIdx == -1 {
		return nil, errors.New("format tabel tiket insiden tidak dikenali (kolom nomor tiket tidak ditemukan)")
	}

	seenInBatch := make(map[string]bool)

	for rIdx := headerRowIdx + 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if len(row) <= colTicketNo {
			continue
		}

		ticketNo := strings.TrimSpace(row[colTicketNo])
		if ticketNo == "" || strings.EqualFold(ticketNo, "total") || strings.HasPrefix(strings.ToLower(ticketNo), "total") {
			continue
		}

		total++

		// Deduplikasi level batch
		if seenInBatch[strings.ToLower(ticketNo)] {
			skipped++
			continue
		}
		seenInBatch[strings.ToLower(ticketNo)] = true

		// Cek apakah sudah ada di database
		if s.repo != nil {
			exists, err := s.repo.CheckTicketExists(ticketNo)
			if err == nil && exists {
				skipped++
				continue
			}
		}

		// Ambil waktu
		waktuInsiden := time.Now()
		if colWaktu != -1 && len(row) > colWaktu {
			if parsed, err := parseFlexTime(row[colWaktu], loc); err == nil {
				waktuInsiden = parsed
			}
		}

		// Ambil sensor
		sName := "Suhu Ruang Server"
		if colNama != -1 && len(row) > colNama && strings.TrimSpace(row[colNama]) != "" {
			sName = strings.TrimSpace(row[colNama])
		} else if colKode != -1 && len(row) > colKode && strings.TrimSpace(row[colKode]) != "" {
			sName = ResolveSensorNameFromFilter(strings.TrimSpace(row[colKode]))
		}

		// Severity
		sev := model.SeverityKritis
		if colSeverity != -1 && len(row) > colSeverity && strings.TrimSpace(row[colSeverity]) != "" {
			sev = strings.TrimSpace(row[colSeverity])
		}

		// Status
		st := model.TicketStatusSelesai
		if colStatus != -1 && len(row) > colStatus && strings.TrimSpace(row[colStatus]) != "" {
			st = strings.TrimSpace(row[colStatus])
		}

		// Deskripsi
		desc := fmt.Sprintf("Insiden pada %s", sName)
		if colDesc != -1 && len(row) > colDesc && strings.TrimSpace(row[colDesc]) != "" {
			desc = strings.TrimSpace(row[colDesc])
		}

		tkt := &model.HelpdeskTicket{
			ID:           uuid.New(),
			TicketNumber: ticketNo,
			Severity:     sev,
			Title:        desc,
			Description:  desc,
			Status:       st,
			CreatedAt:    waktuInsiden,
		}

		if s.repo != nil {
			if err := s.repo.InsertImportedTicket(tkt, sName); err != nil {
				failed++
				continue
			}
		}
		imported++
	}

	// 2. Impor Data Telemetri dari Sheet 3 ("Rincian Telemetri Sensor") jika ada
	sheetTelName := ""
	for _, name := range sheetList {
		if strings.EqualFold(name, "Rincian Telemetri Sensor") {
			sheetTelName = name
			break
		}
	}

	if sheetTelName != "" && s.sensorService != nil {
		tRows, errTR := f.GetRows(sheetTelName)
		if errTR == nil && len(tRows) > 0 {
			tHeaderIdx := -1
			tColWaktu := -1
			tColKode := -1
			tColNama := -1
			tColNilai := -1
			tColStatus := -1
			tColKondisi := -1
			tColDesc := -1

			for rIdx, r := range tRows {
				for cIdx, cell := range r {
					val := strings.ToLower(strings.TrimSpace(cell))
					if strings.Contains(val, "waktu") {
						tColWaktu = cIdx
						tHeaderIdx = rIdx
					} else if strings.Contains(val, "kode sensor") || strings.Contains(val, "kode") {
						tColKode = cIdx
					} else if strings.Contains(val, "nama sensor") || strings.Contains(val, "sensor") {
						tColNama = cIdx
					} else if strings.Contains(val, "nilai") {
						tColNilai = cIdx
					} else if strings.Contains(val, "status") {
						tColStatus = cIdx
					} else if strings.Contains(val, "kondisi") {
						tColKondisi = cIdx
					} else if strings.Contains(val, "keterangan") || strings.Contains(val, "deskripsi") {
						tColDesc = cIdx
					}
				}
				if tHeaderIdx != -1 && tColKode != -1 {
					break
				}
			}

			if tHeaderIdx != -1 {
				var rawTelRows []RawImportRow
				for rIdx := tHeaderIdx + 1; rIdx < len(tRows); rIdx++ {
					row := tRows[rIdx]
					if len(row) <= tColKode || strings.TrimSpace(row[tColKode]) == "" {
						continue
					}
					codeStr := strings.TrimSpace(row[tColKode])
					if strings.EqualFold(codeStr, "total") || strings.HasPrefix(strings.ToLower(codeStr), "total") {
						continue
					}

					var recAt time.Time
					if tColWaktu != -1 && len(row) > tColWaktu {
						if parsed, err := s.sensorService.parseFlexibleTimestamp(row[tColWaktu]); err == nil {
							recAt = parsed
						}
					}
					if recAt.IsZero() {
						recAt = time.Now().In(loc)
					}

					sName := CodeToSensorNameMap[codeStr]
					if sName == "" && tColNama != -1 && len(row) > tColNama {
						sName = strings.TrimSpace(row[tColNama])
					}

					var val float64
					if tColNilai != -1 && len(row) > tColNilai {
						val, _ = s.sensorService.parseNumericValue(row[tColNilai])
					}

					kondisiStr := "Normal"
					if tColKondisi != -1 && len(row) > tColKondisi && strings.TrimSpace(row[tColKondisi]) != "" {
						kondisiStr = strings.TrimSpace(row[tColKondisi])
					}
					if tColStatus != -1 && len(row) > tColStatus && strings.EqualFold(strings.TrimSpace(row[tColStatus]), "offline") {
						kondisiStr = "Offline"
					}

					descStr := ""
					if tColDesc != -1 && len(row) > tColDesc {
						descStr = strings.TrimSpace(row[tColDesc])
					}

					rawTelRows = append(rawTelRows, RawImportRow{
						SensorCode:  codeStr,
						SensorName:  sName,
						SensorValue: val,
						Kondisi:     kondisiStr,
						Keterangan:  descStr,
						RecordedAt:  recAt,
					})
				}

				if len(rawTelRows) > 0 {
					saveRes, errSave := s.sensorService.saveImportedRows(rawTelRows, "xlsx")
					if errSave == nil && saveRes != nil {
						total += int64(saveRes.TotalRows)
						imported += int64(saveRes.ImportedRows)
						skipped += int64(saveRes.SkippedRows)
					}
				}
			}
		}
	}

	return &ReportImportResult{
		TotalRecords:    total,
		ImportedRecords: imported,
		SkippedRecords:  skipped,
		FailedRecords:   failed,
	}, nil
}

func (s *ReportService) importFromPDF(fileBytes []byte) (*ReportImportResult, error) {
	var total, imported, skipped, failed int64
	loc := time.FixedZone("WIB", 7*3600)
	seenInBatch := make(map[string]bool)

	// 1. Ekstraksi dan Restorasi Data Telemetri Sensor dari Tabel IV PDF
	if s.sensorService != nil {
		rawTelRows, errTel := s.sensorService.parsePDFRows(fileBytes)
		if errTel == nil && len(rawTelRows) > 0 {
			saveRes, errSave := s.sensorService.saveImportedRows(rawTelRows, "pdf")
			if errSave == nil && saveRes != nil {
				total += int64(saveRes.TotalRows)
				imported += int64(saveRes.ImportedRows)
				skipped += int64(saveRes.SkippedRows)
			}
		}
	}

	// 2. Ekstraksi dan Restorasi Data Tiket Insiden dari Tabel III PDF
	reader, err := pdf.NewReader(bytes.NewReader(fileBytes), int64(len(fileBytes)))
	if err != nil {
		if total > 0 {
			return &ReportImportResult{
				TotalRecords:    total,
				ImportedRecords: imported,
				SkippedRecords:  skipped,
				FailedRecords:   failed,
			}, nil
		}
		return nil, fmt.Errorf("gagal membaca berkas pdf: %w", err)
	}

	dateRegex := regexp.MustCompile(`\b\d{2}/\d{2}/\d{4}(?:\s+\d{2}:\d{2}(?::\d{2})?)?\b`)
	codeRegex := regexp.MustCompile(`\b(SHU-01|SHU-02|HUM-01|HUM-02|DOOR-01|MOV-01|VBR-01|SMK-01|LEAK-01)\b`)

	numPages := reader.NumPage()
	for i := 1; i <= numPages; i++ {
		page := reader.Page(i)
		text, err := page.GetPlainText(nil)
		if err != nil {
			continue
		}

		lines := strings.Split(text, "\n")
		for _, line := range lines {
			trimmed := strings.TrimSpace(line)
			// Deteksi pola tiket insiden TKT-XX
			if strings.Contains(trimmed, "TKT-") {
				fields := strings.Fields(trimmed)
				var tktNum string
				for _, fld := range fields {
					if strings.HasPrefix(fld, "TKT-") {
						tktNum = fld
						break
					}
				}

				if tktNum == "" {
					continue
				}

				total++

				if seenInBatch[strings.ToLower(tktNum)] {
					skipped++
					continue
				}
				seenInBatch[strings.ToLower(tktNum)] = true

				if s.repo != nil {
					exists, err := s.repo.CheckTicketExists(tktNum)
					if err == nil && exists {
						skipped++
						continue
					}
				}

				// Ekstrak waktu pembuatan jika ada di baris teks
				waktuInsiden := time.Now().In(loc)
				if dtMatch := dateRegex.FindString(trimmed); dtMatch != "" {
					if parsed, err := parseFlexTime(dtMatch, loc); err == nil {
						waktuInsiden = parsed
					}
				}

				// Ekstrak kode sensor jika ada
				sName := "Suhu Ruang Server"
				if cdMatch := codeRegex.FindString(trimmed); cdMatch != "" {
					sName = ResolveSensorNameFromFilter(cdMatch)
				}

				sev := model.SeverityKritis
				if strings.Contains(trimmed, "Peringatan") {
					sev = model.SeverityPeringatan
				}

				st := model.TicketStatusSelesai
				if strings.Contains(trimmed, "Aktif") {
					st = model.TicketStatusAktif
				} else if strings.Contains(trimmed, "Diproses") {
					st = model.TicketStatusDiproses
				}

				desc := fmt.Sprintf("Insiden %s pada %s", tktNum, sName)
				tkt := &model.HelpdeskTicket{
					ID:           uuid.New(),
					TicketNumber: tktNum,
					Severity:     sev,
					Title:        desc,
					Description:  desc,
					Status:       st,
					CreatedAt:    waktuInsiden,
				}

				if s.repo != nil {
					if err := s.repo.InsertImportedTicket(tkt, sName); err != nil {
						failed++
						continue
					}
				}
				imported++
			}
		}
	}

	return &ReportImportResult{
		TotalRecords:    total,
		ImportedRecords: imported,
		SkippedRecords:  skipped,
		FailedRecords:   failed,
	}, nil
}
