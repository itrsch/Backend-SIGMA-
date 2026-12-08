package service

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
)

var (
	ErrInvalidAccessPurpose       = errors.New("tujuan kunjungan tidak valid, pilih salah satu dari 10 opsi resmi")
	ErrNoActiveAccessFound        = errors.New("tidak ditemukan sesi akses ruang server aktif untuk pengguna ini")
	ErrPurposeAlreadyLocked       = errors.New("tujuan kunjungan sudah terkunci dan tidak dapat diubah hingga sesi selesai")
	ErrAccessSessionClosed        = errors.New("sesi akses ruang server sudah ditutup")
	ErrInvalidAccessID            = errors.New("id sesi akses tidak valid")
	ErrUserNotRegisteredHIK       = errors.New("pengguna dari mesin HIKVision tidak terdaftar di database SIGMA")
	ErrServerAccessExportXlsxOnly = errors.New("format ekspor tidak didukung, riwayat akses ruang server hanya mendukung format berkas Excel (.xlsx)")
)

// ServerAccessItemDTO merepresentasikan satu baris murni riwayat akses ruang server (GET /history)
type ServerAccessItemDTO struct {
	ID               uuid.UUID  `json:"id"`
	UserID           uuid.UUID  `json:"user_id"`
	Name             string     `json:"name"`
	Role             string     `json:"role"`
	NIK              string     `json:"nik"`
	Purpose          *string    `json:"purpose"`
	EntryTime        *time.Time `json:"entry_time"`
	ExitTime         *time.Time `json:"exit_time"`
	VerificationMode string     `json:"verification_mode"`
}

// ServerAccessActiveDTO merepresentasikan kondisi form Input Tujuan aktif (GET /active & POST /purpose)
type ServerAccessActiveDTO struct {
	ID               *uuid.UUID `json:"id"`
	UserID           uuid.UUID  `json:"user_id"`
	Name             string     `json:"name"`
	Role             string     `json:"role"`
	NIK              string     `json:"nik"`
	Purpose          *string    `json:"purpose"`
	EntryTime        *time.Time `json:"entry_time"`
	ExitTime         *time.Time `json:"exit_time"`
	ExpiresAt        *time.Time `json:"expires_at"`
	VerificationMode string     `json:"verification_mode"`
	Status           *string    `json:"status"`
	CanSubmitPurpose bool       `json:"can_submit_purpose"`
}

// ServerAccessMonitorDTO merepresentasikan sesi masuk aktif terbaru tanpa tujuan pada monitor ruang server
type ServerAccessMonitorDTO struct {
	ID               uuid.UUID  `json:"id"`
	UserID           uuid.UUID  `json:"user_id"`
	Name             string     `json:"name"`
	Role             string     `json:"role"`
	NIK              string     `json:"nik"`
	Purpose          *string    `json:"purpose"`
	EntryTime        *time.Time `json:"entry_time"`
	ExitTime         *time.Time `json:"exit_time"`
	VerificationMode string     `json:"verification_mode"`
	Status           string     `json:"status"`
	CanSubmitPurpose bool       `json:"can_submit_purpose"`
}

// ServerAccessMonitorExitDTO merepresentasikan event fingerprint keluar terbaru untuk notifikasi toast monitor
type ServerAccessMonitorExitDTO struct {
	ID       uuid.UUID  `json:"id"`
	Name     string     `json:"name"`
	ExitTime *time.Time `json:"exit_time"`
}

// ServerAccessMonitorStateDTO membungkus status sesi masuk pending dan event keluar terbaru untuk polling monitor
type ServerAccessMonitorStateDTO struct {
	Pending    *ServerAccessMonitorDTO     `json:"pending"`
	RecentExit *ServerAccessMonitorExitDTO `json:"recent_exit"`
}

type monitorExitRecord struct {
	dto        ServerAccessMonitorExitDTO
	recordedAt time.Time
}

const monitorExitTTL = 60 * time.Second

// HikvisionEventPayload mendukung format JSON universal maupun format native ISAPI AccessControllerEvent HIKVision
type HikvisionEventPayload struct {
	Name             string `json:"name"`
	FullName         string `json:"full_name"`
	NIK              string `json:"nik"`
	EmployeeNo       string `json:"employee_no"`
	EmployeeNoString string `json:"employeeNoString"`
	EventTime        string `json:"event_time"`
	DateTime         string `json:"dateTime"`
	VerificationMode string `json:"verification_mode"`
	EventType        string `json:"eventType"`

	AccessControllerEvent *struct {
		DeviceName        string `json:"deviceName"`
		MajorEventType    int    `json:"majorEventType"`
		SubEventType      int    `json:"subEventType"`
		Name              string `json:"name"`
		EmployeeNoString  string `json:"employeeNoString"`
		CardNo            string `json:"cardNo"`
		CurrentVerifyMode string `json:"currentVerifyMode"`
	} `json:"AccessControllerEvent"`
}

type ServerAccessService struct {
	repo                *repository.ServerAccessRepository
	notificationService *NotificationService
	monitorMu           sync.Mutex
	monitorClearedAfter *time.Time
	lastMonitorExit     *monitorExitRecord
}

func NewServerAccessService(repo *repository.ServerAccessRepository) *ServerAccessService {
	return &ServerAccessService{repo: repo}
}

// Pasang layanan notifikasi web pada ServerAccessService
func (s *ServerAccessService) SetNotificationService(svc *NotificationService) {
	s.notificationService = svc
}

// ReapExpiredAccessSessions menutup otomatis sesi akses ruang server yang belum fingerprint keluar lebih dari 4 jam
func (s *ServerAccessService) ReapExpiredAccessSessions() (int64, error) {
	if s == nil || s.repo == nil {
		return 0, nil
	}
	return s.repo.ReapExpiredSessions(time.Now())
}

// GetPurposeOptions mengembalikan 10 pilihan tujuan kunjungan resmi
func (s *ServerAccessService) GetPurposeOptions() []string {
	return model.ServerAccessPurposesList
}

// ValidateAndNormalizePurpose memvalidasi tujuan kunjungan terhadap 10 konstanta resmi
func (s *ServerAccessService) ValidateAndNormalizePurpose(rawPurpose string) (string, error) {
	clean := strings.TrimSpace(rawPurpose)
	if clean == "" {
		return "", ErrInvalidAccessPurpose
	}

	lower := strings.ToLower(clean)
	if canonical, ok := model.ValidServerAccessPurposes[lower]; ok {
		return canonical, nil
	}

	// Toleransi prefix "Audit Sistem" jika ada variasi spasi/tanda kurung
	if strings.HasPrefix(lower, "audit sistem") {
		return model.PurposeAuditSistem, nil
	}

	return "", ErrInvalidAccessPurpose
}

// ProcessHikvisionRawEvent memproses payload mentah (JSON / Multipart / XML) dari mesin HIKVision
func (s *ServerAccessService) ProcessHikvisionRawEvent(rawBytes []byte) (*ServerAccessItemDTO, string, error) {
	if s.repo == nil {
		return nil, "", errors.New("service belum diinisialisasi")
	}

	trimmed := strings.TrimSpace(string(rawBytes))
	if trimmed == "" {
		return nil, "", errors.New("payload event kosong")
	}

	var payload HikvisionEventPayload
	if err := json.Unmarshal([]byte(trimmed), &payload); err != nil {
		// Fallback ekstraksi jika dikirim dalam format XML EventNotificationAlert HIKVision
		payload = extractHikvisionFromTextOrXML(trimmed)
	}

	// Ekstrak identitas (Nama atau NIK/EmployeeNo)
	identifier := strings.TrimSpace(payload.NIK)
	if identifier == "" {
		identifier = strings.TrimSpace(payload.EmployeeNo)
	}
	if identifier == "" {
		identifier = strings.TrimSpace(payload.EmployeeNoString)
	}
	if identifier == "" {
		identifier = strings.TrimSpace(payload.Name)
	}
	if identifier == "" {
		identifier = strings.TrimSpace(payload.FullName)
	}

	verifyMode := strings.TrimSpace(payload.VerificationMode)

	if payload.AccessControllerEvent != nil {
		ace := payload.AccessControllerEvent
		if strings.TrimSpace(ace.Name) != "" {
			identifier = strings.TrimSpace(ace.Name)
		} else if strings.TrimSpace(ace.EmployeeNoString) != "" && identifier == "" {
			identifier = strings.TrimSpace(ace.EmployeeNoString)
		}
		if verifyMode == "" && strings.TrimSpace(ace.CurrentVerifyMode) != "" {
			verifyMode = strings.TrimSpace(ace.CurrentVerifyMode)
		}
	}

	// Jika event dari mesin HIK adalah heartbeat pintu tanpa identitas user, abaikan dengan tenang
	if identifier == "" {
		return nil, "HEARTBEAT_IGNORED", nil
	}

	// Cari user di database berdasarkan Nama
	user, err := s.repo.FindUserByNameOrNIK(identifier)
	if err != nil {
		// Jika payload memiliki EmployeeNo dan Name, dan pencarian pertama gagal, coba cari dengan Name
		fallbackName := strings.TrimSpace(payload.Name)
		if fallbackName == "" && payload.AccessControllerEvent != nil {
			fallbackName = strings.TrimSpace(payload.AccessControllerEvent.Name)
		}
		if fallbackName != "" && !strings.EqualFold(fallbackName, identifier) {
			user, err = s.repo.FindUserByNameOrNIK(fallbackName)
		}
		if err != nil {
			return nil, "", fmt.Errorf("%w: '%s'", ErrUserNotRegisteredHIK, identifier)
		}
	}

	// Parse waktu event (default ke waktu sekarang jika kosong)
	loc := time.FixedZone("WIB", 7*3600)
	eventTime := time.Now().In(loc)
	rawTimeStr := strings.TrimSpace(payload.EventTime)
	if rawTimeStr == "" {
		rawTimeStr = strings.TrimSpace(payload.DateTime)
	}
	if rawTimeStr != "" {
		if parsed, errTime := parseFlexTime(rawTimeStr, loc); errTime == nil && !parsed.IsZero() {
			eventTime = parsed
		}
	}

	if verifyMode == "" {
		verifyMode = "HIKVision"
	}

	access, actionType, err := s.repo.ProcessHikvisionEventTransaction(user, eventTime, verifyMode)
	if err != nil {
		return nil, "", err
	}
	if actionType == "EXIT" {
		s.recordMonitorExit(access, time.Now())
	}

	dto := mapServerAccessToDTO(access)
	return &dto, actionType, nil
}

// ProcessHikvisionDirectEvent memproses event autentikasi langsung dari Hikvision ISAPI Worker
func (s *ServerAccessService) ProcessHikvisionDirectEvent(identifier, fallbackName, verifyMode string, eventTime time.Time) (*ServerAccessItemDTO, string, error) {
	if s.repo == nil {
		return nil, "", errors.New("service belum diinisialisasi")
	}

	cleanID := strings.TrimSpace(identifier)
	if cleanID == "" {
		cleanID = strings.TrimSpace(fallbackName)
	}
	if cleanID == "" {
		return nil, "HEARTBEAT_IGNORED", nil
	}

	user, err := s.repo.FindUserByNameOrNIK(cleanID)
	if err != nil && fallbackName != "" && !strings.EqualFold(fallbackName, cleanID) {
		user, err = s.repo.FindUserByNameOrNIK(strings.TrimSpace(fallbackName))
	}
	if err != nil {
		return nil, "", fmt.Errorf("%w: '%s'", ErrUserNotRegisteredHIK, cleanID)
	}

	if strings.TrimSpace(verifyMode) == "" {
		verifyMode = "HIKVision"
	}

	access, actionType, err := s.repo.ProcessHikvisionEventTransaction(user, eventTime, verifyMode)
	if err != nil {
		return nil, "", err
	}
	if actionType == "EXIT" {
		s.recordMonitorExit(access, time.Now())
	}

	dto := mapServerAccessToDTO(access)
	return &dto, actionType, nil
}

// Simpan event fingerprint keluar asli agar monitor ruang server dapat menampilkan notifikasi berhasil
func (s *ServerAccessService) recordMonitorExit(access *model.ServerAccess, now time.Time) {
	if s == nil || access == nil || access.ID == uuid.Nil {
		return
	}
	name := "Pengunjung"
	if access.User != nil && strings.TrimSpace(access.User.Nama) != "" {
		name = strings.TrimSpace(access.User.Nama)
	}
	s.monitorMu.Lock()
	s.lastMonitorExit = &monitorExitRecord{
		dto: ServerAccessMonitorExitDTO{
			ID:       access.ID,
			Name:     name,
			ExitTime: toUTCTimePtr(access.ExitTime),
		},
		recordedAt: now,
	}
	s.monitorMu.Unlock()
}

// Ambil event fingerprint keluar terbaru selama masih dalam masa berlaku 60 detik
func (s *ServerAccessService) getRecentMonitorExit(now time.Time) *ServerAccessMonitorExitDTO {
	if s == nil {
		return nil
	}
	s.monitorMu.Lock()
	defer s.monitorMu.Unlock()
	if s.lastMonitorExit == nil {
		return nil
	}
	if now.Sub(s.lastMonitorExit.recordedAt) > monitorExitTTL {
		s.lastMonitorExit = nil
		return nil
	}
	cp := s.lastMonitorExit.dto
	return &cp
}

// GetActiveAccessForUser mengambil status akses aktif atau profil awal siap-input milik pengguna yang login
func (s *ServerAccessService) GetActiveAccessForUser(userID uuid.UUID) (*ServerAccessActiveDTO, error) {
	if s.repo == nil {
		return nil, nil
	}

	access, err := s.repo.GetActiveAccessByUserID(userID)
	if err == nil && access != nil {
		dto := mapServerAccessToActiveDTO(access)
		return &dto, nil
	}
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	// Belum ada sesi 'Menunggu Masuk' atau 'Sedang Berlangsung' -> kembalikan identitas otomatis user login (siap input tujuan)
	user, errUser := s.repo.FindUserByID(userID)
	if errUser != nil {
		if errors.Is(errUser, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, errUser
	}

	dto := ServerAccessActiveDTO{
		ID:               nil,
		UserID:           user.ID,
		Name:             user.Nama,
		Role:             user.Role,
		NIK:              user.NIK,
		Purpose:          nil,
		EntryTime:        nil,
		ExitTime:         nil,
		ExpiresAt:        nil,
		VerificationMode: "",
		Status:           nil,
		CanSubmitPurpose: true,
	}
	return &dto, nil
}

// SubmitAccessPurpose menyimpan tujuan kunjungan (pra-registrasi 30 menit sebelum masuk, atau 1x kelengkapan jika sudah masuk tanpa tujuan)
func (s *ServerAccessService) SubmitAccessPurpose(accessIDStr string, userID uuid.UUID, userRole string, rawPurpose string) (*ServerAccessActiveDTO, error) {
	if s.repo == nil {
		return nil, errors.New("service belum diinisialisasi")
	}

	canonicalPurpose, err := s.ValidateAndNormalizePurpose(rawPurpose)
	if err != nil {
		return nil, err
	}

	user, err := s.repo.FindUserByID(userID)
	if err != nil {
		return nil, errors.New("data pengguna tidak ditemukan")
	}

	updated, err := s.repo.SubmitPreEntryPurpose(user, canonicalPurpose, time.Now())
	if err != nil {
		if errors.Is(err, repository.ErrPurposeAlreadyLocked) {
			return nil, ErrPurposeAlreadyLocked
		}
		return nil, err
	}

	dto := mapServerAccessToActiveDTO(updated)
	return &dto, nil
}

// Ambil salinan watermark created_at terakhir setelah monitor selesai mengirim tujuan
func (s *ServerAccessService) getMonitorClearedAfter() *time.Time {
	s.monitorMu.Lock()
	defer s.monitorMu.Unlock()
	if s.monitorClearedAfter == nil {
		return nil
	}
	cp := *s.monitorClearedAfter
	return &cp
}

// Perbarui watermark agar sesi lama yang ditinggalkan sebelum submit terakhir tidak muncul kembali di monitor
func (s *ServerAccessService) advanceMonitorClearedAfter(ts time.Time) {
	if ts.IsZero() {
		return
	}
	s.monitorMu.Lock()
	defer s.monitorMu.Unlock()
	if s.monitorClearedAfter == nil || ts.After(*s.monitorClearedAfter) {
		cp := ts
		s.monitorClearedAfter = &cp
	}
}

// GetMonitorPendingAccess memuat sesi masuk terbaru tanpa tujuan serta event keluar terbaru untuk monitor ruang server
func (s *ServerAccessService) GetMonitorPendingAccess() (*ServerAccessMonitorStateDTO, error) {
	return s.getMonitorPendingAccessAt(time.Now())
}

func (s *ServerAccessService) getMonitorPendingAccessAt(now time.Time) (*ServerAccessMonitorStateDTO, error) {
	state := &ServerAccessMonitorStateDTO{
		RecentExit: s.getRecentMonitorExit(now),
	}
	if s == nil || s.repo == nil {
		return state, nil
	}

	access, err := s.repo.GetMonitorPendingAccess(now, s.getMonitorClearedAfter())
	if err != nil {
		return nil, err
	}
	if access != nil {
		dto := mapServerAccessToMonitorDTO(access)
		state.Pending = &dto
	}

	return state, nil
}

// SubmitMonitorPurpose menyimpan tujuan kunjungan tepat 1x untuk sesi akses aktif dari monitor ruang server
func (s *ServerAccessService) SubmitMonitorPurpose(accessIDStr, rawPurpose string) (*ServerAccessMonitorDTO, error) {
	return s.submitMonitorPurposeAt(accessIDStr, rawPurpose, time.Now())
}

func (s *ServerAccessService) submitMonitorPurposeAt(accessIDStr, rawPurpose string, now time.Time) (*ServerAccessMonitorDTO, error) {
	if s == nil || s.repo == nil {
		return nil, errors.New("service belum diinisialisasi")
	}

	accessID, err := uuid.Parse(strings.TrimSpace(accessIDStr))
	if err != nil || accessID == uuid.Nil {
		return nil, ErrInvalidAccessID
	}

	canonicalPurpose, err := s.ValidateAndNormalizePurpose(rawPurpose)
	if err != nil {
		return nil, err
	}

	updated, err := s.repo.SubmitMonitorAccessPurpose(accessID, canonicalPurpose, now)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNoActiveAccessFound
		}
		if errors.Is(err, repository.ErrAccessSessionClosed) {
			return nil, ErrAccessSessionClosed
		}
		if errors.Is(err, repository.ErrPurposeAlreadyLocked) {
			return nil, ErrPurposeAlreadyLocked
		}
		return nil, err
	}

	// Majukan watermark ke waktu pembuatan sesi ini agar layar kembali kosong dan tidak memunculkan sesi lama yang ditinggalkan
	watermark := updated.CreatedAt
	if watermark.IsZero() {
		watermark = now
	}
	s.advanceMonitorClearedAfter(watermark)

	dto := mapServerAccessToMonitorDTO(updated)
	return &dto, nil
}

func mapServerAccessToMonitorDTO(access *model.ServerAccess) ServerAccessMonitorDTO {
	name := "-"
	role := "-"
	nik := access.NIK

	if access.User != nil {
		if strings.TrimSpace(access.User.Nama) != "" {
			name = access.User.Nama
		}
		if strings.TrimSpace(access.User.Role) != "" {
			role = access.User.Role
		}
		if strings.TrimSpace(access.User.NIK) != "" {
			nik = access.User.NIK
		}
	}

	canSubmit := access.EntryTime != nil &&
		access.ExitTime == nil &&
		(access.Purpose == nil || strings.TrimSpace(*access.Purpose) == "")

	return ServerAccessMonitorDTO{
		ID:               access.ID,
		UserID:           access.UserID,
		Name:             name,
		Role:             role,
		NIK:              nik,
		Purpose:          access.Purpose,
		EntryTime:        access.EntryTime,
		ExitTime:         access.ExitTime,
		VerificationMode: access.VerificationMode,
		Status:           access.Status,
		CanSubmitPurpose: canSubmit,
	}
}

// GetAccessHistory mengambil daftar riwayat akses dengan paginasi untuk Super Admin
func (s *ServerAccessService) GetAccessHistory(page, limit int, search, startDateStr, endDateStr string) ([]ServerAccessItemDTO, map[string]any, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 10
	}

	if s.repo == nil {
		return []ServerAccessItemDTO{}, map[string]any{
			"current_page":  page,
			"per_page":      limit,
			"total_records": int64(0),
			"total_pages":   0,
		}, nil
	}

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

	records, total, err := s.repo.GetAccessHistoryPaged(page, limit, search, startPtr, endPtr)
	if err != nil {
		return nil, nil, err
	}

	items := make([]ServerAccessItemDTO, 0, len(records))
	for i := range records {
		items = append(items, mapServerAccessToDTO(&records[i]))
	}

	totalPages := int(math.Ceil(float64(total) / float64(limit)))
	pagination := map[string]any{
		"current_page":  page,
		"per_page":      limit,
		"total_records": total,
		"total_pages":   totalPages,
	}

	return items, pagination, nil
}

func mapServerAccessToDTO(a *model.ServerAccess) ServerAccessItemDTO {
	name := ""
	role := ""
	nik := a.NIK

	if a.User != nil {
		name = a.User.Nama
		role = a.User.Role
		if nik == "" {
			nik = a.User.NIK
		}
	}

	return ServerAccessItemDTO{
		ID:               a.ID,
		UserID:           a.UserID,
		Name:             name,
		Role:             role,
		NIK:              nik,
		Purpose:          a.Purpose,
		EntryTime:        toUTCTimePtr(a.EntryTime),
		ExitTime:         toUTCTimePtr(a.ExitTime),
		VerificationMode: a.VerificationMode,
	}
}

func mapServerAccessToActiveDTO(a *model.ServerAccess) ServerAccessActiveDTO {
	name := ""
	role := ""
	nik := a.NIK

	if a.User != nil {
		name = a.User.Nama
		role = a.User.Role
		if nik == "" {
			nik = a.User.NIK
		}
	}

	idCopy := a.ID
	var statusPtr *string
	if strings.TrimSpace(a.Status) != "" {
		st := a.Status
		statusPtr = &st
	}

	hasPurpose := a.Purpose != nil && strings.TrimSpace(*a.Purpose) != ""
	canSubmit := a.Status == model.ServerAccessStatusInProgress && a.ExitTime == nil && !hasPurpose

	return ServerAccessActiveDTO{
		ID:               &idCopy,
		UserID:           a.UserID,
		Name:             name,
		Role:             role,
		NIK:              nik,
		Purpose:          a.Purpose,
		EntryTime:        toUTCTimePtr(a.EntryTime),
		ExitTime:         toUTCTimePtr(a.ExitTime),
		ExpiresAt:        toUTCTimePtr(a.ExpiresAt),
		VerificationMode: a.VerificationMode,
		Status:           statusPtr,
		CanSubmitPurpose: canSubmit,
	}
}

func toUTCTimePtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	utc := t.UTC()
	return &utc
}

func extractHikvisionFromTextOrXML(raw string) HikvisionEventPayload {
	var p HikvisionEventPayload

	nameRe := regexp.MustCompile(`(?i)<name>([^<]+)</name>|"name"\s*:\s*"([^"]+)"`)
	if m := nameRe.FindStringSubmatch(raw); len(m) > 2 {
		if m[1] != "" {
			p.Name = strings.TrimSpace(m[1])
		} else {
			p.Name = strings.TrimSpace(m[2])
		}
	}

	empRe := regexp.MustCompile(`(?i)<employeeNoString>([^<]+)</employeeNoString>|"employeeNoString"\s*:\s*"([^"]+)"`)
	if m := empRe.FindStringSubmatch(raw); len(m) > 2 {
		if m[1] != "" {
			p.EmployeeNoString = strings.TrimSpace(m[1])
		} else {
			p.EmployeeNoString = strings.TrimSpace(m[2])
		}
	}

	dtRe := regexp.MustCompile(`(?i)<dateTime>([^<]+)</dateTime>|"dateTime"\s*:\s*"([^"]+)"`)
	if m := dtRe.FindStringSubmatch(raw); len(m) > 2 {
		if m[1] != "" {
			p.DateTime = strings.TrimSpace(m[1])
		} else {
			p.DateTime = strings.TrimSpace(m[2])
		}
	}

	return p
}

// ExportAccessHistory mengekspor laporan riwayat akses ruang server ke dalam berkas Excel (.xlsx) resmi RS Citra Husada
func (s *ServerAccessService) ExportAccessHistory(startDateStr, endDateStr, search, format string, actorID ...uuid.UUID) ([]byte, string, error) {
	cleanFormat := strings.ToLower(strings.TrimSpace(format))
	if cleanFormat == "" {
		cleanFormat = "xlsx"
	}
	if cleanFormat != "xlsx" {
		return nil, "", ErrServerAccessExportXlsxOnly
	}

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

	var records []model.ServerAccess
	if s.repo != nil {
		var err error
		records, err = s.repo.GetAllAccessHistoryForExport(search, startPtr, endPtr)
		if err != nil {
			return nil, "", err
		}
	}

	var periodeFile string
	if startPtr != nil && endPtr != nil {
		sStr := startPtr.In(loc).Format("02-01-2006")
		eStr := endPtr.In(loc).Format("02-01-2006")
		if sStr == eStr {
			periodeFile = sStr
		} else {
			periodeFile = fmt.Sprintf("%s sd %s", sStr, eStr)
		}
	} else if startPtr != nil {
		periodeFile = fmt.Sprintf("Mulai %s", startPtr.In(loc).Format("02-01-2006"))
	} else if endPtr != nil {
		periodeFile = fmt.Sprintf("Sampai %s", endPtr.In(loc).Format("02-01-2006"))
	} else {
		periodeFile = "Semua Periode"
	}

	filename := fmt.Sprintf("Riwayat Akses Server (%s).xlsx", periodeFile)
	excelBytes, err := s.generateServerAccessExcel(records, startPtr, endPtr, time.Now().In(loc))
	if err != nil {
		return nil, "", err
	}
	if s.notificationService != nil {
		s.notificationService.NotifyExportSuccess(firstActorID(actorID...), model.NotificationEventServerAccessExport, "Server Access")
	}

	return excelBytes, filename, nil
}

// generateServerAccessExcel merender lembar kerja Excel (.xlsx) sesuai persis dengan template resmi RS Citra Husada
func (s *ServerAccessService) generateServerAccessExcel(records []model.ServerAccess, startDate, endDate *time.Time, now time.Time) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()

	loc := time.FixedZone("WIB", 7*3600)
	sheetName := "Riwayat Akses"
	defaultSheet := f.GetSheetName(0)
	_ = f.SetSheetName(defaultSheet, sheetName)

	// 1. Atur Lebar Kolom Sesuai Persis Template Resmi RS Citra Husada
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

	// Styles - Times New Roman Sesuai Template Resmi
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

	headerStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "#FFFFFF", Size: 11, Family: "Times New Roman"},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#374151"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: false},
		Border: []excelize.Border{
			{Type: "left", Color: "#9CA3AF", Style: 1},
			{Type: "top", Color: "#9CA3AF", Style: 1},
			{Type: "bottom", Color: "#9CA3AF", Style: 1},
			{Type: "right", Color: "#9CA3AF", Style: 1},
		},
	})

	makeDataRowStyles := func(bgHex string) (int, int) {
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
		return cCenter, cLeft
	}
	cellCenter, cellLeft := makeDataRowStyles("")
	cellCenterOdd, cellLeftOdd := makeDataRowStyles("#F8FAFC")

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

	// 3. Judul Formulir (Baris 7: Merged A7:J7, persis template)
	_ = f.MergeCell(sheetName, "A7", "J7")
	_ = f.SetCellValue(sheetName, "A7", "FORMULIR PENCATATAN AKSES RUANG SERVER")
	_ = f.SetCellStyle(sheetName, "A7", "J7", docTitleStyle)
	_ = f.SetRowHeight(sheetName, 7, 16)
	_ = f.SetRowHeight(sheetName, 8, 10)

	// 4. Kotak Metadata Resmi RS Citra Husada (Baris 9 & 10)
	periodeDisplay := "Semua Periode"
	if startDate != nil && endDate != nil {
		sStr := startDate.In(loc).Format("02/01/2006")
		eStr := endDate.In(loc).Format("02/01/2006")
		if sStr == eStr {
			periodeDisplay = sStr
		} else {
			periodeDisplay = fmt.Sprintf("%s s/d %s", sStr, eStr)
		}
	} else if startDate != nil {
		periodeDisplay = fmt.Sprintf("Sejak %s", startDate.In(loc).Format("02/01/2006"))
	} else if endDate != nil {
		periodeDisplay = fmt.Sprintf("Sampai %s", endDate.In(loc).Format("02/01/2006"))
	}
	nowWIB := now.In(loc).Format("02/01/2006 15:04:05") + " WIB"

	_ = f.MergeCell(sheetName, "A9", "B9")
	_ = f.SetCellValue(sheetName, "A9", "Rentang Tanggal")
	_ = f.SetCellStyle(sheetName, "A9", "B9", metaLabelStyle)

	_ = f.MergeCell(sheetName, "C9", "E9")
	_ = f.SetCellValue(sheetName, "C9", ": "+periodeDisplay)
	_ = f.SetCellStyle(sheetName, "C9", "E9", metaValStyle)

	_ = f.MergeCell(sheetName, "F9", "G9")
	_ = f.SetCellValue(sheetName, "F9", "Tanggal Cetak")
	_ = f.SetCellStyle(sheetName, "F9", "G9", metaLabelStyle)

	_ = f.MergeCell(sheetName, "H9", "J9")
	_ = f.SetCellValue(sheetName, "H9", ": "+nowWIB)
	_ = f.SetCellStyle(sheetName, "H9", "J9", metaValStyle)

	_ = f.MergeCell(sheetName, "A10", "B10")
	_ = f.SetCellValue(sheetName, "A10", "Lokasi Ruangan")
	_ = f.SetCellStyle(sheetName, "A10", "B10", metaLabelStyle)

	_ = f.MergeCell(sheetName, "C10", "E10")
	_ = f.SetCellValue(sheetName, "C10", ": Ruang Server RS Citra Husada")
	_ = f.SetCellStyle(sheetName, "C10", "E10", metaValStyle)

	_ = f.MergeCell(sheetName, "F10", "G10")
	_ = f.SetCellValue(sheetName, "F10", "Jumlah Data")
	_ = f.SetCellStyle(sheetName, "F10", "G10", metaLabelStyle)

	_ = f.MergeCell(sheetName, "H10", "J10")
	_ = f.SetCellValue(sheetName, "H10", fmt.Sprintf(": %d Aktivitas Akses", len(records)))
	_ = f.SetCellStyle(sheetName, "H10", "J10", metaValStyle)

	_ = f.SetRowHeight(sheetName, 9, 20)
	_ = f.SetRowHeight(sheetName, 10, 20)
	_ = f.SetRowHeight(sheetName, 11, 10)

	// 5. Header Tabel Bertingkat (Baris 12 & 13)
	_ = f.MergeCell(sheetName, "A12", "A13")
	_ = f.SetCellValue(sheetName, "A12", "No")

	_ = f.MergeCell(sheetName, "B12", "B13")
	_ = f.SetCellValue(sheetName, "B12", "Nama")

	_ = f.MergeCell(sheetName, "C12", "C13")
	_ = f.SetCellValue(sheetName, "C12", "Role")

	_ = f.MergeCell(sheetName, "D12", "E12")
	_ = f.SetCellValue(sheetName, "D12", "IDENTITAS")
	_ = f.SetCellValue(sheetName, "D13", "JENIS IDENTITAS")
	_ = f.SetCellValue(sheetName, "E13", "NO. IDENTITAS")

	_ = f.MergeCell(sheetName, "F12", "H12")
	_ = f.SetCellValue(sheetName, "F12", "WAKTU")
	_ = f.SetCellValue(sheetName, "F13", "TANGGAL")
	_ = f.SetCellValue(sheetName, "G13", "JAM MASUK")
	_ = f.SetCellValue(sheetName, "H13", "JAM KELUAR")

	_ = f.MergeCell(sheetName, "I12", "I13")
	_ = f.SetCellValue(sheetName, "I12", "TUJUAN")

	_ = f.MergeCell(sheetName, "J12", "J13")
	_ = f.SetCellValue(sheetName, "J12", "TTD")

	_ = f.SetCellStyle(sheetName, "A12", "J13", headerStyle)
	_ = f.SetRowHeight(sheetName, 12, 18)
	_ = f.SetRowHeight(sheetName, 13, 18)

	// 6. Baris Data & Penyematan Gambar TTD (Baris 14+)
	if len(records) == 0 {
		_ = f.MergeCell(sheetName, "A14", "J14")
		_ = f.SetCellValue(sheetName, "A14", "Tidak ada data riwayat akses ruang server pada periode ini")
		_ = f.SetCellStyle(sheetName, "A14", "J14", cellCenter)
		_ = f.SetRowHeight(sheetName, 14, 28)
	} else {
		for idx, rec := range records {
			rowNum := idx + 14
			name := "-"
			role := "-"
			nik := strings.TrimSpace(rec.NIK)

			if rec.User != nil {
				if strings.TrimSpace(rec.User.Nama) != "" {
					name = strings.TrimSpace(rec.User.Nama)
				}
				if strings.TrimSpace(rec.User.Role) != "" {
					role = strings.TrimSpace(rec.User.Role)
				}
				if nik == "" {
					nik = strings.TrimSpace(rec.User.NIK)
				}
			}
			if nik == "" {
				nik = "-"
			}

			tanggalStr := "-"
			jamMasukStr := "-"
			if rec.EntryTime != nil {
				entryWIB := rec.EntryTime.In(loc)
				tanggalStr = entryWIB.Format("02/01/2006")
				jamMasukStr = entryWIB.Format("15:04") + " WIB"
			}
			jamKeluarStr := "-"
			hasExited := false

			if rec.ExitTime != nil {
				exitWIB := rec.ExitTime.In(loc)
				jamKeluarStr = exitWIB.Format("15:04") + " WIB"
				hasExited = true
			}

			purposeStr := "-"
			if rec.Purpose != nil && strings.TrimSpace(*rec.Purpose) != "" {
				purposeStr = strings.TrimSpace(*rec.Purpose)
			}

			_ = f.SetCellValue(sheetName, fmt.Sprintf("A%d", rowNum), idx+1)
			_ = f.SetCellValue(sheetName, fmt.Sprintf("B%d", rowNum), name)
			_ = f.SetCellValue(sheetName, fmt.Sprintf("C%d", rowNum), role)
			_ = f.SetCellValue(sheetName, fmt.Sprintf("D%d", rowNum), "ID Card")
			_ = f.SetCellValue(sheetName, fmt.Sprintf("E%d", rowNum), nik)
			_ = f.SetCellValue(sheetName, fmt.Sprintf("F%d", rowNum), tanggalStr)
			_ = f.SetCellValue(sheetName, fmt.Sprintf("G%d", rowNum), jamMasukStr)
			_ = f.SetCellValue(sheetName, fmt.Sprintf("H%d", rowNum), jamKeluarStr)
			_ = f.SetCellValue(sheetName, fmt.Sprintf("I%d", rowNum), purposeStr)

			rowCenterStyle, rowLeftStyle := cellCenter, cellLeft
			if idx%2 == 1 {
				rowCenterStyle, rowLeftStyle = cellCenterOdd, cellLeftOdd
			}
			_ = f.SetCellStyle(sheetName, fmt.Sprintf("A%d", rowNum), fmt.Sprintf("A%d", rowNum), rowCenterStyle)
			_ = f.SetCellStyle(sheetName, fmt.Sprintf("B%d", rowNum), fmt.Sprintf("B%d", rowNum), rowLeftStyle)
			_ = f.SetCellStyle(sheetName, fmt.Sprintf("C%d", rowNum), fmt.Sprintf("J%d", rowNum), rowCenterStyle)

			_ = f.SetRowHeight(sheetName, rowNum, 42)

			// Aturan Kritis TTD: TTD hanya diisi apabila Jam Keluar (ExitTime) sudah terisi
			if hasExited {
				sigPath := getSignatureImagePath(nik)
				if sigPath != "" {
					offsetX, offsetY := calculateSignatureCenterOffsets(sigPath, 108, 56)
					_ = f.AddPicture(sheetName, fmt.Sprintf("J%d", rowNum), sigPath, &excelize.GraphicOptions{
						AutoFit:         true,
						LockAspectRatio: true,
						ScaleX:          0.85,
						ScaleY:          0.85,
						OffsetX:         offsetX,
						OffsetY:         offsetY,
						Positioning:     "oneCell",
					})
				} else {
					_ = f.SetCellValue(sheetName, fmt.Sprintf("J%d", rowNum), "-")
				}
			} else {
				_ = f.SetCellValue(sheetName, fmt.Sprintf("J%d", rowNum), "-")
			}
		}
	}

	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return injectKopThickThinLine(buf.Bytes())
}

// injectKopThickThinLine menyisipkan garis kop surat compound thickThin (4.5 pt) persis seperti file template RS Citra Husada
func injectKopThickThinLine(xlsxBytes []byte) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(xlsxBytes), int64(len(xlsxBytes)))
	if err != nil {
		return xlsxBytes, nil
	}

	const kopLineXML = `<xdr:twoCellAnchor><xdr:from><xdr:col>0</xdr:col><xdr:colOff>0</xdr:colOff><xdr:row>5</xdr:row><xdr:rowOff>52070</xdr:rowOff></xdr:from><xdr:to><xdr:col>10</xdr:col><xdr:colOff>0</xdr:colOff><xdr:row>5</xdr:row><xdr:rowOff>52070</xdr:rowOff></xdr:to><xdr:cxnSp macro=""><xdr:nvCxnSpPr><xdr:cNvPr id="999" name="Line 2"/><xdr:cNvCxnSpPr><a:cxnSpLocks noChangeShapeType="1"/></xdr:cNvCxnSpPr></xdr:nvCxnSpPr><xdr:spPr bwMode="auto"><a:xfrm><a:off x="0" y="1042670"/><a:ext cx="13600000" cy="0"/></a:xfrm><a:prstGeom prst="line"><a:avLst/></a:prstGeom><a:noFill/><a:ln w="57150" cmpd="thickThin"><a:solidFill><a:srgbClr val="000000"/></a:solidFill><a:round/><a:headEnd/><a:tailEnd/></a:ln></xdr:spPr></xdr:cxnSp><xdr:clientData/></xdr:twoCellAnchor></xdr:wsDr>`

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

		if zf.Name == "xl/drawings/drawing1.xml" {
			strContent := string(content)
			if strings.Contains(strContent, "</xdr:wsDr>") {
				strContent = strings.Replace(strContent, "</xdr:wsDr>", kopLineXML, 1)
				content = []byte(strContent)
			}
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

// calculateSignatureCenterOffsets menghitung offset horizontal dan vertikal agar gambar TTD berada tepat di tengah sel
func calculateSignatureCenterOffsets(sigPath string, cellWidthPx, cellHeightPx int) (int, int) {
	defaultX, defaultY := 20, 5
	f, err := os.Open(sigPath)
	if err != nil {
		return defaultX, defaultY
	}
	defer f.Close()

	cfg, _, err := image.DecodeConfig(f)
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return defaultX, defaultY
	}

	scale := 0.85
	aspWidth := float64(cellWidthPx) / float64(cfg.Width)
	aspHeight := float64(cellHeightPx) / float64(cfg.Height)
	asp := aspWidth
	if aspHeight < aspWidth {
		asp = aspHeight
	}

	renderedW := int(float64(cfg.Width) * asp * scale)
	renderedH := int(float64(cfg.Height) * asp * scale)

	offsetX := (cellWidthPx - renderedW) / 2
	offsetY := (cellHeightPx - renderedH) / 2

	if offsetX < 0 {
		offsetX = 0
	}
	if offsetY < 0 {
		offsetY = 0
	}

	return offsetX, offsetY
}

func getSignatureImagePath(nik string) string {
	cleanNIK := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(nik), ".", ""), " ", "_"))
	if cleanNIK == "" || cleanNIK == "-" {
		return ""
	}
	fileName := fmt.Sprintf("ttd_%s.png", cleanNIK)
	candidates := []string{
		filepath.Join("uploads", "signatures", fileName),
		filepath.Join("Backend", "uploads", "signatures", fileName),
		filepath.Join("..", "uploads", "signatures", fileName),
		filepath.Join("..", "..", "uploads", "signatures", fileName),
		filepath.Join("c:/Projek Magang/Backend/uploads/signatures", fileName),
	}
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	return ""
}

func getAssetImagePath(fileName string) string {
	candidates := []string{
		filepath.Join("assets", "images", fileName),
		filepath.Join("Backend", "assets", "images", fileName),
		filepath.Join("..", "assets", "images", fileName),
		filepath.Join("..", "..", "assets", "images", fileName),
		filepath.Join("c:/Projek Magang/Backend/assets/images", fileName),
	}
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	return ""
}


