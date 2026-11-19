package service

import (
	"fmt"
	"strings"
	"time"

	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"
	"server-room-auth/pkg/response"

	"github.com/google/uuid"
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
		"02-01-2006 15:04:05",
		"02-01-2006 15:04",
		"02-01-2006",
		"02/01/2006",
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
