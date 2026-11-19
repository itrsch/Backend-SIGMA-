package service

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"strings"
	"time"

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
	ErrUnsupportedExportFormat = errors.New("format ekspor tidak didukung (laporan eksekutif hanya mendukung format png)")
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

// ExportReport mengekspor grafik laporan eksekutif beserta persentasenya ke berkas gambar .png resmi
func (s *ReportService) ExportReport(format, sensorFilter, startDateStr, endDateStr string) ([]byte, string, error) {
	fmtClean := strings.ToLower(strings.TrimSpace(format))
	if fmtClean == "" {
		fmtClean = "png" // Format default resmi untuk Report adalah PNG
	}
	if fmtClean != "png" {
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

	filename := fmt.Sprintf("Riwayat Laporan Eksekutif Insiden (%s).png", filenamePeriode)
	pngBytes, err := s.generateReportPNG(stats, sensorFilter, periodeStr, now)
	if err != nil {
		return nil, "", err
	}

	return pngBytes, filename, nil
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
	donutLabel  font.Face // 9.5pt Bold
	legendItem  font.Face // 13pt Medium
	legendVal   font.Face // 13pt Medium
	condItem    font.Face // 15pt Medium
	condVal     font.Face // 15pt Medium
	footer      font.Face // 10pt Regular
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
	if rf.footer != nil {
		_ = rf.footer.Close()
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
	if rf.donutLabel, errFace = createFace(boldFont, 9.5); errFace != nil {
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
	if rf.footer, errFace = createFace(regFont, 10); errFace != nil {
		return nil, errFace
	}

	return rf, nil
}

// generateReportPNG merender infografik grafik donat, ringkasan kartu modern, dan metadata laporan eksekutif ke dalam gambar PNG Full HD Landscape
func (s *ReportService) generateReportPNG(stats *ReportStatisticsResponse, sensorFilter, periodeStr string, now time.Time) ([]byte, error) {
	const (
		width  = 1920
		height = 1080
	)

	fonts, err := initReportFonts()
	if err != nil {
		return nil, fmt.Errorf("gagal inisialisasi font laporan: %w", err)
	}
	defer fonts.Close()

	canvas := image.NewRGBA(image.Rect(0, 0, width, height))

	// Palet Warna Modern UI Dashboard (Tailwind Slate & Emerald/Amber/Rose)
	bgCanvas := color.RGBA{248, 250, 252, 255}   // #F8FAFC (Slate 50)
	bgCard := color.RGBA{255, 255, 255, 255}     // #FFFFFF (Card Surface)
	borderCard := color.RGBA{226, 232, 240, 255} // #E2E8F0 (Slate 200)
	textPrimary := color.RGBA{15, 23, 42, 255}   // #0F172A (Slate 900)
	textSecondary := color.RGBA{51, 65, 85, 255} // #334155 (Slate 700)
	textMuted := color.RGBA{100, 116, 139, 255}  // #64748B (Slate 500)
	textLight := color.RGBA{148, 163, 184, 255}  // #94A3B8 (Slate 400)

	// 1. Latar Belakang Seluruh Kanvas
	fillRect(canvas, 0, 0, width, height, bgCanvas)

	// 2. Kop Surat Rumah Sakit Citra Husada Jember (Dual Logo & Teks Terpusat)
	logoRSPath := getAssetImagePath("logo_rs.png")
	logoKARSPath := getAssetImagePath("logo_kars.png")

	if logoRSPath != "" {
		if fRS, errRS := os.Open(logoRSPath); errRS == nil {
			defer fRS.Close()
			if imgRS, _, errDec := image.Decode(fRS); errDec == nil {
				drawScaledImage(canvas, imgRS, 210, 28, 110, 72)
			}
		}
	}

	if logoKARSPath != "" {
		if fKARS, errKARS := os.Open(logoKARSPath); errKARS == nil {
			defer fKARS.Close()
			if imgKARS, _, errDec := image.Decode(fKARS); errDec == nil {
				drawScaledImage(canvas, imgKARS, 1600, 26, 100, 75)
			}
		}
	}

	drawCenteredText(canvas, "RUMAH SAKIT CITRA HUSADA JEMBER", width/2, 48, fonts.hospTitle, textPrimary)
	drawCenteredText(canvas, "Jl. Teratai No. 22 Jember | Telp. (0331) 486200 Fax. (0331) 427088", width/2, 72, fonts.hospSub, textSecondary)
	drawCenteredText(canvas, "Website : www.rscitrahusada.com  Email : rs_citrahusada@yahoo.co.id", width/2, 94, fonts.hospSub, textMuted)

	// Garis Ganda Kop Surat (Compound Double Line)
	fillRect(canvas, 80, 114, width-160, 3, textPrimary)
	fillRect(canvas, 80, 119, width-160, 1, textPrimary)

	// 3. Judul Laporan Eksekutif
	drawCenteredText(canvas, "LAPORAN EKSEKUTIF PEMANTAUAN RUANG SERVER & DISTRIBUSI INSIDEN", width/2, 148, fonts.repTitle, textPrimary)

	// 4. Kotak Metadata Resmi Rumah Sakit
	metaX := 48
	metaY := 168
	metaW := width - 96
	metaH := 54
	fillRoundedRect(canvas, metaX, metaY, metaW, metaH, 8, bgCard)
	strokeRoundedRect(canvas, metaX, metaY, metaW, metaH, 8, 1, borderCard)

	// 4 Kolom Informasi Metadata Terpisah
	colW := metaW / 4
	for i := 1; i < 4; i++ {
		divX := metaX + i*colW
		fillRect(canvas, divX, metaY+8, 1, metaH-16, borderCard)
	}

	filterDisplay := strings.TrimSpace(sensorFilter)
	if filterDisplay == "" || strings.EqualFold(filterDisplay, "all") {
		filterDisplay = "Semua Sensor (9 Sensor)"
	}
	nowStr := now.Format("02/01/2006 15:04:05") + " WIB"

	var totalTickets int64
	var totalRecords int64
	if stats != nil {
		totalTickets = stats.TicketDistribution.TotalTickets
		totalRecords = stats.ConditionDistribution.TotalRecords
	}

	// Teks Kolom 1: Rentang Tanggal
	drawText(canvas, "Rentang Tanggal:", metaX+20, metaY+33, fonts.metaLabel, textSecondary)
	drawText(canvas, periodeStr, metaX+150, metaY+33, fonts.metaVal, textPrimary)

	// Teks Kolom 2: Filter Sensor
	drawText(canvas, "Filter Sensor:", metaX+colW+20, metaY+33, fonts.metaLabel, textSecondary)
	drawText(canvas, filterDisplay, metaX+colW+125, metaY+33, fonts.metaVal, textPrimary)

	// Teks Kolom 3: Tanggal Cetak
	drawText(canvas, "Tanggal Cetak:", metaX+2*colW+20, metaY+33, fonts.metaLabel, textSecondary)
	drawText(canvas, nowStr, metaX+2*colW+132, metaY+33, fonts.metaVal, textPrimary)

	// Teks Kolom 4: Ringkasan Data
	summaryStr := fmt.Sprintf("%d Tiket | %d Rekaman", totalTickets, totalRecords)
	drawText(canvas, "Ringkasan Data:", metaX+3*colW+20, metaY+33, fonts.metaLabel, textSecondary)
	drawText(canvas, summaryStr, metaX+3*colW+140, metaY+33, fonts.metaVal, textPrimary)

	// 5. Dua Kartu Modern Berdampingan (Side-by-Side Landscape)
	cardY := 240
	cardH := 780
	cardW := (width - 96 - 28) / 2
	card1X := 48
	card2X := card1X + cardW + 28

	// =========================================================================
	// KARTU 1: DISTRIBUSI TIKET INSIDEN PER SENSOR
	// =========================================================================
	fillRoundedRect(canvas, card1X, cardY, cardW, cardH, 16, bgCard)
	strokeRoundedRect(canvas, card1X, cardY, cardW, cardH, 16, 1, borderCard)

	// Header Kartu 1 (Icon Badge + Judul + Subjudul)
	drawMicrochipIcon(canvas, card1X+32, cardY+28)
	drawText(canvas, "Distribusi Tiket Insiden per Sensor", card1X+88, cardY+46, fonts.cardTitle, textPrimary)
	drawText(canvas, "Persentase dan jumlah tiket insiden berdasarkan sensor.", card1X+88, cardY+67, fonts.cardSub, textMuted)

	// Palet & Nama Ringkas Bersih Sesuai UI Kartu Presentasi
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
		{Code: "SMK-01", Name: "Asap", Color: color.RGBA{239, 68, 68, 255}},                    // #EF4444 (Rose)
		{Code: "DOOR-01", Name: "Pintu", Color: color.RGBA{6, 182, 212, 255}},                  // #06B6D4 (Cyan)
		{Code: "MOV-01", Name: "Gerakan", Color: color.RGBA{20, 184, 166, 255}},                // #14B8A6 (Teal)
		{Code: "VBR-01", Name: "Getaran", Color: color.RGBA{249, 115, 22, 255}},                // #F97316 (Orange)
		{Code: "LEAK-01", Name: "Kebocoran", Color: color.RGBA{168, 85, 247, 255}},             // #A855F7 (Violet)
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
	donut1CX := card1X + 215
	donut1CY := cardY + 410
	drawModernDonutChart(canvas, donut1CX, donut1CY, 130, 82, ticketSlices, totalTickets, "TOTAL INSIDEN", fmt.Sprintf("%d", totalTickets), fonts)

	// Gambar Legend Bersih di Sisi Kanan Kartu 1 (Persis Screenshot UI)
	legend1StartX := card1X + 410
	legend1StartY := cardY + 122
	legend1RowH := 66
	legend1RightX := card1X + cardW - 48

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
	fillRoundedRect(canvas, card2X, cardY, cardW, cardH, 16, bgCard)
	strokeRoundedRect(canvas, card2X, cardY, cardW, cardH, 16, 1, borderCard)

	// Header Kartu 2 (Icon Badge + Judul + Subjudul)
	drawMicrochipIcon(canvas, card2X+32, cardY+28)
	drawText(canvas, "Distribusi Kondisi Sensor", card2X+88, cardY+46, fonts.cardTitle, textPrimary)
	drawText(canvas, "Persentase dan jumlah sensor berdasarkan kondisi saat ini.", card2X+88, cardY+67, fonts.cardSub, textMuted)

	condColors := map[string]color.RGBA{
		"Normal":     {16, 185, 129, 255}, // #10B981 (Emerald)
		"Peringatan": {245, 158, 11, 255}, // #F59E0B (Amber)
		"Kritis":     {239, 68, 68, 255},  // #EF4444 (Rose)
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
	donut2CX := card2X + 215
	donut2CY := cardY + 410
	drawModernDonutChart(canvas, donut2CX, donut2CY, 130, 82, condSlices, totalRecords, "TOTAL SENSOR", fmt.Sprintf("%d", totalRecords), fonts)

	// Gambar Legend Bersih di Sisi Kanan Kartu 2
	legend2StartX := card2X + 410
	legend2StartY := cardY + 215
	legend2RowH := 88
	legend2RightX := card2X + cardW - 48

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

	// 6. Footer Sistem
	drawCenteredText(canvas, "SIGMA System • Sistem Pemantauan & Keamanan Ruang Server Terintegrasi RS Citra Husada Jember", width/2, 1055, fonts.footer, textLight)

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
		start float64
		end   float64
		r     uint8
		g     uint8
		b     uint8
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
					start: curr + gap/2,
					end:   curr + span - gap/2,
					r:     sl.Color.R,
					g:     sl.Color.G,
					b:     sl.Color.B,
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
