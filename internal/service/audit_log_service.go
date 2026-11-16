package service

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"
	"server-room-auth/pkg/response"

	"github.com/google/uuid"
	"github.com/jung-kurt/gofpdf"
	"github.com/ledongthuc/pdf"
	"github.com/xuri/excelize/v2"
)

type AuditLogService struct {
	repo     *repository.AuditLogRepository
	userRepo *repository.UserRepository
}

func NewAuditLogService(repo *repository.AuditLogRepository, userRepo ...*repository.UserRepository) *AuditLogService {
	var ur *repository.UserRepository
	if len(userRepo) > 0 && userRepo[0] != nil {
		ur = userRepo[0]
	} else {
		ur = repository.NewUserRepository()
	}
	return &AuditLogService{
		repo:     repo,
		userRepo: ur,
	}
}

// Representasi item audit log untuk respons API JSON
type AuditLogItem struct {
	ID        uuid.UUID  `json:"id"`
	UserID    *uuid.UUID `json:"user_id"`
	Name      string     `json:"name"`
	NIK       string     `json:"nik"`
	IPAddress string     `json:"ip_address"`
	Role      string     `json:"role"`
	LoginAt   time.Time  `json:"login_at"`
	LogoutAt  *time.Time `json:"logout_at"`
}

type AuditLogListResponse struct {
	Data       []AuditLogItem          `json:"data"`
	Pagination response.PaginationMeta `json:"pagination"`
}

// RecordLogin mencatat aktivitas login pengguna baru beserta session_jti dan menutup sesi sebelumnya secara atomik
func (s *AuditLogService) RecordLogin(userID *uuid.UUID, name, nik, role, ipAddress string, sessionJTI ...string) (*model.AuditLog, error) {
	cleanIP := strings.TrimSpace(ipAddress)
	if cleanIP == "" || cleanIP == "::1" {
		cleanIP = "127.0.0.1"
	}

	var jtiPtr *string
	if len(sessionJTI) > 0 && strings.TrimSpace(sessionJTI[0]) != "" {
		cleaned := strings.TrimSpace(sessionJTI[0])
		jtiPtr = &cleaned
	}

	loginTime := time.Now()

	newLog := &model.AuditLog{
		ID:         uuid.New(),
		UserID:     userID,
		SessionJTI: jtiPtr,
		Name:       strings.TrimSpace(name),
		NIK:        strings.TrimSpace(nik),
		Role:       strings.TrimSpace(role),
		IPAddress:  cleanIP,
		LoginAt:    loginTime,
		LogoutAt:   nil,
	}

	if s != nil && s.repo != nil {
		if userID != nil && *userID != uuid.Nil {
			// Penggantian sesi aktif secara atomik dan serial dengan database row lock
			if err := s.repo.ReplaceActiveSessionTx(*userID, newLog, loginTime); err != nil {
				return nil, fmt.Errorf("gagal memproses sesi login: %w", err)
			}
		} else {
			if err := s.repo.Create(newLog); err != nil {
				return nil, fmt.Errorf("gagal mencatat audit login: %w", err)
			}
		}
	}

	return newLog, nil
}

// RecordLogout memperbarui waktu logout untuk sesi aktif pengguna (legacy)
func (s *AuditLogService) RecordLogout(userID uuid.UUID) error {
	if s.repo == nil {
		return nil
	}
	return s.repo.UpdateLogout(userID, time.Now())
}

// RecordLogoutByJTI menutup sesi berdasarkan session_jti token JWT
func (s *AuditLogService) RecordLogoutByJTI(sessionJTI string) error {
	if s == nil || s.repo == nil || sessionJTI == "" {
		return nil
	}
	return s.repo.LogoutSessionByJTI(sessionJTI, time.Now())
}

// RecordTabPing mencatat atau memperbarui detak jantung (heartbeat) tab browser
func (s *AuditLogService) RecordTabPing(sessionJTI string, tabID uuid.UUID) error {
	if s == nil || s.repo == nil || sessionJTI == "" {
		return nil
	}
	return s.repo.UpsertTabPresence(sessionJTI, tabID, time.Now())
}

// RecordTabLeave mencatat penutupan tab tanpa langsung mematikan audit log sesi
func (s *AuditLogService) RecordTabLeave(sessionJTI string, tabID uuid.UUID) error {
	if s == nil || s.repo == nil || sessionJTI == "" {
		return nil
	}
	return s.repo.MarkTabLeave(sessionJTI, tabID, time.Now())
}

// IsSessionClosed memeriksa apakah sesi dengan session_jti sudah ditutup
func (s *AuditLogService) IsSessionClosed(sessionJTI string) (bool, error) {
	if s == nil || s.repo == nil || sessionJTI == "" {
		return false, nil
	}
	return s.repo.IsSessionClosed(sessionJTI)
}

// ReapInactivePresences menyapu dan merekonsiliasi seluruh sesi yang tab presencenya sudah tidak aktif
func (s *AuditLogService) ReapInactivePresences() (int64, error) {
	if s == nil || s.repo == nil {
		return 0, nil
	}
	return s.repo.ReapInactivePresences(time.Now())
}

// RecordActivity memperbarui waktu aktivitas terakhir sesi pengguna
func (s *AuditLogService) RecordActivity(userID uuid.UUID) error {
	if s.repo == nil {
		return nil
	}
	return s.repo.UpdateLastActivity(userID, time.Now())
}

// ReconcileHistoricalSessions merekonsiliasi seluruh sesi masa lalu yang menggantung
func (s *AuditLogService) ReconcileHistoricalSessions() (int64, error) {
	if s.repo == nil {
		return 0, nil
	}
	return s.repo.ReconcileHistoricalSessions()
}

// ReapExpiredSessions menyapu seluruh sesi yang melewati batas kedaluwarsa token JWT (24 jam)
func (s *AuditLogService) ReapExpiredSessions() (int64, error) {
	if s.repo == nil {
		return 0, nil
	}
	return s.repo.ReapExpiredSessions(24 * time.Hour)
}

// GetAuditLogs mengambil daftar audit log dengan filter pencarian, role, rentang tanggal, dan paginasi
func (s *AuditLogService) GetAuditLogs(search, role, startDate, endDate string, page, limit int) (*AuditLogListResponse, error) {
	if limit <= 0 {
		limit = 10
	}
	if page <= 0 {
		page = 1
	}

	logs, total, err := s.repo.GetAll(search, role, startDate, endDate, page, limit)
	if err != nil {
		return nil, fmt.Errorf("gagal memuat data audit log: %w", err)
	}

	totalPages := int((total + int64(limit) - 1) / int64(limit))
	if totalPages == 0 {
		totalPages = 1
	}

	items := make([]AuditLogItem, 0, len(logs))
	for _, l := range logs {
		items = append(items, AuditLogItem{
			ID:        l.ID,
			UserID:    l.UserID,
			Name:      l.Name,
			NIK:       l.NIK,
			IPAddress: l.IPAddress,
			Role:      l.Role,
			LoginAt:   l.LoginAt,
			LogoutAt:  l.LogoutAt,
		})
	}

	return &AuditLogListResponse{
		Data: items,
		Pagination: response.PaginationMeta{
			CurrentPage:  page,
			PerPage:      limit,
			TotalRecords: total,
			TotalPages:   totalPages,
		},
	}, nil
}

// ExportAuditLogs menghasilkan berkas Excel (.xlsx) atau PDF (.pdf) riwayat aktivitas pengguna
func (s *AuditLogService) ExportAuditLogs(search, role, startDate, endDate, format string) ([]byte, string, string, error) {
	// 0. Validasi format ekspor ketat di awal (fail-fast: hanya xlsx dan pdf)
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "" {
		format = "xlsx"
	}
	if format != "xlsx" && format != "pdf" {
		return nil, "", "", fmt.Errorf("format ekspor tidak didukung (%s), format yang didukung: xlsx, pdf", format)
	}

	var logs []model.AuditLog
	if s.repo != nil {
		var err error
		logs, err = s.repo.GetAllForExport(search, role, startDate, endDate)
		if err != nil {
			return nil, "", "", fmt.Errorf("gagal mengambil data audit log untuk ekspor: %w", err)
		}
	}

	loc, _ := time.LoadLocation("Asia/Jakarta")
	if loc == nil {
		loc = time.FixedZone("WIB", 7*3600)
	}

	// 1. Hitung nama berkas kanonis berstandar RS Citra Husada
	baseTitle := "Riwayat Audit Log Aktivitas Pengguna"
	if role != "" && !strings.EqualFold(role, "ALL") && !strings.EqualFold(role, "Semua Role") {
		if strings.Contains(role, ",") {
			parts := strings.Split(role, ",")
			var cleanRoles []string
			for _, p := range parts {
				if t := strings.TrimSpace(p); t != "" {
					cleanRoles = append(cleanRoles, t)
				}
			}
			baseTitle = fmt.Sprintf("Riwayat Audit Log (%s)", strings.Join(cleanRoles, ", "))
		} else {
			baseTitle = fmt.Sprintf("Riwayat Audit Log %s", strings.TrimSpace(role))
		}
	}

	formatDisplayDate := func(d string) string {
		if t, err := time.ParseInLocation("2006-01-02", d, loc); err == nil {
			return t.Format("02-01-2006")
		}
		return d
	}

	var dateSuffix string
	if startDate != "" && endDate != "" {
		if startDate == endDate {
			dateSuffix = fmt.Sprintf("(%s)", formatDisplayDate(startDate))
		} else {
			dateSuffix = fmt.Sprintf("(%s sd %s)", formatDisplayDate(startDate), formatDisplayDate(endDate))
		}
	} else if startDate != "" {
		dateSuffix = fmt.Sprintf("(mulai %s)", formatDisplayDate(startDate))
	} else if endDate != "" {
		dateSuffix = fmt.Sprintf("(sampai %s)", formatDisplayDate(endDate))
	} else {
		dateSuffix = "(Semua Periode)"
	}

	fileName := fmt.Sprintf("%s %s.%s", baseTitle, dateSuffix, format)

	if format == "pdf" {
		pdfBytes, err := s.generateExportPDF(logs, role, startDate, endDate, loc)
		if err != nil {
			return nil, "", "", err
		}
		return pdfBytes, fileName, "application/pdf", nil
	}

	excelBytes, err := s.generateExportExcel(logs, role, startDate, endDate, loc)
	if err != nil {
		return nil, "", "", err
	}
	return excelBytes, fileName, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", nil
}

// generateExportExcel merender lembar kerja Excel (.xlsx) sesuai standar visual RS Citra Husada
func (s *AuditLogService) generateExportExcel(logs []model.AuditLog, role, startDate, endDate string, loc *time.Location) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()

	sheetRingkasan := "Ringkasan"
	sheetDetail := "Riwayat Sesi"

	f.SetSheetName("Sheet1", sheetRingkasan)
	f.NewSheet(sheetDetail)

	kopImgPath := getKopSuratImagePath()

	// Styles - Times New Roman & Hospital Palette (Identik dengan Sensor History: Dark Slate #374151)
	headerStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#FFFFFF", Size: 10, Family: "Times New Roman"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#374151"}, Pattern: 1}, // Dark Slate RS
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true},
		Border: []excelize.Border{
			{Type: "left", Color: "#000000", Style: 1},
			{Type: "top", Color: "#000000", Style: 1},
			{Type: "bottom", Color: "#000000", Style: 1},
			{Type: "right", Color: "#000000", Style: 1},
		},
	})

	metaTitleStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 13, Color: "#111827", Family: "Times New Roman"},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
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
		Font:      &excelize.Font{Size: 9.5, Color: "#1F2937", Family: "Times New Roman"},
		Alignment: &excelize.Alignment{Horizontal: "left", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#000000", Style: 1},
			{Type: "top", Color: "#000000", Style: 1},
			{Type: "bottom", Color: "#000000", Style: 1},
			{Type: "right", Color: "#000000", Style: 1},
		},
	})

	cellCenter, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Size: 9.5, Color: "#1F2937", Family: "Times New Roman"},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#000000", Style: 1},
			{Type: "top", Color: "#000000", Style: 1},
			{Type: "bottom", Color: "#000000", Style: 1},
			{Type: "right", Color: "#000000", Style: 1},
		},
	})

	cellLeft, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Size: 9.5, Color: "#1F2937", Family: "Times New Roman"},
		Alignment: &excelize.Alignment{Horizontal: "left", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#000000", Style: 1},
			{Type: "top", Color: "#000000", Style: 1},
			{Type: "bottom", Color: "#000000", Style: 1},
			{Type: "right", Color: "#000000", Style: 1},
		},
	})

	cellCenterZebra, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Size: 9.5, Color: "#1F2937", Family: "Times New Roman"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#F9FAFB"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#000000", Style: 1},
			{Type: "top", Color: "#000000", Style: 1},
			{Type: "bottom", Color: "#000000", Style: 1},
			{Type: "right", Color: "#000000", Style: 1},
		},
	})

	cellLeftZebra, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Size: 9.5, Color: "#1F2937", Family: "Times New Roman"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#F9FAFB"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "left", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#000000", Style: 1},
			{Type: "top", Color: "#000000", Style: 1},
			{Type: "bottom", Color: "#000000", Style: 1},
			{Type: "right", Color: "#000000", Style: 1},
		},
	})

	totalStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 10, Color: "#111827", Family: "Times New Roman"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#E5E7EB"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: "#000000", Style: 1},
			{Type: "top", Color: "#000000", Style: 1},
			{Type: "bottom", Color: "#000000", Style: 1},
			{Type: "right", Color: "#000000", Style: 1},
		},
	})

	// Helper Metadata
	formatSlash := func(d string) string {
		if t, err := time.ParseInLocation("2006-01-02", d, loc); err == nil {
			return t.Format("02/01/2006")
		}
		return d
	}

	periodeStr := "Semua Tanggal"
	if startDate != "" && endDate != "" {
		if startDate == endDate {
			periodeStr = formatSlash(startDate)
		} else {
			periodeStr = fmt.Sprintf("%s - %s", formatSlash(startDate), formatSlash(endDate))
		}
	} else if startDate != "" {
		periodeStr = fmt.Sprintf("Mulai %s", formatSlash(startDate))
	} else if endDate != "" {
		periodeStr = fmt.Sprintf("Sampai %s", formatSlash(endDate))
	}

	roleStr := "Semua Role"
	if role != "" && !strings.EqualFold(role, "ALL") && !strings.EqualFold(role, "Semua Role") {
		roleStr = strings.TrimSpace(role)
	}

	nowWIB := time.Now().In(loc).Format("02/01/2006 15:04 WIB")

	// ==========================================
	// SHEET 1: RINGKASAN EKSEKUTIF
	// ==========================================
	if kopImgPath != "" {
		_ = f.AddPicture(sheetRingkasan, "A1", kopImgPath, &excelize.GraphicOptions{
			ScaleX: 0.72,
			ScaleY: 0.72,
		})
		for r := 1; r <= 7; r++ {
			f.SetRowHeight(sheetRingkasan, r, 20)
		}
	}
	f.SetRowHeight(sheetRingkasan, 8, 10)

	_ = f.MergeCell(sheetRingkasan, "A9", "D9")
	f.SetCellValue(sheetRingkasan, "A9", "RINGKASAN EKSEKUTIF AUDIT LOG AKTIVITAS PENGGUNA")
	f.SetCellStyle(sheetRingkasan, "A9", "D9", metaTitleStyle)
	f.SetRowHeight(sheetRingkasan, 9, 24)
	f.SetRowHeight(sheetRingkasan, 10, 8)

	// Metadata Box Sheet Ringkasan (Bersih tanpa pencarian)
	f.SetCellValue(sheetRingkasan, "A11", "Rentang Tanggal")
	f.SetCellValue(sheetRingkasan, "B11", ": "+periodeStr)
	f.SetCellValue(sheetRingkasan, "C11", "Tanggal Cetak")
	f.SetCellValue(sheetRingkasan, "D11", ": "+nowWIB)

	f.SetCellValue(sheetRingkasan, "A12", "Filter Role")
	f.SetCellValue(sheetRingkasan, "B12", ": "+roleStr)
	f.SetCellValue(sheetRingkasan, "C12", "Total Sesi")
	f.SetCellValue(sheetRingkasan, "D12", fmt.Sprintf(": %d Rekaman", len(logs)))

	f.SetCellStyle(sheetRingkasan, "A11", "A12", metaLabelStyle)
	f.SetCellStyle(sheetRingkasan, "B11", "B12", metaValStyle)
	f.SetCellStyle(sheetRingkasan, "C11", "C12", metaLabelStyle)
	f.SetCellStyle(sheetRingkasan, "D11", "D12", metaValStyle)

	f.SetRowHeight(sheetRingkasan, 11, 20)
	f.SetRowHeight(sheetRingkasan, 12, 20)
	f.SetRowHeight(sheetRingkasan, 13, 10)
	f.SetRowHeight(sheetRingkasan, 14, 8)

	// Header Tabel Ringkasan (Row 15) - Sesuai Usulan: No, Nama Pengguna, Role Pengguna, Total Sesi
	summaryHeaders := []string{"No", "Nama Pengguna", "Role Pengguna", "Total Sesi"}
	for colIdx, h := range summaryHeaders {
		cell, _ := excelize.CoordinatesToCellName(colIdx+1, 15)
		f.SetCellValue(sheetRingkasan, cell, h)
	}
	f.SetCellStyle(sheetRingkasan, "A15", "D15", headerStyle)
	f.SetRowHeight(sheetRingkasan, 15, 26)

	// Hitung sesi per pengguna dari logs yang terfilter rentang tanggal
	sessionCountMap := make(map[string]int)
	for _, l := range logs {
		key := l.NIK
		if key == "" {
			key = l.Name
		}
		sessionCountMap[key]++
	}

	type userSum struct {
		Name  string
		Role  string
		Total int
	}
	var userList []userSum

	// Ambil seluruh master user dari database agar user dengan sesi 0 tetap tercantum
	if s.userRepo != nil {
		allUsers, _, err := s.userRepo.GetAllUsers("", role, "", 0, 0)
		if err == nil && len(allUsers) > 0 {
			for _, u := range allUsers {
				key := u.NIK
				if key == "" {
					key = u.Nama
				}
				userList = append(userList, userSum{
					Name:  u.Nama,
					Role:  u.Role,
					Total: sessionCountMap[key], // bernilai 0 jika belum pernah login di rentang tanggal ini
				})
			}
		}
	}

	// Fallback jika userRepo nil atau belum ada data user di DB (misal dalam unit test)
	if len(userList) == 0 {
		seen := make(map[string]bool)
		for _, l := range logs {
			key := l.NIK
			if key == "" {
				key = l.Name
			}
			if !seen[key] {
				seen[key] = true
				userList = append(userList, userSum{
					Name:  l.Name,
					Role:  l.Role,
					Total: sessionCountMap[key],
				})
			}
		}
	}

	// Urutkan seragam berdasarkan hierarki role resmi:
	// Super Admin (1..n), IT Support, Engineering, Security, Manajemen, dst.
	rolePriority := map[string]int{
		"Super Admin":  1,
		"IT Support":   2,
		"Engineering": 3,
		"Security":    4,
		"Manajemen":   5,
		"Guest":       6,
	}

	sort.Slice(userList, func(i, j int) bool {
		pi := rolePriority[userList[i].Role]
		if pi == 0 {
			pi = 99
		}
		pj := rolePriority[userList[j].Role]
		if pj == 0 {
			pj = 99
		}
		if pi != pj {
			return pi < pj
		}
		return strings.ToLower(userList[i].Name) < strings.ToLower(userList[j].Name)
	})

	sumRowIdx := 16
	for i, u := range userList {
		cStyleC := cellCenter
		cStyleL := cellLeft
		if (i+1)%2 == 0 {
			cStyleC = cellCenterZebra
			cStyleL = cellLeftZebra
		}

		f.SetCellValue(sheetRingkasan, fmt.Sprintf("A%d", sumRowIdx), i+1)
		f.SetCellValue(sheetRingkasan, fmt.Sprintf("B%d", sumRowIdx), u.Name)
		f.SetCellValue(sheetRingkasan, fmt.Sprintf("C%d", sumRowIdx), u.Role)
		f.SetCellValue(sheetRingkasan, fmt.Sprintf("D%d", sumRowIdx), u.Total)

		f.SetCellStyle(sheetRingkasan, fmt.Sprintf("A%d", sumRowIdx), fmt.Sprintf("A%d", sumRowIdx), cStyleC)
		f.SetCellStyle(sheetRingkasan, fmt.Sprintf("B%d", sumRowIdx), fmt.Sprintf("B%d", sumRowIdx), cStyleL)
		f.SetCellStyle(sheetRingkasan, fmt.Sprintf("C%d", sumRowIdx), fmt.Sprintf("D%d", sumRowIdx), cStyleC)
		f.SetRowHeight(sheetRingkasan, sumRowIdx, 20)
		sumRowIdx++
	}

	// Baris Total Ringkasan
	_ = f.MergeCell(sheetRingkasan, fmt.Sprintf("A%d", sumRowIdx), fmt.Sprintf("C%d", sumRowIdx))
	f.SetCellValue(sheetRingkasan, fmt.Sprintf("A%d", sumRowIdx), "Total Seluruh Sesi")
	f.SetCellValue(sheetRingkasan, fmt.Sprintf("D%d", sumRowIdx), len(logs))
	f.SetCellStyle(sheetRingkasan, fmt.Sprintf("A%d", sumRowIdx), fmt.Sprintf("D%d", sumRowIdx), totalStyle)
	f.SetRowHeight(sheetRingkasan, sumRowIdx, 22)

	_ = f.SetColWidth(sheetRingkasan, "A", "A", 6)
	_ = f.SetColWidth(sheetRingkasan, "B", "B", 32)
	_ = f.SetColWidth(sheetRingkasan, "C", "C", 24)
	_ = f.SetColWidth(sheetRingkasan, "D", "D", 18)

	// ==========================================
	// SHEET 2: RIWAYAT SESI DETAIL
	// ==========================================
	if kopImgPath != "" {
		_ = f.AddPicture(sheetDetail, "A1", kopImgPath, &excelize.GraphicOptions{
			ScaleX: 0.72,
			ScaleY: 0.72,
		})
		for r := 1; r <= 7; r++ {
			f.SetRowHeight(sheetDetail, r, 20)
		}
	}
	f.SetRowHeight(sheetDetail, 8, 10)

	_ = f.MergeCell(sheetDetail, "A9", "G9")
	f.SetCellValue(sheetDetail, "A9", "RIWAYAT DETAIL AUDIT LOG AKTIVITAS SESI PENGGUNA")
	f.SetCellStyle(sheetDetail, "A9", "G9", metaTitleStyle)
	f.SetRowHeight(sheetDetail, 9, 24)
	f.SetRowHeight(sheetDetail, 10, 8)

	// Metadata Box Sheet Detail (Bersih tanpa pencarian)
	_ = f.MergeCell(sheetDetail, "A11", "B11")
	f.SetCellValue(sheetDetail, "A11", "Rentang Tanggal")
	_ = f.MergeCell(sheetDetail, "C11", "D11")
	f.SetCellValue(sheetDetail, "C11", ": "+periodeStr)
	f.SetCellValue(sheetDetail, "E11", "Tanggal Cetak")
	_ = f.MergeCell(sheetDetail, "F11", "G11")
	f.SetCellValue(sheetDetail, "F11", ": "+nowWIB)

	_ = f.MergeCell(sheetDetail, "A12", "B12")
	f.SetCellValue(sheetDetail, "A12", "Filter Role")
	_ = f.MergeCell(sheetDetail, "C12", "D12")
	f.SetCellValue(sheetDetail, "C12", ": "+roleStr)
	f.SetCellValue(sheetDetail, "E12", "Jumlah Data")
	_ = f.MergeCell(sheetDetail, "F12", "G12")
	f.SetCellValue(sheetDetail, "F12", fmt.Sprintf(": %d Rekaman Sesi", len(logs)))

	f.SetCellStyle(sheetDetail, "A11", "B12", metaLabelStyle)
	f.SetCellStyle(sheetDetail, "C11", "D12", metaValStyle)
	f.SetCellStyle(sheetDetail, "E11", "E12", metaLabelStyle)
	f.SetCellStyle(sheetDetail, "F11", "G12", metaValStyle)

	f.SetRowHeight(sheetDetail, 11, 20)
	f.SetRowHeight(sheetDetail, 12, 20)
	f.SetRowHeight(sheetDetail, 13, 10)
	f.SetRowHeight(sheetDetail, 14, 8)

	// Header Kolom Tabel Detail (Row 15) - SAMA PERSIS 100% DENGAN PDF (7 Kolom)
	detailHeaders := []string{"No", "Nama Pengguna", "NIK", "IP Address", "Role", "Waktu Login", "Waktu Logout"}
	for colIdx, h := range detailHeaders {
		cell, _ := excelize.CoordinatesToCellName(colIdx+1, 15)
		f.SetCellValue(sheetDetail, cell, h)
	}
	f.SetCellStyle(sheetDetail, "A15", "G15", headerStyle)
	f.SetRowHeight(sheetDetail, 15, 26)

	// Baris Data Riwayat Sesi (Row 16+) - Format sama persis dengan PDF
	for idx, log := range logs {
		r := idx + 16
		loginWIB := log.LoginAt.In(loc).Format("02/01/2006 15:04:05")
		logoutWIB := "-"
		if log.LogoutAt != nil {
			logoutWIB = log.LogoutAt.In(loc).Format("02/01/2006 15:04:05")
		}

		cStyleCenter := cellCenter
		cStyleLeft := cellLeft
		if idx%2 == 1 {
			cStyleCenter = cellCenterZebra
			cStyleLeft = cellLeftZebra
		}

		f.SetCellValue(sheetDetail, fmt.Sprintf("A%d", r), idx+1)
		f.SetCellValue(sheetDetail, fmt.Sprintf("B%d", r), log.Name)
		f.SetCellValue(sheetDetail, fmt.Sprintf("C%d", r), log.NIK)
		f.SetCellValue(sheetDetail, fmt.Sprintf("D%d", r), log.IPAddress)
		f.SetCellValue(sheetDetail, fmt.Sprintf("E%d", r), log.Role)
		f.SetCellValue(sheetDetail, fmt.Sprintf("F%d", r), loginWIB)
		f.SetCellValue(sheetDetail, fmt.Sprintf("G%d", r), logoutWIB)

		f.SetCellStyle(sheetDetail, fmt.Sprintf("A%d", r), fmt.Sprintf("A%d", r), cStyleCenter)
		f.SetCellStyle(sheetDetail, fmt.Sprintf("B%d", r), fmt.Sprintf("B%d", r), cStyleLeft)
		f.SetCellStyle(sheetDetail, fmt.Sprintf("C%d", r), fmt.Sprintf("G%d", r), cStyleCenter)
		f.SetRowHeight(sheetDetail, r, 20)
	}

	// Atur lebar kolom Sheet Detail
	_ = f.SetColWidth(sheetDetail, "A", "A", 6)
	_ = f.SetColWidth(sheetDetail, "B", "B", 32)
	_ = f.SetColWidth(sheetDetail, "C", "C", 20)
	_ = f.SetColWidth(sheetDetail, "D", "D", 22)
	_ = f.SetColWidth(sheetDetail, "E", "E", 24)
	_ = f.SetColWidth(sheetDetail, "F", "F", 22)
	_ = f.SetColWidth(sheetDetail, "G", "G", 22)

	_ = f.SetPanes(sheetDetail, &excelize.Panes{
		Freeze:      true,
		Split:       false,
		XSplit:      0,
		YSplit:      15,
		TopLeftCell: "A16",
		ActivePane:  "bottomLeft",
	})

	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, fmt.Errorf("gagal membuat buffer excel: %w", err)
	}

	return buf.Bytes(), nil
}

// generateExportPDF merender dokumen PDF laporan audit log sesuai standar Rumah Sakit Citra Husada
func (s *AuditLogService) generateExportPDF(logs []model.AuditLog, role, startDate, endDate string, loc *time.Location) ([]byte, error) {
	pdf := gofpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(12, 12, 12)
	pdf.SetAutoPageBreak(true, 18)

	tr := pdf.UnicodeTranslatorFromDescriptor("")

	pdf.SetFooterFunc(func() {
		pdf.SetY(-14)
		pdf.SetFont("Times", "I", 9)
		pdf.SetTextColor(107, 114, 128)
		pdf.CellFormat(186, 8, fmt.Sprintf("Halaman %d/{nb}", pdf.PageNo()), "", 0, "R", false, 0, "")
	})
	pdf.AliasNbPages("{nb}")
	pdf.AddPage()

	// 1. Kop Surat
	kopImgPath := getKopSuratImagePath()
	if kopImgPath != "" {
		pdf.ImageOptions(kopImgPath, 12, 10, 186, 0, false, gofpdf.ImageOptions{ImageType: "PNG", ReadDpi: true}, 0, "")
		pdf.SetY(52)
	} else {
		pdf.SetY(12)
		pdf.SetFont("Times", "B", 14)
		pdf.SetTextColor(0, 0, 0)
		pdf.CellFormat(186, 6, tr("RUMAH SAKIT CITRA HUSADA JEMBER"), "", 1, "C", false, 0, "")
		pdf.SetFont("Times", "", 9.5)
		pdf.CellFormat(186, 5, tr("Jl. Teratai No. 22 Jember"), "", 1, "C", false, 0, "")
		pdf.CellFormat(186, 5, tr("Telp. (0331) 486200 Fax. (0331) 427088"), "", 1, "C", false, 0, "")
		pdf.CellFormat(186, 5, tr("Website : www.rscitrahusada.com  Email : rs_citrahusada@yahoo.co.id"), "", 1, "C", false, 0, "")
		pdf.SetDrawColor(0, 0, 0)
		pdf.SetLineWidth(0.8)
		pdf.Line(12, 34, 198, 34)
		pdf.SetLineWidth(0.3)
		pdf.Line(12, 35.2, 198, 35.2)
		pdf.SetY(38)
	}

	// 2. Judul Dokumen
	pdf.SetFont("Times", "B", 13)
	pdf.SetTextColor(31, 41, 55)
	pdf.CellFormat(186, 7, tr("LAPORAN AUDIT LOG AKTIVITAS SESI PENGGUNA"), "", 1, "C", false, 0, "")
	pdf.Ln(2)

	// 3. Metadata Periode & Waktu Ekspor
	formatSlash := func(d string) string {
		if t, err := time.ParseInLocation("2006-01-02", d, loc); err == nil {
			return t.Format("02/01/2006")
		}
		return d
	}

	periodeStr := "Semua Tanggal"
	if startDate != "" && endDate != "" {
		if startDate == endDate {
			periodeStr = formatSlash(startDate)
		} else {
			periodeStr = fmt.Sprintf("%s - %s", formatSlash(startDate), formatSlash(endDate))
		}
	} else if startDate != "" {
		periodeStr = fmt.Sprintf("Mulai %s", formatSlash(startDate))
	} else if endDate != "" {
		periodeStr = fmt.Sprintf("Sampai %s", formatSlash(endDate))
	}

	roleStr := "Semua Role"
	if role != "" && !strings.EqualFold(role, "ALL") && !strings.EqualFold(role, "Semua Role") {
		roleStr = role
	}

	pdf.SetFont("Times", "", 9)
	pdf.SetTextColor(55, 65, 81)
	pdf.CellFormat(36, 5, "Rentang Tanggal", "", 0, "L", false, 0, "")
	pdf.CellFormat(66, 5, ": "+periodeStr, "", 0, "L", false, 0, "")
	pdf.CellFormat(36, 5, "Tanggal Cetak", "", 0, "L", false, 0, "")
	pdf.CellFormat(48, 5, ": "+time.Now().In(loc).Format("02/01/2006 15:04")+" WIB", "", 1, "L", false, 0, "")

	pdf.CellFormat(36, 5, "Filter Role", "", 0, "L", false, 0, "")
	pdf.CellFormat(66, 5, ": "+roleStr, "", 0, "L", false, 0, "")
	pdf.CellFormat(36, 5, "Jumlah Data", "", 0, "L", false, 0, "")
	pdf.CellFormat(48, 5, fmt.Sprintf(": %d Rekaman Sesi", len(logs)), "", 1, "L", false, 0, "")
	pdf.Ln(4)

	// 4. Header Tabel: Total 186mm (10 + 42 + 25 + 25 + 28 + 28 + 28) - SAMA PERSIS 100% DENGAN EXCEL (7 Kolom)
	printHeader := func() {
		pdf.SetFont("Times", "B", 8.5)
		pdf.SetFillColor(55, 65, 81) // Dark Slate / Charcoal #374151 (Identik dengan Sensor History)
		pdf.SetTextColor(255, 255, 255)
		pdf.SetDrawColor(156, 163, 175) // #9CA3AF

		pdf.CellFormat(10, 7, "No", "1", 0, "C", true, 0, "")
		pdf.CellFormat(42, 7, "Nama Pengguna", "1", 0, "C", true, 0, "")
		pdf.CellFormat(25, 7, "NIK", "1", 0, "C", true, 0, "")
		pdf.CellFormat(25, 7, "IP Address", "1", 0, "C", true, 0, "")
		pdf.CellFormat(28, 7, "Role", "1", 0, "C", true, 0, "")
		pdf.CellFormat(28, 7, "Waktu Login", "1", 0, "C", true, 0, "")
		pdf.CellFormat(28, 7, "Waktu Logout", "1", 1, "C", true, 0, "")
	}

	printHeader()

	// 5. Data Rows
	pdf.SetFont("Times", "", 8)
	pdf.SetTextColor(55, 65, 81)
	pdf.SetDrawColor(156, 163, 175)

	for i, l := range logs {
		if pdf.GetY() > 268 {
			pdf.AddPage()
			printHeader()
			pdf.SetFont("Times", "", 8)
			pdf.SetDrawColor(156, 163, 175)
		}

		loginStr := l.LoginAt.In(loc).Format("02/01/2006 15:04:05")
		logoutStr := "-"
		if l.LogoutAt != nil {
			logoutStr = l.LogoutAt.In(loc).Format("02/01/2006 15:04:05")
		}

		if i%2 == 1 {
			pdf.SetFillColor(249, 250, 251) // Zebra striping halus
		} else {
			pdf.SetFillColor(255, 255, 255)
		}

		pdf.SetTextColor(55, 65, 81)
		pdf.SetDrawColor(156, 163, 175)
		pdf.CellFormat(10, 6, strconv.Itoa(i+1), "1", 0, "C", true, 0, "")
		pdf.CellFormat(42, 6, tr(l.Name), "1", 0, "L", true, 0, "")
		pdf.CellFormat(25, 6, l.NIK, "1", 0, "C", true, 0, "")
		pdf.CellFormat(25, 6, l.IPAddress, "1", 0, "C", true, 0, "")
		pdf.CellFormat(28, 6, l.Role, "1", 0, "C", true, 0, "")
		pdf.CellFormat(28, 6, loginStr, "1", 0, "C", true, 0, "")
		pdf.CellFormat(28, 6, logoutStr, "1", 1, "C", true, 0, "")
	}

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, fmt.Errorf("gagal render pdf audit log: %w", err)
	}

	return buf.Bytes(), nil
}

// AuditLogImportResult merangkum hasil impor riwayat audit log
type AuditLogImportResult struct {
	TotalRecords    int `json:"total_records"`
	ImportedRecords int `json:"imported_records"`
	SkippedRecords  int `json:"skipped_records"`
	FailedRecords   int `json:"failed_records"`
}

// ImportAuditLogs membaca berkas Excel (.xlsx) atau PDF (.pdf) untuk menyimpan riwayat audit log dengan deduplikasi data
func (s *AuditLogService) ImportAuditLogs(fileBytes []byte, filename string) (*AuditLogImportResult, error) {
	if len(fileBytes) == 0 {
		return nil, errors.New("berkas kosong")
	}

	ext := strings.ToLower(filepath.Ext(filename))
	if ext != ".xlsx" && ext != ".pdf" {
		return nil, fmt.Errorf("format berkas tidak didukung (%s). Format yang didukung: .xlsx, .pdf", ext)
	}

	if ext == ".pdf" {
		return s.importPDF(fileBytes)
	}

	return s.importExcel(fileBytes)
}

func (s *AuditLogService) importExcel(fileBytes []byte) (*AuditLogImportResult, error) {
	f, err := excelize.OpenReader(bytes.NewReader(fileBytes))
	if err != nil {
		return nil, fmt.Errorf("gagal membaca format excel: %w", err)
	}
	defer f.Close()

	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, errors.New("tidak ada sheet pada berkas excel")
	}

	var dataRows [][]string
	for _, sheet := range sheets {
		r, err := f.GetRows(sheet)
		if err != nil || len(r) < 2 {
			continue
		}
		// Cek apakah sheet ini memuat header nama dan login
		for _, row := range r {
			hasName := false
			hasLogin := false
			for _, cell := range row {
				c := strings.ToLower(strings.TrimSpace(cell))
				if strings.Contains(c, "nama") || strings.Contains(c, "name") {
					hasName = true
				}
				if strings.Contains(c, "login") {
					hasLogin = true
				}
			}
			if hasName && hasLogin {
				dataRows = r
				break
			}
		}
		if len(dataRows) > 0 {
			break
		}
	}

	if len(dataRows) == 0 {
		var err error
		dataRows, err = f.GetRows(sheets[0])
		if err != nil || len(dataRows) < 2 {
			return nil, errors.New("berkas excel tidak memiliki baris data")
		}
	}
	rows := dataRows

	// Cari header baris
	headerRow := -1
	colMap := make(map[string]int)

	for rIdx, row := range rows {
		rowMap := make(map[string]int)
		for cIdx, val := range row {
			clean := strings.ToLower(strings.TrimSpace(val))
			switch {
			case strings.Contains(clean, "nama") || strings.Contains(clean, "name"):
				rowMap["name"] = cIdx
			case strings.Contains(clean, "nik"):
				rowMap["nik"] = cIdx
			case strings.Contains(clean, "ip"):
				rowMap["ip_address"] = cIdx
			case strings.Contains(clean, "role"):
				rowMap["role"] = cIdx
			case strings.Contains(clean, "login"):
				if !strings.Contains(clean, "utc") || rowMap["login_at"] == 0 {
					rowMap["login_at"] = cIdx
				}
			case strings.Contains(clean, "logout"):
				rowMap["logout_at"] = cIdx
			}
		}

		if _, hasName := rowMap["name"]; hasName {
			if _, hasLogin := rowMap["login_at"]; hasLogin {
				headerRow = rIdx
				colMap = rowMap
				break
			}
		}
	}

	if headerRow == -1 {
		return nil, errors.New("header kolom tidak dikenali (wajib memiliki kolom Nama dan Waktu Login)")
	}

	loc, _ := time.LoadLocation("Asia/Jakarta")
	if loc == nil {
		loc = time.FixedZone("WIB", 7*3600)
	}

	var validLogs []model.AuditLog
	failedCount := 0
	skippedCount := 0
	batchSeen := make(map[string]bool)

	for rIdx := headerRow + 1; rIdx < len(rows); rIdx++ {
		row := rows[rIdx]
		if len(row) == 0 {
			continue
		}

		getName := func(key string) string {
			if idx, ok := colMap[key]; ok && idx < len(row) {
				return strings.TrimSpace(row[idx])
			}
			return ""
		}

		name := getName("name")
		nik := getName("nik")
		ip := getName("ip_address")
		role := getName("role")
		loginStr := getName("login_at")
		logoutStr := getName("logout_at")

		if name == "" || loginStr == "" {
			failedCount++
			continue
		}

		if ip == "" {
			ip = "127.0.0.1"
		}
		if role == "" {
			role = "IT Support"
		}

		loginTime, err := parseFlexTime(loginStr, loc)
		if err != nil {
			failedCount++
			continue
		}

		// Lacak dan cegah duplikasi di dalam batch berkas yang sama
		keyID := strings.TrimSpace(nik)
		if keyID == "" {
			keyID = strings.ToLower(strings.TrimSpace(name))
		}
		var timeKey string
		if loginTime.Second() == 0 && loginTime.Nanosecond() == 0 {
			timeKey = loginTime.Format("200601021504")
		} else {
			timeKey = loginTime.Format("20060102150405")
		}
		batchKey := fmt.Sprintf("%s_%s", keyID, timeKey)
		if batchSeen[batchKey] {
			skippedCount++
			continue
		}
		batchSeen[batchKey] = true

		// Cek apakah data sudah ada di database (deduplikasi data yang sudah pernah tersimpan)
		if s.repo != nil {
			exists, err := s.repo.CheckAuditLogExists(nik, name, loginTime)
			if err == nil && exists {
				skippedCount++
				continue
			}
		}

		var logoutTime *time.Time
		if logoutStr != "" && logoutStr != "-" {
			if t, err := parseFlexTime(logoutStr, loc); err == nil {
				logoutTime = &t
			}
		}

		var userID *uuid.UUID
		if nik != "" && s.userRepo != nil {
			if u, err := s.userRepo.FindByNIK(nik); err == nil && u != nil {
				userID = &u.ID
			}
		}

		validLogs = append(validLogs, model.AuditLog{
			ID:        uuid.New(),
			UserID:    userID,
			Name:      name,
			NIK:       nik,
			Role:      role,
			IPAddress: ip,
			LoginAt:   loginTime,
			LogoutAt:  logoutTime,
		})
	}

	if s.repo != nil && len(validLogs) > 0 {
		if err := s.repo.BatchInsert(validLogs); err != nil {
			return nil, fmt.Errorf("gagal menyimpan data impor ke database: %w", err)
		}
	}

	return &AuditLogImportResult{
		TotalRecords:    len(validLogs) + skippedCount + failedCount,
		ImportedRecords: len(validLogs),
		SkippedRecords:  skippedCount,
		FailedRecords:   failedCount,
	}, nil
}

func (s *AuditLogService) importPDF(fileBytes []byte) (*AuditLogImportResult, error) {
	reader, err := pdf.NewReader(bytes.NewReader(fileBytes), int64(len(fileBytes)))
	if err != nil {
		return nil, fmt.Errorf("gagal membaca format pdf: %w", err)
	}

	totalPage := reader.NumPage()
	if totalPage == 0 {
		return nil, errors.New("berkas pdf tidak memiliki halaman")
	}

	loc, _ := time.LoadLocation("Asia/Jakarta")
	if loc == nil {
		loc = time.FixedZone("WIB", 7*3600)
	}

	// Regex mendeteksi baris data audit log dari teks PDF:
	// Format: [No] [Nama] [NIK] [IP Address] [Role] [Waktu Login] [Waktu Logout]
	auditRowRegex := regexp.MustCompile(`(?:\b|\s+)(\d+)\s+([A-Za-z\s\.,']+?)\s+([A-Za-z0-9\.\-]+)\s+((?:\d{1,3}\.){3}\d{1,3}|[a-fA-F0-9\.:]+)\s+(Super Admin|IT Support|Engineering|Security|Manajemen|Guest)\s+(\d{2}/\d{2}/\d{4}\s+\d{2}:\d{2}(?::\d{2})?)\s+(\d{2}/\d{2}/\d{4}\s+\d{2}:\d{2}(?::\d{2})?|-)(?:\s+|\b)`)

	var validLogs []model.AuditLog
	failedCount := 0
	skippedCount := 0
	batchSeen := make(map[string]bool)

	for pageIdx := 1; pageIdx <= totalPage; pageIdx++ {
		p := reader.Page(pageIdx)
		if p.V.IsNull() || p.V.Key("Contents").Kind() == pdf.Null {
			continue
		}

		rows, err := p.GetTextByRow()
		if err != nil {
			continue
		}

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

		matches := auditRowRegex.FindAllStringSubmatch(pageText, -1)
		for _, match := range matches {
			name := strings.TrimSpace(match[2])
			nik := strings.TrimSpace(match[3])
			ip := strings.TrimSpace(match[4])
			role := strings.TrimSpace(match[5])
			loginStr := strings.TrimSpace(match[6])
			logoutStr := strings.TrimSpace(match[7])

			loginTime, err := parseFlexTime(loginStr, loc)
			if err != nil {
				failedCount++
				continue
			}

			// Lacak dan cegah duplikasi di dalam batch berkas yang sama
			keyID := strings.TrimSpace(nik)
			if keyID == "" {
				keyID = strings.ToLower(strings.TrimSpace(name))
			}
			var timeKey string
			if loginTime.Second() == 0 && loginTime.Nanosecond() == 0 {
				timeKey = loginTime.Format("200601021504")
			} else {
				timeKey = loginTime.Format("20060102150405")
			}
			batchKey := fmt.Sprintf("%s_%s", keyID, timeKey)
			if batchSeen[batchKey] {
				skippedCount++
				continue
			}
			batchSeen[batchKey] = true

			// Cek apakah data sudah ada di database (deduplikasi data historis)
			if s.repo != nil {
				exists, err := s.repo.CheckAuditLogExists(nik, name, loginTime)
				if err == nil && exists {
					skippedCount++
					continue
				}
			}

			var logoutTime *time.Time
			if logoutStr != "" && logoutStr != "-" {
				if t, err := parseFlexTime(logoutStr, loc); err == nil {
					logoutTime = &t
				}
			}

			var userID *uuid.UUID
			if nik != "" && s.userRepo != nil {
				if u, err := s.userRepo.FindByNIK(nik); err == nil && u != nil {
					userID = &u.ID
				}
			}

			validLogs = append(validLogs, model.AuditLog{
				ID:        uuid.New(),
				UserID:    userID,
				Name:      name,
				NIK:       nik,
				Role:      role,
				IPAddress: ip,
				LoginAt:   loginTime,
				LogoutAt:  logoutTime,
			})
		}
	}

	if s.repo != nil && len(validLogs) > 0 {
		if err := s.repo.BatchInsert(validLogs); err != nil {
			return nil, fmt.Errorf("gagal menyimpan data impor pdf ke database: %w", err)
		}
	}

	return &AuditLogImportResult{
		TotalRecords:    len(validLogs) + skippedCount + failedCount,
		ImportedRecords: len(validLogs),
		SkippedRecords:  skippedCount,
		FailedRecords:   failedCount,
	}, nil
}

// parseFlexTime memparsing format tanggal yang umum digunakan
func parseFlexTime(str string, loc *time.Location) (time.Time, error) {
	clean := strings.TrimSpace(str)
	clean = strings.TrimSuffix(clean, " WIB")
	clean = strings.TrimSuffix(clean, " WITA")
	clean = strings.TrimSuffix(clean, " WIT")

	formats := []string{
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"02 Jan 2006, 15:04:05",
		"02 Jan 2006, 15:04",
		"02/01/2006 15:04:05",
		"02/01/2006 15:04",
		"2006-01-02T15:04:05",
		"2006-01-02",
	}

	for _, layout := range formats {
		if t, err := time.ParseInLocation(layout, clean, loc); err == nil {
			return t, nil
		}
	}

	return time.Time{}, fmt.Errorf("format waktu tidak dikenali: %s", str)
}
