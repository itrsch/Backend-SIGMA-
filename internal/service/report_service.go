package service

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"math"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gomedium"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"
)

var (
	ErrUnsupportedExportFormat = errors.New("format ekspor tidak didukung (laporan tiket insiden dan kondisi sensor hanya mendukung format png dan xlsx)")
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

type ReportService struct {
	repo                *repository.ReportRepository
	sensorService       *SensorService
	notificationService *NotificationService
}

// Pasang layanan notifikasi web pada ReportService
func (s *ReportService) SetNotificationService(svc *NotificationService) {
	s.notificationService = svc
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
		items := make([]repository.IncidentDistributionItem, 0, len(repository.CanonicalSensorOrder))
		for _, cs := range repository.CanonicalSensorOrder {
			items = append(items, repository.IncidentDistributionItem{
				SensorCode: cs.Code,
				SensorName: cs.Name,
				Count:      0,
				Percentage: 0.0,
			})
		}
		res.TicketDistribution.TotalTickets = 0
		res.TicketDistribution.Items = items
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

// ExportReport mengekspor data laporan tiket insiden dan kondisi sensor ke berkas gambar (.png) atau lembar kerja Excel (.xlsx) resmi
func (s *ReportService) ExportReport(format, sensorFilter, startDateStr, endDateStr string, actorID ...uuid.UUID) ([]byte, string, error) {
	fmtClean := strings.ToLower(strings.TrimSpace(format))
	if fmtClean == "" {
		fmtClean = "png" // Format default resmi untuk Report adalah PNG
	}
	if fmtClean != "png" && fmtClean != "xlsx" {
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
		sDisp := startPtr.Format("02/01/2006")
		eDisp := endPtr.Format("02/01/2006")
		sFile := startPtr.Format("02-01-2006")
		eFile := endPtr.Format("02-01-2006")
		if sFile == eFile {
			periodeStr = sDisp
			filenamePeriode = sFile
		} else {
			periodeStr = fmt.Sprintf("%s s/d %s", sDisp, eDisp)
			filenamePeriode = fmt.Sprintf("%s sd %s", sFile, eFile)
		}
	} else if startPtr != nil {
		periodeStr = fmt.Sprintf("Mulai %s", startPtr.Format("02/01/2006"))
		filenamePeriode = fmt.Sprintf("Mulai %s", startPtr.Format("02-01-2006"))
	} else if endPtr != nil {
		periodeStr = fmt.Sprintf("Sampai %s", endPtr.Format("02/01/2006"))
		filenamePeriode = fmt.Sprintf("Sampai %s", endPtr.Format("02-01-2006"))
	}

	stats, err := s.GetReportStatistics(sensorFilter, startDateStr, endDateStr)
	if err != nil {
		return nil, "", err
	}

	if fmtClean == "xlsx" {
		filename := fmt.Sprintf("Riwayat Laporan Tiket Insiden dan Kondisi Sensor (%s).xlsx", filenamePeriode)
		xlsxBytes, err := s.generateReportXLSX(stats, sensorFilter, periodeStr, now)
		if err != nil {
			return nil, "", err
		}
		if s.notificationService != nil {
			s.notificationService.NotifyExportSuccess(firstActorID(actorID...), model.NotificationEventReportExported, "Report")
		}
		return xlsxBytes, filename, nil
	}

	filename := fmt.Sprintf("Riwayat Laporan Tiket Insiden dan Kondisi Sensor (%s).png", filenamePeriode)
	pngBytes, err := s.generateReportPNG(stats, sensorFilter, periodeStr, now)
	if err != nil {
		return nil, "", err
	}
	if s.notificationService != nil {
		s.notificationService.NotifyExportSuccess(firstActorID(actorID...), model.NotificationEventReportExported, "Report")
	}

	return pngBytes, filename, nil
}

// generateReportXLSX menghasilkan berkas Excel (.xlsx) resmi dengan Kop Surat RS Citra Husada (identik Server Access), tabel distribusi berumus Excel, dan grafik bulat native Excel (Doughnut Chart)
func (s *ReportService) generateReportXLSX(stats *ReportStatisticsResponse, sensorFilter, periodeStr string, now time.Time) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()

	sheetName := "Laporan Sensor"
	defaultSheet := f.GetSheetName(0)
	_ = f.SetSheetName(defaultSheet, sheetName)

	// 1. Atur Lebar Kolom A-J Identik 100% dengan Kop Surat Server Access
	colWidths := map[string]float64{
		"A": 5.66,
		"B": 22.00,
		"C": 34.55,
		"D": 22.00,
		"E": 21.00,
		"F": 14.00,
		"G": 15.33,
		"H": 15.44,
		"I": 20.55,
		"J": 14.66,
	}
	for col, w := range colWidths {
		_ = f.SetColWidth(sheetName, col, col, w)
	}

	// Styles - Times New Roman Sesuai Template Resmi RS Citra Husada
	kopBold14Style, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 14, Color: "#000000", Family: "Times New Roman"},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
	})

	kopWebEmail14Style, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: false, Size: 14, Color: "#000000", Family: "Times New Roman", Underline: "single"},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
	})

	docTitleStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 12, Color: "#000000", Family: "Times New Roman"},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
	})

	metaLabelStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 11, Color: "#1E293B", Family: "Times New Roman"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#F1F5F9"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "left", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#94A3B8", Style: 1},
			{Type: "top", Color: "#94A3B8", Style: 1},
			{Type: "bottom", Color: "#94A3B8", Style: 1},
			{Type: "right", Color: "#94A3B8", Style: 1},
		},
	})

	metaValStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Size: 11, Color: "#0F172A", Family: "Times New Roman"},
		Alignment: &excelize.Alignment{Horizontal: "left", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#94A3B8", Style: 1},
			{Type: "top", Color: "#94A3B8", Style: 1},
			{Type: "bottom", Color: "#94A3B8", Style: 1},
			{Type: "right", Color: "#94A3B8", Style: 1},
		},
	})

	sectionHeaderStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#0F172A", Size: 11, Family: "Times New Roman"},
		Alignment: &excelize.Alignment{Horizontal: "left", Vertical: "center"},
	})

	headerStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#FFFFFF", Size: 10.5, Family: "Times New Roman"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#374151"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true},
		Border: []excelize.Border{
			{Type: "left", Color: "#9CA3AF", Style: 1},
			{Type: "top", Color: "#9CA3AF", Style: 1},
			{Type: "bottom", Color: "#9CA3AF", Style: 1},
			{Type: "right", Color: "#9CA3AF", Style: 1},
		},
	})

	makeDataStyles := func(bgHex string) (int, int, int) {
		var fill excelize.Fill
		if bgHex != "" {
			fill = excelize.Fill{Type: "pattern", Color: []string{bgHex}, Pattern: 1}
		}
		borders := []excelize.Border{
			{Type: "left", Color: "#CBD5E1", Style: 1},
			{Type: "top", Color: "#CBD5E1", Style: 1},
			{Type: "bottom", Color: "#CBD5E1", Style: 1},
			{Type: "right", Color: "#CBD5E1", Style: 1},
		}
		cCenter, _ := f.NewStyle(&excelize.Style{
			Font:      &excelize.Font{Size: 11, Color: "#1E293B", Family: "Times New Roman"},
			Fill:      fill,
			Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true},
			Border:    borders,
		})
		cLeft, _ := f.NewStyle(&excelize.Style{
			Font:      &excelize.Font{Size: 11, Color: "#1E293B", Family: "Times New Roman"},
			Fill:      fill,
			Alignment: &excelize.Alignment{Horizontal: "left", Vertical: "center", WrapText: true},
			Border:    borders,
		})
		cPct, _ := f.NewStyle(&excelize.Style{
			Font:      &excelize.Font{Size: 11, Color: "#1E293B", Family: "Times New Roman"},
			Fill:      fill,
			Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
			NumFmt:    10, // 0.0%
			Border:    borders,
		})
		return cCenter, cLeft, cPct
	}
	cellCenterEven, cellLeftEven, cellPctEven := makeDataStyles("")
	cellCenterOdd, cellLeftOdd, cellPctOdd := makeDataStyles("#F8FAFC")

	totalStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 11, Color: "#0F172A", Family: "Times New Roman"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#E2E8F0"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#94A3B8", Style: 1},
			{Type: "top", Color: "#94A3B8", Style: 1},
			{Type: "bottom", Color: "#94A3B8", Style: 1},
			{Type: "right", Color: "#94A3B8", Style: 1},
		},
	})

	totalPctStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 11, Color: "#0F172A", Family: "Times New Roman"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#E2E8F0"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		NumFmt:    9, // 0%
		Border: []excelize.Border{
			{Type: "left", Color: "#94A3B8", Style: 1},
			{Type: "top", Color: "#94A3B8", Style: 1},
			{Type: "bottom", Color: "#94A3B8", Style: 1},
			{Type: "right", Color: "#94A3B8", Style: 1},
		},
	})

	// 2. Kop Surat Native Resmi RS Citra Husada Jember (100% Center terhadap Lebar Penuh A-J)
	for r := 1; r <= 4; r++ {
		_ = f.SetRowHeight(sheetName, r, 18)
	}
	_ = f.SetRowHeight(sheetName, 5, 15)
	_ = f.SetRowHeight(sheetName, 6, 15)

	_ = f.MergeCell(sheetName, "A1", "J1")
	_ = f.SetCellValue(sheetName, "A1", "RUMAH SAKIT CITRA HUSADA JEMBER")
	_ = f.SetCellStyle(sheetName, "A1", "J1", kopBold14Style)

	_ = f.MergeCell(sheetName, "A2", "J2")
	_ = f.SetCellValue(sheetName, "A2", "Jl. Teratai No. 22 Jember")
	_ = f.SetCellStyle(sheetName, "A2", "J2", kopBold14Style)

	_ = f.MergeCell(sheetName, "A3", "J3")
	_ = f.SetCellValue(sheetName, "A3", "Telp. (0331) 486200 Fax. (0331) 427088")
	_ = f.SetCellStyle(sheetName, "A3", "J3", kopBold14Style)

	_ = f.MergeCell(sheetName, "A4", "J4")
	_ = f.SetCellValue(sheetName, "A4", "Website : www.rscitrahusada.com  Email : rs_citrahusada@yahoo.co.id")
	_ = f.SetCellStyle(sheetName, "A4", "J4", kopWebEmail14Style)
	_ = f.SetCellHyperLink(sheetName, "A4", "http://www.rscitrahusada.com/", "External")

	// Dual Logo Simetris Tepat di Kiri & Kanan Teks Kop Surat (Berjarak Sama dari Titik Tengah A-J)
	if logoRSPath := getAssetImagePath("logo_rs.png"); logoRSPath != "" {
		_ = f.AddPicture(sheetName, "C1", logoRSPath, &excelize.GraphicOptions{
			ScaleX:          0.40,
			ScaleY:          0.40,
			OffsetX:         55,
			OffsetY:         10,
			LockAspectRatio: true,
		})
	}
	if logoKarsPath := getAssetImagePath("logo_kars.png"); logoKarsPath != "" {
		_ = f.AddPicture(sheetName, "H1", logoKarsPath, &excelize.GraphicOptions{
			ScaleX:          0.43,
			ScaleY:          0.43,
			OffsetX:         32,
			OffsetY:         0,
			LockAspectRatio: true,
		})
	}

	// 3. Judul Laporan (Baris 7: Merged A7:J7)
	_ = f.MergeCell(sheetName, "A7", "J7")
	_ = f.SetCellValue(sheetName, "A7", "LAPORAN TIKET INSIDEN DAN KONDISI SENSOR")
	_ = f.SetCellStyle(sheetName, "A7", "J7", docTitleStyle)
	_ = f.SetRowHeight(sheetName, 7, 16)
	_ = f.SetRowHeight(sheetName, 8, 10)

	// 4. Kotak Metadata Resmi RS Citra Husada (Baris 9 & 10)
	filterDisplay := strings.TrimSpace(sensorFilter)
	if filterDisplay == "" || strings.EqualFold(filterDisplay, "all") {
		filterDisplay = "Semua Sensor (10 Sensor)"
	}
	loc := time.FixedZone("WIB", 7*3600)
	nowWIB := now.In(loc).Format("02/01/2006 15:04:05") + " WIB"

	var totalTickets int64
	var totalRecords int64
	if stats != nil {
		totalTickets = stats.TicketDistribution.TotalTickets
		totalRecords = stats.ConditionDistribution.TotalRecords
	}

	_ = f.MergeCell(sheetName, "A9", "B9")
	_ = f.SetCellValue(sheetName, "A9", "Rentang Tanggal")
	_ = f.SetCellStyle(sheetName, "A9", "B9", metaLabelStyle)

	_ = f.MergeCell(sheetName, "C9", "E9")
	_ = f.SetCellValue(sheetName, "C9", ": "+periodeStr)
	_ = f.SetCellStyle(sheetName, "C9", "E9", metaValStyle)

	_ = f.MergeCell(sheetName, "F9", "G9")
	_ = f.SetCellValue(sheetName, "F9", "Tanggal Cetak")
	_ = f.SetCellStyle(sheetName, "F9", "G9", metaLabelStyle)

	_ = f.MergeCell(sheetName, "H9", "J9")
	_ = f.SetCellValue(sheetName, "H9", ": "+nowWIB)
	_ = f.SetCellStyle(sheetName, "H9", "J9", metaValStyle)

	_ = f.MergeCell(sheetName, "A10", "B10")
	_ = f.SetCellValue(sheetName, "A10", "Filter Sensor")
	_ = f.SetCellStyle(sheetName, "A10", "B10", metaLabelStyle)

	_ = f.MergeCell(sheetName, "C10", "E10")
	_ = f.SetCellValue(sheetName, "C10", ": "+filterDisplay)
	_ = f.SetCellStyle(sheetName, "C10", "E10", metaValStyle)

	_ = f.MergeCell(sheetName, "F10", "G10")
	_ = f.SetCellValue(sheetName, "F10", "Ringkasan Data")
	_ = f.SetCellStyle(sheetName, "F10", "G10", metaLabelStyle)

	_ = f.MergeCell(sheetName, "H10", "J10")
	_ = f.SetCellValue(sheetName, "H10", fmt.Sprintf(": %d Tiket Insiden | %d Rekaman Kondisi", totalTickets, totalRecords))
	_ = f.SetCellStyle(sheetName, "H10", "J10", metaValStyle)

	_ = f.SetRowHeight(sheetName, 9, 20)
	_ = f.SetRowHeight(sheetName, 10, 20)
	_ = f.SetRowHeight(sheetName, 11, 10)

	// 5. BAGIAN 1: DISTRIBUSI TIKET INSIDEN PER SENSOR (Kolom A-E: Tabel Data Berumus Excel, Kolom F-J: Native Excel Doughnut Chart)
	_ = f.MergeCell(sheetName, "A12", "E12")
	_ = f.SetCellValue(sheetName, "A12", "BAGIAN 1: DISTRIBUSI TIKET INSIDEN PER SENSOR")
	_ = f.SetCellStyle(sheetName, "A12", "E12", sectionHeaderStyle)
	_ = f.SetRowHeight(sheetName, 12, 22)

	_ = f.SetCellValue(sheetName, "A13", "No")
	_ = f.SetCellValue(sheetName, "B13", "Kode Sensor")
	_ = f.SetCellValue(sheetName, "C13", "Nama Sensor")
	_ = f.SetCellValue(sheetName, "D13", "Jumlah Tiket Insiden")
	_ = f.SetCellValue(sheetName, "E13", "Persentase (%)")
	_ = f.SetCellStyle(sheetName, "A13", "E13", headerStyle)
	_ = f.SetRowHeight(sheetName, 13, 24)

	var ticketItems []repository.IncidentDistributionItem
	if stats != nil {
		ticketItems = stats.TicketDistribution.Items
	}
	if len(ticketItems) == 0 {
		for _, cs := range repository.CanonicalSensorOrder {
			ticketItems = append(ticketItems, repository.IncidentDistributionItem{
				SensorCode: cs.Code,
				SensorName: cs.Name,
				Count:      0,
				Percentage: 0.0,
			})
		}
	}

	bagian1StartDataRow := 14
	bagian1EndDataRow := bagian1StartDataRow + len(ticketItems) - 1
	bagian1TotalRow := bagian1EndDataRow + 1

	rowCursor := bagian1StartDataRow
	for idx, item := range ticketItems {
		cCenter, cLeft, cPct := cellCenterEven, cellLeftEven, cellPctEven
		if idx%2 == 1 {
			cCenter, cLeft, cPct = cellCenterOdd, cellLeftOdd, cellPctOdd
		}
		_ = f.SetCellValue(sheetName, fmt.Sprintf("A%d", rowCursor), idx+1)
		_ = f.SetCellValue(sheetName, fmt.Sprintf("B%d", rowCursor), item.SensorCode)
		_ = f.SetCellValue(sheetName, fmt.Sprintf("C%d", rowCursor), item.SensorName)
		_ = f.SetCellValue(sheetName, fmt.Sprintf("D%d", rowCursor), item.Count)
		_ = f.SetCellFormula(sheetName, fmt.Sprintf("E%d", rowCursor), fmt.Sprintf("IF($D$%d=0,0,D%d/$D$%d)", bagian1TotalRow, rowCursor, bagian1TotalRow))

		_ = f.SetCellStyle(sheetName, fmt.Sprintf("A%d", rowCursor), fmt.Sprintf("B%d", rowCursor), cCenter)
		_ = f.SetCellStyle(sheetName, fmt.Sprintf("C%d", rowCursor), fmt.Sprintf("C%d", rowCursor), cLeft)
		_ = f.SetCellStyle(sheetName, fmt.Sprintf("D%d", rowCursor), fmt.Sprintf("D%d", rowCursor), cCenter)
		_ = f.SetCellStyle(sheetName, fmt.Sprintf("E%d", rowCursor), fmt.Sprintf("E%d", rowCursor), cPct)
		_ = f.SetRowHeight(sheetName, rowCursor, 25)
		rowCursor++
	}

	_ = f.MergeCell(sheetName, fmt.Sprintf("A%d", rowCursor), fmt.Sprintf("C%d", rowCursor))
	_ = f.SetCellValue(sheetName, fmt.Sprintf("A%d", rowCursor), "TOTAL TIKET INSIDEN")
	_ = f.SetCellFormula(sheetName, fmt.Sprintf("D%d", rowCursor), fmt.Sprintf("SUM(D%d:D%d)", bagian1StartDataRow, bagian1EndDataRow))
	_ = f.SetCellFormula(sheetName, fmt.Sprintf("E%d", rowCursor), fmt.Sprintf("IF(D%d=0,0,SUM(E%d:E%d))", rowCursor, bagian1StartDataRow, bagian1EndDataRow))
	_ = f.SetCellStyle(sheetName, fmt.Sprintf("A%d", rowCursor), fmt.Sprintf("D%d", rowCursor), totalStyle)
	_ = f.SetCellStyle(sheetName, fmt.Sprintf("E%d", rowCursor), fmt.Sprintf("E%d", rowCursor), totalPctStyle)
	_ = f.SetRowHeight(sheetName, rowCursor, 26)
	rowCursor++

	_ = f.SetRowHeight(sheetName, rowCursor, 18)
	rowCursor++

	// 6. BAGIAN 2: DISTRIBUSI KONDISI SENSOR (Kolom A-E: Tabel Data Berumus Excel, Kolom F-J: Native Excel Doughnut Chart)
	bagian2StartRow := rowCursor
	_ = f.MergeCell(sheetName, fmt.Sprintf("A%d", rowCursor), fmt.Sprintf("E%d", rowCursor))
	_ = f.SetCellValue(sheetName, fmt.Sprintf("A%d", rowCursor), "BAGIAN 2: DISTRIBUSI KONDISI SENSOR")
	_ = f.SetCellStyle(sheetName, fmt.Sprintf("A%d", rowCursor), fmt.Sprintf("E%d", rowCursor), sectionHeaderStyle)
	_ = f.SetRowHeight(sheetName, rowCursor, 22)
	rowCursor++

	bagian2HeaderRow := rowCursor
	_ = f.SetCellValue(sheetName, fmt.Sprintf("A%d", rowCursor), "No")
	_ = f.MergeCell(sheetName, fmt.Sprintf("B%d", rowCursor), fmt.Sprintf("C%d", rowCursor))
	_ = f.SetCellValue(sheetName, fmt.Sprintf("B%d", rowCursor), "Kondisi Sensor")
	_ = f.SetCellValue(sheetName, fmt.Sprintf("D%d", rowCursor), "Jumlah Rekaman")
	_ = f.SetCellValue(sheetName, fmt.Sprintf("E%d", rowCursor), "Persentase (%)")
	_ = f.SetCellStyle(sheetName, fmt.Sprintf("A%d", rowCursor), fmt.Sprintf("E%d", rowCursor), headerStyle)
	_ = f.SetRowHeight(sheetName, rowCursor, 24)
	rowCursor++

	var condItems []repository.ConditionDistributionItem
	if stats != nil {
		condItems = stats.ConditionDistribution.Items
	}
	if len(condItems) == 0 {
		for _, cName := range []string{model.SeverityNormal, model.SeverityPeringatan, model.SeverityKritis, "Offline"} {
			condItems = append(condItems, repository.ConditionDistributionItem{
				Condition:  cName,
				Count:      0,
				Percentage: 0.0,
			})
		}
	}

	bagian2StartDataRow := rowCursor
	bagian2EndDataRow := bagian2StartDataRow + len(condItems) - 1
	bagian2TotalRow := bagian2EndDataRow + 1

	for idx, item := range condItems {
		cCenter, _, cPct := cellCenterEven, cellLeftEven, cellPctEven
		if idx%2 == 1 {
			cCenter, _, cPct = cellCenterOdd, cellLeftOdd, cellPctOdd
		}
		_ = f.SetCellValue(sheetName, fmt.Sprintf("A%d", rowCursor), idx+1)
		_ = f.MergeCell(sheetName, fmt.Sprintf("B%d", rowCursor), fmt.Sprintf("C%d", rowCursor))
		_ = f.SetCellValue(sheetName, fmt.Sprintf("B%d", rowCursor), item.Condition)
		_ = f.SetCellValue(sheetName, fmt.Sprintf("D%d", rowCursor), item.Count)
		_ = f.SetCellFormula(sheetName, fmt.Sprintf("E%d", rowCursor), fmt.Sprintf("IF($D$%d=0,0,D%d/$D$%d)", bagian2TotalRow, rowCursor, bagian2TotalRow))

		_ = f.SetCellStyle(sheetName, fmt.Sprintf("A%d", rowCursor), fmt.Sprintf("D%d", rowCursor), cCenter)
		_ = f.SetCellStyle(sheetName, fmt.Sprintf("E%d", rowCursor), fmt.Sprintf("E%d", rowCursor), cPct)
		_ = f.SetRowHeight(sheetName, rowCursor, 28)
		rowCursor++
	}

	_ = f.MergeCell(sheetName, fmt.Sprintf("A%d", rowCursor), fmt.Sprintf("C%d", rowCursor))
	_ = f.SetCellValue(sheetName, fmt.Sprintf("A%d", rowCursor), "TOTAL KONDISI SENSOR")
	_ = f.SetCellFormula(sheetName, fmt.Sprintf("D%d", rowCursor), fmt.Sprintf("SUM(D%d:D%d)", bagian2StartDataRow, bagian2EndDataRow))
	_ = f.SetCellFormula(sheetName, fmt.Sprintf("E%d", rowCursor), fmt.Sprintf("IF(D%d=0,0,SUM(E%d:E%d))", rowCursor, bagian2StartDataRow, bagian2EndDataRow))
	_ = f.SetCellStyle(sheetName, fmt.Sprintf("A%d", rowCursor), fmt.Sprintf("D%d", rowCursor), totalStyle)
	_ = f.SetCellStyle(sheetName, fmt.Sprintf("E%d", rowCursor), fmt.Sprintf("E%d", rowCursor), totalPctStyle)
	_ = f.SetRowHeight(sheetName, rowCursor, 26)

	// 7. Buat 2 Objek Grafik Bulat Native Microsoft Excel (Doughnut Chart) Sejajar Rapi dengan Tabel & Batas Kanan Kolom J
	varyColors := true
	_ = f.AddChart(sheetName, "F12", &excelize.Chart{
		Type:       excelize.Doughnut,
		VaryColors: &varyColors,
		HoleSize:   58,
		Format: excelize.GraphicOptions{
			OffsetX: 16,
			OffsetY: 0,
		},
		Dimension: excelize.ChartDimension{
			Width:  608,
			Height: 384,
		},
		Fill: excelize.Fill{
			Type:    "pattern",
			Color:   []string{"#FFFFFF"},
			Pattern: 1,
		},
		Border: excelize.LineOptions{
			Fill:  excelize.Fill{Type: "pattern", Color: []string{"#CBD5E1"}, Pattern: 1},
			Width: 1,
		},
		Title: excelize.ChartTitle{
			Paragraph: []excelize.RichTextRun{
				{
					Text: "Distribusi Tiket Insiden per Sensor",
					Font: &excelize.Font{Bold: true, Size: 11.5, Family: "Times New Roman", Color: "#0F172A"},
				},
			},
		},
		Legend: excelize.ChartLegend{
			Position:      "right",
			ShowLegendKey: false,
			Font:          &excelize.Font{Size: 9.5, Family: "Times New Roman", Color: "#334155"},
		},
		PlotArea: excelize.ChartPlotArea{
			ShowPercent: true,
			ShowVal:     false,
			ShowCatName: false,
			ShowSerName: false,
			NumFmt: excelize.ChartNumFmt{
				CustomNumFmt: `0%;-0%;""`,
				SourceLinked: false,
			},
		},
		Series: []excelize.ChartSeries{
			{
				Name:       fmt.Sprintf("'%s'!$D$13", sheetName),
				Categories: fmt.Sprintf("'%s'!$C$%d:$C$%d", sheetName, bagian1StartDataRow, bagian1EndDataRow),
				Values:     fmt.Sprintf("'%s'!$D$%d:$D$%d", sheetName, bagian1StartDataRow, bagian1EndDataRow),
				Line: excelize.LineOptions{
					Fill:  excelize.Fill{Type: "pattern", Color: []string{"#FFFFFF"}, Pattern: 1},
					Width: 1.5,
				},
				DataPoint: []excelize.ChartDataPoint{
					{Index: 0, Fill: excelize.Fill{Type: "pattern", Color: []string{"#3B82F6"}, Pattern: 1}},
					{Index: 1, Fill: excelize.Fill{Type: "pattern", Color: []string{"#10B981"}, Pattern: 1}},
					{Index: 2, Fill: excelize.Fill{Type: "pattern", Color: []string{"#F59E0B"}, Pattern: 1}},
					{Index: 3, Fill: excelize.Fill{Type: "pattern", Color: []string{"#8B5CF6"}, Pattern: 1}},
					{Index: 4, Fill: excelize.Fill{Type: "pattern", Color: []string{"#EF4444"}, Pattern: 1}},
					{Index: 5, Fill: excelize.Fill{Type: "pattern", Color: []string{"#06B6D4"}, Pattern: 1}},
					{Index: 6, Fill: excelize.Fill{Type: "pattern", Color: []string{"#F97316"}, Pattern: 1}},
					{Index: 7, Fill: excelize.Fill{Type: "pattern", Color: []string{"#EC4899"}, Pattern: 1}},
					{Index: 8, Fill: excelize.Fill{Type: "pattern", Color: []string{"#A855F7"}, Pattern: 1}},
					{Index: 9, Fill: excelize.Fill{Type: "pattern", Color: []string{"#14B8A6"}, Pattern: 1}},
				},
			},
		},
	})

	_ = f.AddChart(sheetName, fmt.Sprintf("F%d", bagian2StartRow), &excelize.Chart{
		Type:       excelize.Doughnut,
		VaryColors: &varyColors,
		HoleSize:   58,
		Format: excelize.GraphicOptions{
			OffsetX: 16,
			OffsetY: 0,
		},
		Dimension: excelize.ChartDimension{
			Width:  608,
			Height: 218,
		},
		Fill: excelize.Fill{
			Type:    "pattern",
			Color:   []string{"#FFFFFF"},
			Pattern: 1,
		},
		Border: excelize.LineOptions{
			Fill:  excelize.Fill{Type: "pattern", Color: []string{"#CBD5E1"}, Pattern: 1},
			Width: 1,
		},
		Title: excelize.ChartTitle{
			Paragraph: []excelize.RichTextRun{
				{
					Text: "Distribusi Kondisi Sensor",
					Font: &excelize.Font{Bold: true, Size: 11.5, Family: "Times New Roman", Color: "#0F172A"},
				},
			},
		},
		Legend: excelize.ChartLegend{
			Position:      "right",
			ShowLegendKey: false,
			Font:          &excelize.Font{Size: 10, Family: "Times New Roman", Color: "#334155"},
		},
		PlotArea: excelize.ChartPlotArea{
			ShowPercent: true,
			ShowVal:     false,
			ShowCatName: false,
			ShowSerName: false,
			NumFmt: excelize.ChartNumFmt{
				CustomNumFmt: `0%;-0%;""`,
				SourceLinked: false,
			},
		},
		Series: []excelize.ChartSeries{
			{
				Name:       fmt.Sprintf("'%s'!$D$%d", sheetName, bagian2HeaderRow),
				Categories: fmt.Sprintf("'%s'!$B$%d:$B$%d", sheetName, bagian2StartDataRow, bagian2EndDataRow),
				Values:     fmt.Sprintf("'%s'!$D$%d:$D$%d", sheetName, bagian2StartDataRow, bagian2EndDataRow),
				Line: excelize.LineOptions{
					Fill:  excelize.Fill{Type: "pattern", Color: []string{"#FFFFFF"}, Pattern: 1},
					Width: 1.5,
				},
				DataPoint: []excelize.ChartDataPoint{
					{Index: 0, Fill: excelize.Fill{Type: "pattern", Color: []string{"#10B981"}, Pattern: 1}},
					{Index: 1, Fill: excelize.Fill{Type: "pattern", Color: []string{"#F59E0B"}, Pattern: 1}},
					{Index: 2, Fill: excelize.Fill{Type: "pattern", Color: []string{"#EF4444"}, Pattern: 1}},
					{Index: 3, Fill: excelize.Fill{Type: "pattern", Color: []string{"#64748B"}, Pattern: 1}},
				},
			},
		},
	})

	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return polishReportXLSXDrawingsAndCharts(buf.Bytes())
}

// polishReportXLSXDrawingsAndCharts menyisipkan garis kop surat simetris penuh (A-J) dan menyelaraskan posisi horizontal plot area serta legenda antara Chart 1 dan Chart 2
func polishReportXLSXDrawingsAndCharts(xlsxBytes []byte) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(xlsxBytes), int64(len(xlsxBytes)))
	if err != nil {
		return xlsxBytes, nil
	}

	// Garis kop surat compound thickThin (4.5 pt) membentang penuh simetris dari tepi kiri Kolom A (col 0) hingga tepi kanan Kolom J (col 10)
	const fullWidthKopLineXML = `<xdr:twoCellAnchor><xdr:from><xdr:col>0</xdr:col><xdr:colOff>0</xdr:colOff><xdr:row>5</xdr:row><xdr:rowOff>52070</xdr:rowOff></xdr:from><xdr:to><xdr:col>10</xdr:col><xdr:colOff>0</xdr:colOff><xdr:row>5</xdr:row><xdr:rowOff>52070</xdr:rowOff></xdr:to><xdr:cxnSp macro=""><xdr:nvCxnSpPr><xdr:cNvPr id="999" name="Line 2"/><xdr:cNvCxnSpPr><a:cxnSpLocks noChangeShapeType="1"/></xdr:cNvCxnSpPr></xdr:nvCxnSpPr><xdr:spPr bwMode="auto"><a:xfrm><a:off x="0" y="1042670"/><a:ext cx="13600000" cy="0"/></a:xfrm><a:prstGeom prst="line"><a:avLst/></a:prstGeom><a:noFill/><a:ln w="57150" cmpd="thickThin"><a:solidFill><a:srgbClr val="000000"/></a:solidFill><a:round/><a:headEnd/><a:tailEnd/></a:ln></xdr:spPr></xdr:cxnSp><xdr:clientData/></xdr:twoCellAnchor></xdr:wsDr>`

	// Manual layout seragam (default namespace OpenXML chart tanpa prefix c:) agar plot area donat dan batas kiri legenda Chart 1 & Chart 2 sejajar lurus secara vertikal
	const plotAreaLayoutXML = `<plotArea><layout><manualLayout><layoutTarget val="inner"/><xMode val="edge"/><yMode val="edge"/><x val="0.06"/><y val="0.16"/><w val="0.50"/><h val="0.76"/></manualLayout></layout>`
	const legend1LayoutXML = `<legend><legendPos val="r"></legendPos><layout><manualLayout><xMode val="edge"/><yMode val="edge"/><x val="0.62"/><y val="0.14"/><w val="0.36"/><h val="0.80"/></manualLayout></layout>`
	const legend2LayoutXML = `<legend><legendPos val="r"></legendPos><layout><manualLayout><xMode val="edge"/><yMode val="edge"/><x val="0.62"/><y val="0.24"/><w val="0.22"/><h val="0.56"/></manualLayout></layout>`

	var outBuf bytes.Buffer
	zw := zip.NewWriter(&outBuf)

	for _, zf := range zr.File {
		rc, errOpen := zf.Open()
		if errOpen != nil {
			return xlsxBytes, nil
		}
		content, errRead := io.ReadAll(rc)
		_ = rc.Close()
		if errRead != nil {
			return xlsxBytes, nil
		}

		switch zf.Name {
		case "xl/drawings/drawing1.xml":
			strContent := string(content)
			if strings.Contains(strContent, "</xdr:wsDr>") {
				strContent = strings.Replace(strContent, "</xdr:wsDr>", fullWidthKopLineXML, 1)
				content = []byte(strContent)
			}
		case "xl/charts/chart1.xml":
			strContent := string(content)
			strContent = strings.Replace(strContent, "<plotArea>", plotAreaLayoutXML, 1)
			strContent = strings.Replace(strContent, `<legend><legendPos val="r"></legendPos>`, legend1LayoutXML, 1)
			content = []byte(strContent)
		case "xl/charts/chart2.xml":
			strContent := string(content)
			strContent = strings.Replace(strContent, "<plotArea>", plotAreaLayoutXML, 1)
			strContent = strings.Replace(strContent, `<legend><legendPos val="r"></legendPos>`, legend2LayoutXML, 1)
			content = []byte(strContent)
		}

		hdr := zf.FileHeader
		w, errCreate := zw.CreateHeader(&hdr)
		if errCreate != nil {
			return xlsxBytes, nil
		}
		if _, errWrite := w.Write(content); errWrite != nil {
			return xlsxBytes, nil
		}
	}

	if err := zw.Close(); err != nil {
		return xlsxBytes, nil
	}
	return outBuf.Bytes(), nil
}

type chartSlice struct {
	Label      string
	SubLabel   string
	Count      int64
	Percentage float64
	Color      color.RGBA
}

type reportFonts struct {
	hospTitle   font.Face // 18pt Bold
	hospSub     font.Face // 11pt Regular
	repTitle    font.Face // 16.5pt Bold
	metaLabel   font.Face // 10.5pt Bold
	metaVal     font.Face // 11pt Regular
	cardTitle   font.Face // 17pt Bold
	cardSub     font.Face // 11.5pt Regular
	donutNum    font.Face // 38pt Bold
	donutLabel  font.Face // 8.5pt Bold
	slicePct    font.Face // 11pt Bold
	legendItem  font.Face // 13pt Medium
	legendVal   font.Face // 13pt Medium
	condItem    font.Face // 15pt Medium
	condVal     font.Face // 15pt Medium
}

func (rf *reportFonts) Close() {
	if rf.hospTitle != nil {
		_ = rf.hospTitle.Close()
	}
	if rf.hospSub != nil {
		_ = rf.hospSub.Close()
	}
	if rf.repTitle != nil {
		_ = rf.repTitle.Close()
	}
	if rf.metaLabel != nil {
		_ = rf.metaLabel.Close()
	}
	if rf.metaVal != nil {
		_ = rf.metaVal.Close()
	}
	if rf.cardTitle != nil {
		_ = rf.cardTitle.Close()
	}
	if rf.cardSub != nil {
		_ = rf.cardSub.Close()
	}
	if rf.donutNum != nil {
		_ = rf.donutNum.Close()
	}
	if rf.donutLabel != nil {
		_ = rf.donutLabel.Close()
	}
	if rf.slicePct != nil {
		_ = rf.slicePct.Close()
	}
	if rf.legendItem != nil {
		_ = rf.legendItem.Close()
	}
	if rf.legendVal != nil {
		_ = rf.legendVal.Close()
	}
	if rf.condItem != nil {
		_ = rf.condItem.Close()
	}
	if rf.condVal != nil {
		_ = rf.condVal.Close()
	}
}

func initReportFonts() (*reportFonts, error) {
	boldFont, err := opentype.Parse(gobold.TTF)
	if err != nil {
		return nil, fmt.Errorf("gagal parse gobold font: %w", err)
	}
	mediumFont, err := opentype.Parse(gomedium.TTF)
	if err != nil {
		return nil, fmt.Errorf("gagal parse gomedium font: %w", err)
	}
	regFont, err := opentype.Parse(goregular.TTF)
	if err != nil {
		return nil, fmt.Errorf("gagal parse goregular font: %w", err)
	}

	createFace := func(f *opentype.Font, size float64) (font.Face, error) {
		return opentype.NewFace(f, &opentype.FaceOptions{
			Size:    size,
			DPI:     72,
			Hinting: font.HintingFull,
		})
	}

	rf := &reportFonts{}
	var errFace error

	if rf.hospTitle, errFace = createFace(boldFont, 18); errFace != nil {
		return nil, errFace
	}
	if rf.hospSub, errFace = createFace(regFont, 11); errFace != nil {
		return nil, errFace
	}
	if rf.repTitle, errFace = createFace(boldFont, 16.5); errFace != nil {
		return nil, errFace
	}
	if rf.metaLabel, errFace = createFace(boldFont, 10.5); errFace != nil {
		return nil, errFace
	}
	if rf.metaVal, errFace = createFace(regFont, 11); errFace != nil {
		return nil, errFace
	}
	if rf.cardTitle, errFace = createFace(boldFont, 17); errFace != nil {
		return nil, errFace
	}
	if rf.cardSub, errFace = createFace(regFont, 11.5); errFace != nil {
		return nil, errFace
	}
	if rf.donutNum, errFace = createFace(boldFont, 38); errFace != nil {
		return nil, errFace
	}
	if rf.donutLabel, errFace = createFace(boldFont, 8.5); errFace != nil {
		return nil, errFace
	}
	if rf.slicePct, errFace = createFace(boldFont, 11); errFace != nil {
		return nil, errFace
	}
	if rf.legendItem, errFace = createFace(mediumFont, 13); errFace != nil {
		return nil, errFace
	}
	if rf.legendVal, errFace = createFace(mediumFont, 13); errFace != nil {
		return nil, errFace
	}
	if rf.condItem, errFace = createFace(mediumFont, 15); errFace != nil {
		return nil, errFace
	}
	if rf.condVal, errFace = createFace(mediumFont, 15); errFace != nil {
		return nil, errFace
	}

	return rf, nil
}

// generateReportPNG merender infografik grafik donat, ringkasan kartu modern, dan metadata laporan tiket insiden dan kondisi sensor ke dalam gambar PNG A4 Portrait
func (s *ReportService) generateReportPNG(stats *ReportStatisticsResponse, sensorFilter, periodeStr string, now time.Time) ([]byte, error) {
	const (
		width  = 1240
		height = 1754
	)

	fonts, err := initReportFonts()
	if err != nil {
		return nil, fmt.Errorf("gagal inisialisasi font laporan: %w", err)
	}
	defer fonts.Close()

	canvas := image.NewRGBA(image.Rect(0, 0, width, height))

	// Palet Warna Modern UI Dokumen Resmi A4 Portrait
	bgCanvas := color.RGBA{255, 255, 255, 255}   // #FFFFFF (Pure White Canvas - 100% menyatu dengan kop surat resmi)
	bgCard := color.RGBA{248, 250, 252, 255}     // #F8FAFC (Slate 50 - kartu dashboard modern beraksen lembut)
	borderCard := color.RGBA{226, 232, 240, 255} // #E2E8F0 (Slate 200 - garis bingkai rapi berwibawa)
	textPrimary := color.RGBA{15, 23, 42, 255}   // #0F172A (Slate 900)
	textSecondary := color.RGBA{51, 65, 85, 255} // #334155 (Slate 700)
	textMuted := color.RGBA{100, 116, 139, 255}  // #64748B (Slate 500)
	textLight := color.RGBA{148, 163, 184, 255}  // #94A3B8 (Slate 400)

	// 1. Latar Belakang Seluruh Kanvas
	fillRect(canvas, 0, 0, width, height, bgCanvas)

	// 2. Kop Surat Rumah Sakit Citra Husada Jember (Menggunakan Berkas Gambar Resmi kop_surat.png Sesuai Versi PDF)
	kopPath := getKopSuratImagePath()
	kopDrawn := false
	if kopPath != "" {
		if fKop, errKop := os.Open(kopPath); errKop == nil {
			defer fKop.Close()
			if imgKop, _, errDec := image.Decode(fKop); errDec == nil {
				sb := imgKop.Bounds()
				srcW := sb.Dx()
				srcH := sb.Dy()
				if srcW > 0 && srcH > 0 {
					targetW := 1120
					targetH := int(float64(targetW) * float64(srcH) / float64(srcW))
					drawScaledImage(canvas, imgKop, 60, 36, targetW, targetH)
					kopDrawn = true
				}
			}
		}
	}

	if !kopDrawn {
		drawCenteredText(canvas, "RUMAH SAKIT CITRA HUSADA JEMBER", width/2, 54, fonts.hospTitle, textPrimary)
		drawCenteredText(canvas, "Jl. Teratai No. 22 Jember | Telp. (0331) 486200 Fax. (0331) 427088", width/2, 80, fonts.hospSub, textSecondary)
		drawCenteredText(canvas, "Website : www.rscitrahusada.com  Email : rs_citrahusada@yahoo.co.id", width/2, 104, fonts.hospSub, textMuted)
		fillRect(canvas, 60, 126, width-120, 3, textPrimary)
		fillRect(canvas, 60, 131, width-120, 1, textPrimary)
	}

	// 3. Judul Laporan
	drawCenteredText(canvas, "LAPORAN TIKET INSIDEN DAN KONDISI SENSOR", width/2, 334, fonts.repTitle, textPrimary)

	// 4. Kotak Metadata Resmi Rumah Sakit (2 Baris x 2 Kolom Portait Bersih)
	metaX := 60
	metaY := 366
	metaW := 1120
	metaH := 84
	fillRoundedRect(canvas, metaX, metaY, metaW, metaH, 8, bgCard)
	strokeRoundedRect(canvas, metaX, metaY, metaW, metaH, 8, 1, borderCard)

	// Garis Pemisah Antar-Kolom & Antar-Baris
	fillRect(canvas, metaX+metaW/2, metaY+8, 1, metaH-16, borderCard)
	fillRect(canvas, metaX+12, metaY+metaH/2, metaW-24, 1, color.RGBA{241, 245, 249, 255})

	filterDisplay := strings.TrimSpace(sensorFilter)
	if filterDisplay == "" || strings.EqualFold(filterDisplay, "all") {
		filterDisplay = "Semua Sensor (10 Sensor)"
	}
	nowStr := now.Format("02/01/2006 15:04:05") + " WIB"

	var totalTickets int64
	var totalRecords int64
	if stats != nil {
		totalTickets = stats.TicketDistribution.TotalTickets
		totalRecords = stats.ConditionDistribution.TotalRecords
	}

	// Baris 1: Rentang Tanggal (Kiri) & Tanggal Cetak (Kanan)
	drawText(canvas, "Rentang Tanggal:", metaX+20, metaY+29, fonts.metaLabel, textSecondary)
	drawText(canvas, periodeStr, metaX+150, metaY+29, fonts.metaVal, textPrimary)

	drawText(canvas, "Tanggal Cetak:", metaX+metaW/2+20, metaY+29, fonts.metaLabel, textSecondary)
	drawText(canvas, nowStr, metaX+metaW/2+135, metaY+29, fonts.metaVal, textPrimary)

	// Baris 2: Filter Sensor (Kiri) & Ringkasan Data (Kanan)
	drawText(canvas, "Filter Sensor:", metaX+20, metaY+69, fonts.metaLabel, textSecondary)
	drawText(canvas, filterDisplay, metaX+150, metaY+69, fonts.metaVal, textPrimary)

	summaryStr := fmt.Sprintf("%d Tiket Insiden | %d Rekaman Kondisi", totalTickets, totalRecords)
	drawText(canvas, "Ringkasan Data:", metaX+metaW/2+20, metaY+69, fonts.metaLabel, textSecondary)
	drawText(canvas, summaryStr, metaX+metaW/2+142, metaY+69, fonts.metaVal, textPrimary)

	// 5. Dua Kartu Modern Bertingkat (Vertical Stack Portrait)
	cardX := 60
	cardW := 1120

	// =========================================================================
	// KARTU 1: DISTRIBUSI TIKET INSIDEN PER SENSOR
	// =========================================================================
	card1Y := 480
	card1H := 570
	fillRoundedRect(canvas, cardX, card1Y, cardW, card1H, 16, bgCard)
	strokeRoundedRect(canvas, cardX, card1Y, cardW, card1H, 16, 1, borderCard)

	// Header Kartu 1 (Icon Badge + Judul + Subjudul)
	drawMicrochipIcon(canvas, cardX+32, card1Y+26)
	drawText(canvas, "Distribusi Tiket Insiden per Sensor", cardX+88, card1Y+44, fonts.cardTitle, textPrimary)
	drawText(canvas, "Persentase dan jumlah tiket insiden berdasarkan rentang waktu yang dipilih.", cardX+88, card1Y+66, fonts.cardSub, textMuted)

	// Palet & Nama Kanonis Lengkap 10 Sensor (100% seragam dengan API JSON & Ekspor Excel)
	type sensorLegendDef struct {
		Code  string
		Name  string
		Color color.RGBA
	}

	canonicalSensorCardOrder := []sensorLegendDef{
		{Code: "SHU-01", Name: "Suhu Ruang Server", Color: color.RGBA{59, 130, 246, 255}},       // #3B82F6 (Blue)
		{Code: "SHU-02", Name: "Suhu Rak Server", Color: color.RGBA{16, 185, 129, 255}},        // #10B981 (Emerald)
		{Code: "HUM-01", Name: "Kelembapan Ruang Server", Color: color.RGBA{245, 158, 11, 255}}, // #F59E0B (Amber)
		{Code: "HUM-02", Name: "Kelembapan Rak Server", Color: color.RGBA{139, 92, 246, 255}},  // #8B5CF6 (Purple)
		{Code: "SMK-01", Name: "Deteksi Asap", Color: color.RGBA{239, 68, 68, 255}},            // #EF4444 (Rose)
		{Code: "DOOR-01", Name: "Pintu Ruang Server", Color: color.RGBA{6, 182, 212, 255}},     // #06B6D4 (Cyan)
		{Code: "VBR-01", Name: "Deteksi Getaran Plafon", Color: color.RGBA{249, 115, 22, 255}}, // #F97316 (Orange)
		{Code: "VBR-02", Name: "Deteksi Getaran Rak", Color: color.RGBA{236, 72, 153, 255}},    // #EC4899 (Pink)
		{Code: "LEAK-01", Name: "Deteksi Kebocoran Air", Color: color.RGBA{168, 85, 247, 255}}, // #A855F7 (Violet)
		{Code: "MOV-01", Name: "Deteksi Gerakan", Color: color.RGBA{20, 184, 166, 255}},        // #14B8A6 (Teal)
	}

	// Bangun Irisan Donat & Daftar Item Sensor Terurut Kanonis
	ticketMap := make(map[string]repository.IncidentDistributionItem)
	if stats != nil {
		for _, it := range stats.TicketDistribution.Items {
			ticketMap[it.SensorCode] = it
		}
	}

	var ticketSlices []chartSlice
	var sensorDisplayItems []chartSlice

	for _, cs := range canonicalSensorCardOrder {
		it, found := ticketMap[cs.Code]
		var count int64
		var pct float64
		if found {
			count = it.Count
			pct = it.Percentage
		}

		sl := chartSlice{
			Label:      cs.Code,
			SubLabel:   cs.Name,
			Count:      count,
			Percentage: pct,
			Color:      cs.Color,
		}
		sensorDisplayItems = append(sensorDisplayItems, sl)
		if count > 0 {
			ticketSlices = append(ticketSlices, sl)
		}
	}

	// Gambar Donat Kartu 1 di Sisi Kiri Kartu
	donut1CX := cardX + 225
	donut1CY := card1Y + 315
	drawModernDonutChart(canvas, donut1CX, donut1CY, 125, 78, ticketSlices, totalTickets, "TOTAL INSIDEN", fmt.Sprintf("%d", totalTickets), fonts)

	// Gambar Legend Bersih di Sisi Kanan Kartu 1 (10 Sensor Kanonis)
	legend1StartX := cardX + 430
	legend1StartY := card1Y + 106
	legend1RowH := 44
	legend1RightX := cardX + cardW - 48

	for i, sl := range sensorDisplayItems {
		ry := legend1StartY + i*legend1RowH
		// Titik Warna Anti-Aliased
		drawSmoothCircle(canvas, float64(legend1StartX+8), float64(ry+6), 5.5, sl.Color)
		// Nama Sensor
		drawText(canvas, sl.SubLabel, legend1StartX+28, ry+12, fonts.legendItem, textSecondary)
		// Jumlah & Persentase Rata Kanan
		valColor := textPrimary
		if sl.Count == 0 {
			valColor = textLight
		}
		valStr := fmt.Sprintf("%d (%0.0f%%)", sl.Count, sl.Percentage)
		drawRightAlignedText(canvas, valStr, legend1RightX, ry+12, fonts.legendVal, valColor)
	}

	// =========================================================================
	// KARTU 2: DISTRIBUSI KONDISI SENSOR
	// =========================================================================
	card2Y := 1078
	card2H := 540
	fillRoundedRect(canvas, cardX, card2Y, cardW, card2H, 16, bgCard)
	strokeRoundedRect(canvas, cardX, card2Y, cardW, card2H, 16, 1, borderCard)

	// Header Kartu 2 (Icon Badge + Judul + Subjudul)
	drawMicrochipIcon(canvas, cardX+32, card2Y+26)
	drawText(canvas, "Distribusi Kondisi Sensor", cardX+88, card2Y+44, fonts.cardTitle, textPrimary)
	drawText(canvas, "Persentase dan jumlah kondisi sensor berdasarkan rentang waktu yang dipilih.", cardX+88, card2Y+66, fonts.cardSub, textMuted)

	condColors := map[string]color.RGBA{
		"Normal":     {16, 185, 129, 255},  // #10B981 (Emerald)
		"Peringatan": {245, 158, 11, 255},  // #F59E0B (Amber)
		"Kritis":     {239, 68, 68, 255},   // #EF4444 (Rose)
		"Offline":    {100, 116, 139, 255}, // #64748B (Slate)
	}

	condMap := make(map[string]repository.ConditionDistributionItem)
	if stats != nil {
		for _, it := range stats.ConditionDistribution.Items {
			condMap[it.Condition] = it
		}
	}

	var condSlices []chartSlice
	var condDisplayItems []chartSlice

	for _, cName := range []string{"Normal", "Peringatan", "Kritis", "Offline"} {
		c := condColors[cName]
		it, found := condMap[cName]
		var count int64
		var pct float64
		if found {
			count = it.Count
			pct = it.Percentage
		}

		sl := chartSlice{
			Label:      cName,
			SubLabel:   "Kondisi",
			Count:      count,
			Percentage: pct,
			Color:      c,
		}
		condDisplayItems = append(condDisplayItems, sl)
		if count > 0 {
			condSlices = append(condSlices, sl)
		}
	}

	// Gambar Donat Kartu 2 di Sisi Kiri Kartu
	donut2CX := cardX + 225
	donut2CY := card2Y + 300
	drawModernDonutChart(canvas, donut2CX, donut2CY, 125, 78, condSlices, totalRecords, "TOTAL KONDISI SENSOR", fmt.Sprintf("%d", totalRecords), fonts)

	// Gambar Legend Bersih di Sisi Kanan Kartu 2
	legend2StartX := cardX + 430
	legend2StartY := card2Y + 155
	legend2RowH := 82
	legend2RightX := cardX + cardW - 48

	for i, sl := range condDisplayItems {
		ry := legend2StartY + i*legend2RowH
		// Titik Warna Anti-Aliased
		drawSmoothCircle(canvas, float64(legend2StartX+8), float64(ry+6), 6.5, sl.Color)
		// Nama Kondisi
		drawText(canvas, sl.Label, legend2StartX+30, ry+13, fonts.condItem, textPrimary)
		// Nilai Rata Kanan
		valColor := textPrimary
		if sl.Count == 0 {
			valColor = textLight
		}
		valStr := fmt.Sprintf("%d (%0.0f%%)", sl.Count, sl.Percentage)
		drawRightAlignedText(canvas, valStr, legend2RightX, ry+13, fonts.condVal, valColor)
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, canvas); err != nil {
		return nil, fmt.Errorf("gagal mengenkode gambar PNG laporan: %w", err)
	}
	return buf.Bytes(), nil
}

// drawMicrochipIcon menggambar badge kotak melengkung beserta ikon mikrocip/sensor modern
func drawMicrochipIcon(img *image.RGBA, x, y int) {
	bgBadge := color.RGBA{239, 246, 255, 255}    // #EFF6FF (Blue 50)
	borderBadge := color.RGBA{219, 234, 254, 255} // #DBEAFE (Blue 100)
	iconColor := color.RGBA{37, 99, 235, 255}     // #2563EB (Blue 600)

	fillRoundedRect(img, x, y, 42, 42, 10, bgBadge)
	strokeRoundedRect(img, x, y, 42, 42, 10, 1, borderBadge)

	// Badan Chip di Tengah
	cx := x + 21
	cy := y + 21
	fillRoundedRect(img, cx-8, cy-8, 16, 16, 3, iconColor)
	fillRect(img, cx-4, cy-4, 8, 8, bgBadge)
	fillRect(img, cx-2, cy-2, 4, 4, iconColor)

	// Pin Konektor Chip (Atas, Bawah, Kiri, Kanan)
	fillRect(img, cx-5, cy-12, 2, 4, iconColor)
	fillRect(img, cx+3, cy-12, 2, 4, iconColor)

	fillRect(img, cx-5, cy+8, 2, 4, iconColor)
	fillRect(img, cx+3, cy+8, 2, 4, iconColor)

	fillRect(img, cx-12, cy-5, 4, 2, iconColor)
	fillRect(img, cx-12, cy+3, 4, 2, iconColor)

	fillRect(img, cx+8, cy-5, 4, 2, iconColor)
	fillRect(img, cx+8, cy+3, 4, 2, iconColor)
}

// drawModernDonutChart merender grafik donat halus dengan celah antar irisan serta teks tebal di tengah
func drawModernDonutChart(img *image.RGBA, cx, cy int, outerR, innerR float64, slices []chartSlice, total int64, centerTopLabel, centerValLabel string, fonts *reportFonts) {
	type angleRange struct {
		start      float64
		end        float64
		r          uint8
		g          uint8
		b          uint8
		percentage float64
	}

	var ranges []angleRange
	if total > 0 && len(slices) > 0 {
		curr := -math.Pi / 2 // Mulai dari posisi jam 12
		gap := 0.0
		if len(slices) > 1 {
			gap = 0.04 // Celah putih 2.3 derajat antar irisan
		}

		for _, sl := range slices {
			if sl.Count <= 0 && sl.Percentage <= 0 {
				continue
			}
			_ = sl.Color.A // Pastikan seluruh field warna terbaca
			frac := sl.Percentage / 100.0
			if frac <= 0 && total > 0 {
				frac = float64(sl.Count) / float64(total)
			}
			span := frac * 2 * math.Pi
			if span > gap {
				ranges = append(ranges, angleRange{
					start:      curr + gap/2,
					end:        curr + span - gap/2,
					r:          sl.Color.R,
					g:          sl.Color.G,
					b:          sl.Color.B,
					percentage: sl.Percentage,
				})
			}
			curr += span
		}
	}

	const (
		emptyRingR = 241.0 // #F1F5F9 (Slate 100)
		emptyRingG = 245.0
		emptyRingB = 249.0
	)
	outerR2 := outerR * outerR
	innerR2 := innerR * innerR

	iOuterR := int(math.Ceil(outerR))
	offsets := [2]float64{-0.25, 0.25}

	for py := cy - iOuterR - 2; py <= cy+iOuterR+2; py++ {
		for px := cx - iOuterR - 2; px <= cx+iOuterR+2; px++ {
			if px < 0 || py < 0 || px >= img.Bounds().Max.X || py >= img.Bounds().Max.Y {
				continue
			}

			var sumR, sumG, sumB, hits float64
			for _, oy := range offsets {
				for _, ox := range offsets {
					dx := (float64(px) + ox) - float64(cx)
					dy := (float64(py) + oy) - float64(cy)
					d2 := dx*dx + dy*dy
					if d2 >= innerR2 && d2 <= outerR2 {
						if len(ranges) == 0 {
							hits++
							sumR += emptyRingR
							sumG += emptyRingG
							sumB += emptyRingB
						} else {
							ang := math.Atan2(dy, dx)
							if ang < -math.Pi/2 {
								ang += 2 * math.Pi
							}
							for _, rg := range ranges {
								if ang >= rg.start && ang <= rg.end {
									hits++
									sumR += float64(rg.r)
									sumG += float64(rg.g)
									sumB += float64(rg.b)
									break
								}
							}
						}
					}
				}
			}

			if hits > 0 {
				alpha := hits / 4.0
				bg := img.RGBAAt(px, py)
				fgR := sumR / hits
				fgG := sumG / hits
				fgB := sumB / hits
				r := uint8(fgR*alpha + float64(bg.R)*(1-alpha))
				g := uint8(fgG*alpha + float64(bg.G)*(1-alpha))
				b := uint8(fgB*alpha + float64(bg.B)*(1-alpha))
				img.SetRGBA(px, py, color.RGBA{r, g, b, 255})
			}
		}
	}

	// Lubang Donat Putih Murni Anti-Aliased
	drawSmoothCircle(img, float64(cx), float64(cy), innerR-0.5, color.RGBA{255, 255, 255, 255})

	// Label Angka Persentase di Setiap Irisan Donat (Jika Cukup Ruang)
	midR := (innerR + outerR) / 2.0
	for _, rg := range ranges {
		span := rg.end - rg.start
		// Tampilkan teks persentase hanya jika irisan cukup besar (persentase >= 5% atau span >= 0.28 rad) agar rapi
		if rg.percentage >= 5.0 || (span >= 0.28 && total > 0) {
			midAng := (rg.start + rg.end) / 2.0
			lblX := int(math.Round(float64(cx) + midR*math.Cos(midAng)))
			lblY := int(math.Round(float64(cy) + midR*math.Sin(midAng)))
			pctText := fmt.Sprintf("%0.0f%%", rg.percentage)
			if rg.percentage < 1.0 && rg.percentage > 0 {
				pctText = fmt.Sprintf("%0.1f%%", rg.percentage)
			}
			// Tentukan warna teks (putih tebal, atau slate gelap jika warna irisan sangat terang)
			lum := 0.299*float64(rg.r) + 0.587*float64(rg.g) + 0.114*float64(rg.b)
			txtColor := color.RGBA{255, 255, 255, 255}
			if lum > 190 {
				txtColor = color.RGBA{15, 23, 42, 255}
			}
			drawCenteredText(img, pctText, lblX, lblY+4, fonts.slicePct, txtColor)
		}
	}

	// Teks Angka Besar & Label di Tengah Donat
	drawCenteredText(img, centerValLabel, cx, cy+4, fonts.donutNum, color.RGBA{15, 23, 42, 255})
	drawCenteredText(img, centerTopLabel, cx, cy+26, fonts.donutLabel, color.RGBA{100, 116, 139, 255})
}

// drawSmoothCircle menggambar lingkaran anti-aliased (4x supersampling)
func drawSmoothCircle(img *image.RGBA, cx, cy, radius float64, c color.RGBA) {
	r2 := radius * radius
	iR := int(math.Ceil(radius))
	offsets := [2]float64{-0.25, 0.25}

	for py := int(cy) - iR - 1; py <= int(cy)+iR+1; py++ {
		for px := int(cx) - iR - 1; px <= int(cx)+iR+1; px++ {
			if px < 0 || py < 0 || px >= img.Bounds().Max.X || py >= img.Bounds().Max.Y {
				continue
			}
			hits := 0.0
			for _, oy := range offsets {
				for _, ox := range offsets {
					dx := (float64(px) + ox) - cx
					dy := (float64(py) + oy) - cy
					if dx*dx+dy*dy <= r2 {
						hits++
					}
				}
			}
			if hits > 0 {
				alpha := hits / 4.0
				bg := img.RGBAAt(px, py)
				r := uint8(float64(c.R)*alpha + float64(bg.R)*(1-alpha))
				g := uint8(float64(c.G)*alpha + float64(bg.G)*(1-alpha))
				b := uint8(float64(c.B)*alpha + float64(bg.B)*(1-alpha))
				a := uint8(float64(c.A)*alpha + float64(bg.A)*(1-alpha))
				img.SetRGBA(px, py, color.RGBA{r, g, b, a})
			}
		}
	}
}

// fillRoundedRect menggambar persegi panjang dengan sudut melengkung halus
func fillRoundedRect(img *image.RGBA, x, y, w, h, radius int, c color.RGBA) {
	if radius <= 0 {
		fillRect(img, x, y, w, h, c)
		return
	}
	rF := float64(radius)
	r2 := rF * rF

	for py := y; py < y+h; py++ {
		for px := x; px < x+w; px++ {
			if px < 0 || py < 0 || px >= img.Bounds().Max.X || py >= img.Bounds().Max.Y {
				continue
			}

			// Cek 4 kuadran sudut
			var cornerCX, cornerCY float64
			inCorner := false

			if px < x+radius && py < y+radius {
				cornerCX = float64(x + radius)
				cornerCY = float64(y + radius)
				inCorner = true
			} else if px >= x+w-radius && py < y+radius {
				cornerCX = float64(x + w - radius)
				cornerCY = float64(y + radius)
				inCorner = true
			} else if px < x+radius && py >= y+h-radius {
				cornerCX = float64(x + radius)
				cornerCY = float64(y + h - radius)
				inCorner = true
			} else if px >= x+w-radius && py >= y+h-radius {
				cornerCX = float64(x + w - radius)
				cornerCY = float64(y + h - radius)
				inCorner = true
			}

			if !inCorner {
				img.SetRGBA(px, py, c)
				continue
			}

			// Supersampling 2x2 untuk sudut yang halus
			hits := 0.0
			offsets := [2]float64{-0.25, 0.25}
			for _, oy := range offsets {
				for _, ox := range offsets {
					dx := (float64(px) + ox) - cornerCX
					dy := (float64(py) + oy) - cornerCY
					if dx*dx+dy*dy <= r2 {
						hits++
					}
				}
			}

			if hits > 0 {
				alpha := hits / 4.0
				bg := img.RGBAAt(px, py)
				r := uint8(float64(c.R)*alpha + float64(bg.R)*(1-alpha))
				g := uint8(float64(c.G)*alpha + float64(bg.G)*(1-alpha))
				b := uint8(float64(c.B)*alpha + float64(bg.B)*(1-alpha))
				a := uint8(float64(c.A)*alpha + float64(bg.A)*(1-alpha))
				img.SetRGBA(px, py, color.RGBA{r, g, b, a})
			}
		}
	}
}

// strokeRoundedRect menggambar garis tepi rounded rectangle
func strokeRoundedRect(img *image.RGBA, x, y, w, h, radius, thickness int, c color.RGBA) {
	if thickness <= 0 {
		return
	}
	rF := float64(radius)
	rOuter2 := rF * rF
	rInner := rF - float64(thickness)
	rInner2 := rInner * rInner
	if rInner < 0 {
		rInner2 = 0
	}

	for py := y; py < y+h; py++ {
		for px := x; px < x+w; px++ {
			if px < 0 || py < 0 || px >= img.Bounds().Max.X || py >= img.Bounds().Max.Y {
				continue
			}

			// Tepian lurus
			isBorder := false
			if (px >= x && px < x+thickness) || (px >= x+w-thickness && px < x+w) {
				if py >= y+radius && py < y+h-radius {
					isBorder = true
				}
			}
			if (py >= y && py < y+thickness) || (py >= y+h-thickness && py < y+h) {
				if px >= x+radius && px < x+w-radius {
					isBorder = true
				}
			}

			if isBorder {
				img.SetRGBA(px, py, c)
				continue
			}

			// Cek sudut
			var cornerCX, cornerCY float64
			inCorner := false

			if px < x+radius && py < y+radius {
				cornerCX = float64(x + radius)
				cornerCY = float64(y + radius)
				inCorner = true
			} else if px >= x+w-radius && py < y+radius {
				cornerCX = float64(x + w - radius)
				cornerCY = float64(y + radius)
				inCorner = true
			} else if px < x+radius && py >= y+h-radius {
				cornerCX = float64(x + radius)
				cornerCY = float64(y + h - radius)
				inCorner = true
			} else if px >= x+w-radius && py >= y+h-radius {
				cornerCX = float64(x + w - radius)
				cornerCY = float64(y + h - radius)
				inCorner = true
			}

			if inCorner {
				hits := 0.0
				offsets := [2]float64{-0.25, 0.25}
				for _, oy := range offsets {
					for _, ox := range offsets {
						dx := (float64(px) + ox) - cornerCX
						dy := (float64(py) + oy) - cornerCY
						d2 := dx*dx + dy*dy
						if d2 <= rOuter2 && d2 >= rInner2 {
							hits++
						}
					}
				}
				if hits > 0 {
					alpha := hits / 4.0
					bg := img.RGBAAt(px, py)
					r := uint8(float64(c.R)*alpha + float64(bg.R)*(1-alpha))
					g := uint8(float64(c.G)*alpha + float64(bg.G)*(1-alpha))
					b := uint8(float64(c.B)*alpha + float64(bg.B)*(1-alpha))
					a := uint8(float64(c.A)*alpha + float64(bg.A)*(1-alpha))
					img.SetRGBA(px, py, color.RGBA{r, g, b, a})
				}
			}
		}
	}
}

func fillRect(img *image.RGBA, x, y, w, h int, c color.RGBA) {
	rect := image.Rect(x, y, x+w, y+h).Intersect(img.Bounds())
	draw.Draw(img, rect, &image.Uniform{c}, image.Point{}, draw.Src)
}

// drawScaledImage menggambar gambar sumber ke area target menggunakan interpolasi bilinear halus
func drawScaledImage(dst *image.RGBA, src image.Image, dstX, dstY, dstW, dstH int) {
	sb := src.Bounds()
	srcW := sb.Dx()
	srcH := sb.Dy()
	if srcW <= 0 || srcH <= 0 || dstW <= 0 || dstH <= 0 {
		return
	}

	for y := 0; y < dstH; y++ {
		py := dstY + y
		if py < dst.Bounds().Min.Y || py >= dst.Bounds().Max.Y {
			continue
		}
		sy := sb.Min.Y + (y*srcH)/dstH
		for x := 0; x < dstW; x++ {
			px := dstX + x
			if px < dst.Bounds().Min.X || px >= dst.Bounds().Max.X {
				continue
			}
			sx := sb.Min.X + (x*srcW)/dstW
			r, g, b, a := src.At(sx, sy).RGBA()
			if a == 0 {
				continue
			}
			alpha := float64(a) / 65535.0
			bg := dst.RGBAAt(px, py)
			outR := uint8(float64(r>>8)*alpha + float64(bg.R)*(1-alpha))
			outG := uint8(float64(g>>8)*alpha + float64(bg.G)*(1-alpha))
			outB := uint8(float64(b>>8)*alpha + float64(bg.B)*(1-alpha))
			dst.SetRGBA(px, py, color.RGBA{outR, outG, outB, 255})
		}
	}
}

func drawText(img *image.RGBA, text string, x, y int, face font.Face, c color.RGBA) {
	d := &font.Drawer{
		Dst:  img,
		Src:  image.NewUniform(c),
		Face: face,
		Dot:  fixed.P(x, y),
	}
	d.DrawString(text)
}

func drawCenteredText(img *image.RGBA, text string, centerX, y int, face font.Face, c color.RGBA) {
	d := &font.Drawer{
		Dst:  img,
		Src:  image.NewUniform(c),
		Face: face,
	}
	w := d.MeasureString(text).Ceil()
	d.Dot = fixed.P(centerX-w/2, y)
	d.DrawString(text)
}

func drawRightAlignedText(img *image.RGBA, text string, rightX, y int, face font.Face, c color.RGBA) {
	d := &font.Drawer{
		Dst:  img,
		Src:  image.NewUniform(c),
		Face: face,
	}
	w := d.MeasureString(text).Ceil()
	d.Dot = fixed.P(rightX-w, y)
	d.DrawString(text)
}
