package service

import (
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"

	"github.com/google/uuid"
)

var (
	ErrInvalidNotificationCategory = errors.New("kategori notifikasi tidak valid (gunakan all, ticket, atau general)")
	ErrNotificationNotFound        = errors.New("notifikasi tidak ditemukan atau sudah melewati batas retensi")
)

type NotificationSummaryDTO struct {
	TotalAll           int64 `json:"total_all"`
	TotalTicket        int64 `json:"total_ticket"`
	TotalGeneral       int64 `json:"total_general"`
	UnreadCount        int64 `json:"unread_count"`
	UnreadTicketCount  int64 `json:"unread_ticket_count"`
	UnreadGeneralCount int64 `json:"unread_general_count"`
}

type NotificationUnreadSummaryDTO struct {
	UnreadCount        int64 `json:"unread_count"`
	UnreadTicketCount  int64 `json:"unread_ticket_count"`
	UnreadGeneralCount int64 `json:"unread_general_count"`
}

type NotificationItemDTO struct {
	ID           uuid.UUID  `json:"id"`
	Category     string     `json:"category"`
	EventType    string     `json:"event_type"`
	Title        string     `json:"title"`
	Status       *string    `json:"status"`
	Description  string     `json:"description"`
	SensorCode   *string    `json:"sensor_code"`
	TicketNumber *string    `json:"ticket_number"`
	ReferenceID  *uuid.UUID `json:"reference_id"`
	IsRead       bool       `json:"is_read"`
	ReadAt       *time.Time `json:"read_at"`
	CreatedAt    time.Time  `json:"created_at"`
}

type NotificationListData struct {
	Summary NotificationSummaryDTO `json:"summary"`
	Items   []NotificationItemDTO  `json:"items"`
}

type MarkReadResultDTO struct {
	ID          uuid.UUID `json:"id"`
	IsRead      bool      `json:"is_read"`
	ReadAt      time.Time `json:"read_at"`
	UnreadCount int64     `json:"unread_count"`
}

type MarkAllReadResultDTO struct {
	MarkedCount int64 `json:"marked_count"`
	UnreadCount int64 `json:"unread_count"`
}

type NotificationService struct {
	repo *repository.NotificationRepository
}

func NewNotificationService(repo *repository.NotificationRepository) *NotificationService {
	return &NotificationService{repo: repo}
}

// Cek apakah role termasuk pengelola tiket helpdesk global (Super Admin & IT Support)
func IsNotificationAdminRole(role string) bool {
	r := strings.TrimSpace(role)
	return strings.EqualFold(r, model.RoleSuperAdmin) || strings.EqualFold(r, model.RoleITSupport)
}

// Cek apakah role adalah Super Admin
func IsNotificationSuperAdminRole(role string) bool {
	return strings.EqualFold(strings.TrimSpace(role), model.RoleSuperAdmin)
}

// Tentukan daftar cakupan notifikasi yang boleh dilihat berdasarkan role
func ResolveNotificationScopes(role string) []string {
	if IsNotificationSuperAdminRole(role) {
		return []string{model.NotificationScopeAll, model.NotificationScopeAdmin, model.NotificationScopeSuperAdmin}
	}
	if IsNotificationAdminRole(role) {
		return []string{model.NotificationScopeAll, model.NotificationScopeAdmin}
	}
	return []string{model.NotificationScopeAll}
}

// Validasi dan normalisasi parameter kategori notifikasi
func NormalizeNotificationCategory(raw string) (string, error) {
	cat := strings.ToLower(strings.TrimSpace(raw))
	if cat == "" || cat == model.NotificationCategoryAll {
		return model.NotificationCategoryAll, nil
	}
	if cat == model.NotificationCategoryTicket || cat == model.NotificationCategoryGeneral {
		return cat, nil
	}
	return "", ErrInvalidNotificationCategory
}

// Hitung batas retensi notifikasi aktif
func GetNotificationRetentionCutoff(now time.Time) time.Time {
	return now.AddDate(0, 0, -model.NotificationRetentionDays)
}

// Bangun entitas notifikasi sensor (kategori general, tampil ke semua 6 role)
func BuildSensorNotification(sensor *model.Sensor, status string, description string, occurredAt time.Time) *model.Notification {
	if sensor == nil {
		return nil
	}
	if occurredAt.IsZero() {
		occurredAt = time.Now()
	}

	var sensorCodePtr *string
	if code := ResolveSensorCode(sensor.SensorName); code != "" {
		sensorCodePtr = &code
	}

	var refID *uuid.UUID
	if sensor.ID != uuid.Nil {
		idCopy := sensor.ID
		refID = &idCopy
	}

	return &model.Notification{
		ID:          uuid.New(),
		Category:    model.NotificationCategoryGeneral,
		EventType:   model.NotificationEventSensorStatus,
		TargetScope: model.NotificationScopeAll,
		Title:       sensor.SensorName,
		Status:      status,
		Description: strings.TrimSpace(description),
		SensorCode:  sensorCodePtr,
		ReferenceID: refID,
		CreatedAt:   occurredAt,
	}
}

// Bangun entitas notifikasi lifecycle tiket Helpdesk (kategori ticket, khusus Super Admin & IT Support)
func BuildTicketNotification(
	ticketID *uuid.UUID,
	ticketNumber string,
	actionLabel string,
	displayStatus string,
	sensorName string,
	description string,
	occurredAt time.Time,
) *model.Notification {
	tNum := strings.TrimSpace(ticketNumber)
	if tNum == "" {
		return nil
	}
	if occurredAt.IsZero() {
		occurredAt = time.Now()
	}

	var sensorCodePtr *string
	if code := ResolveSensorCode(sensorName); code != "" {
		sensorCodePtr = &code
	}

	tNumCopy := tNum
	var refID *uuid.UUID
	if ticketID != nil && *ticketID != uuid.Nil {
		idCopy := *ticketID
		refID = &idCopy
	}

	eventType := model.NotificationEventTicketCreated
	switch strings.ToLower(strings.TrimSpace(actionLabel)) {
	case "diproses":
		eventType = model.NotificationEventTicketInProgress
	case "selesai":
		eventType = model.NotificationEventTicketResolved
	default:
		eventType = model.NotificationEventTicketCreated
	}

	return &model.Notification{
		ID:           uuid.New(),
		Category:     model.NotificationCategoryTicket,
		EventType:    eventType,
		TargetScope:  model.NotificationScopeAdmin,
		Title:        fmt.Sprintf("Tiket Helpdesk %s %s", tNum, strings.TrimSpace(actionLabel)),
		Status:       strings.TrimSpace(displayStatus),
		Description:  strings.TrimSpace(description),
		SensorCode:   sensorCodePtr,
		TicketNumber: &tNumCopy,
		ReferenceID:  refID,
		CreatedAt:    occurredAt,
	}
}

// Bangun entitas notifikasi penugasan tiket khusus untuk Petugas PIC terkait (Status: Aktif)
func BuildPICTicketAssignmentNotification(
	ticketID *uuid.UUID,
	ticketNumber string,
	picID uuid.UUID,
	sensorName string,
	description string,
	occurredAt time.Time,
) *model.Notification {
	tNum := strings.TrimSpace(ticketNumber)
	if tNum == "" || picID == uuid.Nil {
		return nil
	}
	if occurredAt.IsZero() {
		occurredAt = time.Now()
	}

	var sensorCodePtr *string
	if code := ResolveSensorCode(sensorName); code != "" {
		sensorCodePtr = &code
	}

	tNumCopy := tNum
	var refID *uuid.UUID
	if ticketID != nil && *ticketID != uuid.Nil {
		idCopy := *ticketID
		refID = &idCopy
	}
	picIDCopy := picID

	return &model.Notification{
		ID:           uuid.New(),
		Category:     model.NotificationCategoryTicket,
		EventType:    model.NotificationEventTicketAssigned,
		TargetScope:  model.NotificationScopeUser,
		TargetUserID: &picIDCopy,
		Title:        fmt.Sprintf("Tiket Helpdesk %s Ditugaskan Kepada Anda", tNum),
		Status:       model.TicketStatusAktif,
		Description:  strings.TrimSpace(description),
		SensorCode:   sensorCodePtr,
		TicketNumber: &tNumCopy,
		ReferenceID:  refID,
		CreatedAt:    occurredAt,
	}
}

// Bangun entitas notifikasi aktivitas sistem personal (khusus akun pelaku, 2 baris tanpa status)
func BuildPersonalActivityNotification(
	actorUserID uuid.UUID,
	eventType string,
	title string,
	description string,
	sensorCode *string,
	referenceID *uuid.UUID,
	occurredAt time.Time,
) *model.Notification {
	if actorUserID == uuid.Nil {
		return nil
	}
	cleanTitle := strings.TrimSpace(title)
	cleanDesc := strings.TrimSpace(description)
	if cleanTitle == "" || cleanDesc == "" {
		return nil
	}
	if occurredAt.IsZero() {
		occurredAt = time.Now()
	}

	actorCopy := actorUserID
	var refCopy *uuid.UUID
	if referenceID != nil && *referenceID != uuid.Nil {
		idCopy := *referenceID
		refCopy = &idCopy
	}
	var codeCopy *string
	if sensorCode != nil && strings.TrimSpace(*sensorCode) != "" {
		c := strings.TrimSpace(*sensorCode)
		codeCopy = &c
	}

	return &model.Notification{
		ID:           uuid.New(),
		Category:     model.NotificationCategoryGeneral,
		EventType:    strings.TrimSpace(eventType),
		TargetScope:  model.NotificationScopeUser,
		TargetUserID: &actorCopy,
		Title:        cleanTitle,
		Status:       "",
		Description:  cleanDesc,
		SensorCode:   codeCopy,
		ReferenceID:  refCopy,
		CreatedAt:    occurredAt,
	}
}

func firstActorID(actorIDs ...uuid.UUID) uuid.UUID {
	for _, id := range actorIDs {
		if id != uuid.Nil {
			return id
		}
	}
	return uuid.Nil
}

// Catat notifikasi perubahan kondisi sensor ke database
func (s *NotificationService) NotifySensorStatus(sensor *model.Sensor, status string, description string, occurredAt time.Time) {
	if s == nil || s.repo == nil {
		return
	}
	notif := BuildSensorNotification(sensor, status, description, occurredAt)
	if notif == nil {
		return
	}
	if err := s.repo.Create(notif); err != nil {
		log.Printf("[NOTIFICATION] Gagal menyimpan notifikasi sensor %q: %v", sensor.SensorName, err)
	}
}

// Catat notifikasi event tiket Helpdesk (Dibuat / Diproses / Selesai) ke database
func (s *NotificationService) NotifyTicketEvent(
	ticketID *uuid.UUID,
	ticketNumber string,
	actionLabel string,
	displayStatus string,
	sensorName string,
	description string,
	occurredAt time.Time,
) {
	if s == nil || s.repo == nil {
		return
	}
	notif := BuildTicketNotification(ticketID, ticketNumber, actionLabel, displayStatus, sensorName, description, occurredAt)
	if notif == nil {
		return
	}
	if err := s.repo.Create(notif); err != nil {
		log.Printf("[NOTIFICATION] Gagal menyimpan notifikasi tiket %q (%s): %v", ticketNumber, actionLabel, err)
	}
}

// Catat notifikasi penugasan tiket khusus untuk Petugas PIC yang ditugaskan
func (s *NotificationService) NotifyTicketAssignmentToPIC(
	ticketID *uuid.UUID,
	ticketNumber string,
	picID uuid.UUID,
	sensorName string,
	description string,
	occurredAt time.Time,
) {
	if s == nil || s.repo == nil {
		return
	}
	notif := BuildPICTicketAssignmentNotification(ticketID, ticketNumber, picID, sensorName, description, occurredAt)
	if notif == nil {
		return
	}
	if err := s.repo.Create(notif); err != nil {
		log.Printf("[NOTIFICATION] Gagal menyimpan notifikasi penugasan tiket %s ke PIC %s: %v", ticketNumber, picID, err)
	}
}

// Bangun notifikasi umpan balik tiket untuk Super Admin dan petugas penugas (1 baris tanpa duplikasi)
func buildTicketFeedbackNotification(ticket *model.HelpdeskTicket, history *model.HelpdeskTicketHistory) *model.Notification {
	if ticket == nil || history == nil {
		return nil
	}
	ticketNum := strings.TrimSpace(ticket.TicketNumber)
	if ticketNum == "" {
		return nil
	}
	desc := strings.TrimSpace(history.Description)
	if desc == "" {
		desc = strings.TrimSpace(history.Notes)
	}
	if desc == "" {
		return nil
	}
	occurredAt := history.CreatedAt
	if occurredAt.IsZero() {
		occurredAt = time.Now()
	}

	var targetUserID *uuid.UUID
	if ticket.AssignedBy != nil && *ticket.AssignedBy != uuid.Nil {
		idCopy := *ticket.AssignedBy
		targetUserID = &idCopy
	}
	var refID *uuid.UUID
	if ticket.ID != uuid.Nil {
		idCopy := ticket.ID
		refID = &idCopy
	}
	ticketNumCopy := ticketNum

	return &model.Notification{
		ID:           uuid.New(),
		Category:     model.NotificationCategoryTicket,
		EventType:    model.NotificationEventTicketFeedback,
		TargetScope:  model.NotificationScopeSuperAdmin,
		TargetUserID: targetUserID,
		Title:        fmt.Sprintf("Umpan Balik Tiket Helpdesk %s", ticketNumCopy),
		Status:       "Diproses",
		Description:  desc,
		TicketNumber: &ticketNumCopy,
		ReferenceID:  refID,
		CreatedAt:    occurredAt,
	}
}

func (s *NotificationService) NotifyTicketFeedback(ticket *model.HelpdeskTicket, history *model.HelpdeskTicketHistory) {
	if s == nil || s.repo == nil {
		return
	}
	notif := buildTicketFeedbackNotification(ticket, history)
	if notif == nil {
		return
	}
	if err := s.repo.Create(notif); err != nil {
		log.Printf("[NOTIFICATION] Gagal menyimpan notifikasi umpan balik tiket %s: %v", ticket.TicketNumber, err)
	}
}

// Catat notifikasi personal saat pengguna baru ditambahkan
func (s *NotificationService) NotifyUserCreated(actorID, targetUserID uuid.UUID, userName string) {
	if s == nil || s.repo == nil || actorID == uuid.Nil {
		return
	}
	desc := fmt.Sprintf("Akun “%s” berhasil ditambahkan ke sistem.", strings.TrimSpace(userName))
	notif := BuildPersonalActivityNotification(actorID, model.NotificationEventUserCreated, "Pengguna Baru Ditambahkan", desc, nil, &targetUserID, time.Now())
	if notif != nil {
		if err := s.repo.Create(notif); err != nil {
			log.Printf("[NOTIFICATION] Gagal menyimpan notifikasi tambah pengguna: %v", err)
		}
	}
}

// Catat notifikasi personal saat data pengguna diubah
func (s *NotificationService) NotifyUserUpdated(actorID, targetUserID uuid.UUID, userName string) {
	if s == nil || s.repo == nil || actorID == uuid.Nil {
		return
	}
	desc := fmt.Sprintf("Akun “%s” berhasil diubah.", strings.TrimSpace(userName))
	notif := BuildPersonalActivityNotification(actorID, model.NotificationEventUserUpdated, "Pengguna Berhasil Diubah", desc, nil, &targetUserID, time.Now())
	if notif != nil {
		if err := s.repo.Create(notif); err != nil {
			log.Printf("[NOTIFICATION] Gagal menyimpan notifikasi ubah pengguna: %v", err)
		}
	}
}

// Catat notifikasi personal saat data pengguna dihapus
func (s *NotificationService) NotifyUserDeleted(actorID, targetUserID uuid.UUID, userName string) {
	if s == nil || s.repo == nil || actorID == uuid.Nil {
		return
	}
	desc := fmt.Sprintf("Akun “%s” berhasil dihapus dari sistem.", strings.TrimSpace(userName))
	notif := BuildPersonalActivityNotification(actorID, model.NotificationEventUserDeleted, "Pengguna Berhasil Dihapus", desc, nil, &targetUserID, time.Now())
	if notif != nil {
		if err := s.repo.Create(notif); err != nil {
			log.Printf("[NOTIFICATION] Gagal menyimpan notifikasi hapus pengguna: %v", err)
		}
	}
}

// Catat notifikasi personal saat threshold sensor diubah
func (s *NotificationService) NotifyThresholdUpdated(actorID, sensorID uuid.UUID, sensorName string) {
	if s == nil || s.repo == nil || actorID == uuid.Nil {
		return
	}
	cleanName := strings.TrimSpace(sensorName)
	desc := fmt.Sprintf("Threshold sensor %s berhasil diubah.", strings.ToLower(cleanName))
	var codePtr *string
	if code := ResolveSensorCode(cleanName); code != "" {
		codePtr = &code
	}
	notif := BuildPersonalActivityNotification(actorID, model.NotificationEventThresholdUpdated, "Threshold Berhasil Diubah", desc, codePtr, &sensorID, time.Now())
	if notif != nil {
		if err := s.repo.Create(notif); err != nil {
			log.Printf("[NOTIFICATION] Gagal menyimpan notifikasi ubah threshold: %v", err)
		}
	}
}

// Catat notifikasi personal saat berkas modul berhasil diexport
func (s *NotificationService) NotifyExportSuccess(actorID uuid.UUID, eventType, moduleLabel string) {
	if s == nil || s.repo == nil || actorID == uuid.Nil {
		return
	}
	desc := fmt.Sprintf("Data %s berhasil diekspor.", strings.TrimSpace(moduleLabel))
	notif := BuildPersonalActivityNotification(actorID, eventType, "Export Berhasil", desc, nil, nil, time.Now())
	if notif != nil {
		if err := s.repo.Create(notif); err != nil {
			log.Printf("[NOTIFICATION] Gagal menyimpan notifikasi export %s: %v", moduleLabel, err)
		}
	}
}

// Catat notifikasi personal saat berkas modul berhasil diimport
func (s *NotificationService) NotifyImportSuccess(actorID uuid.UUID, eventType, moduleLabel string) {
	if s == nil || s.repo == nil || actorID == uuid.Nil {
		return
	}
	desc := fmt.Sprintf("Data %s berhasil diimpor.", strings.TrimSpace(moduleLabel))
	notif := BuildPersonalActivityNotification(actorID, eventType, "Import Berhasil", desc, nil, nil, time.Now())
	if notif != nil {
		if err := s.repo.Create(notif); err != nil {
			log.Printf("[NOTIFICATION] Gagal menyimpan notifikasi import %s: %v", moduleLabel, err)
		}
	}
}

// Normalisasi batas jumlah item (0 = tampilkan seluruh retensi aktif, > 0 dibatasi maksimal 500)
func NormalizeNotificationLimit(limit int) int {
	if limit <= 0 {
		return 0
	}
	if limit > 500 {
		return 500
	}
	return limit
}

// Ambil daftar notifikasi dalam retensi aktif (tanpa pagination; limit=0 memuat semua untuk scroll penuh)
func (s *NotificationService) GetNotifications(
	userID uuid.UUID,
	role string,
	rawCategory string,
	unreadOnly bool,
	limit int,
) (NotificationListData, error) {
	category, err := NormalizeNotificationCategory(rawCategory)
	if err != nil {
		return NotificationListData{}, err
	}

	limit = NormalizeNotificationLimit(limit)

	scopes := ResolveNotificationScopes(role)
	cutoff := GetNotificationRetentionCutoff(time.Now())

	rows, counts, err := s.repo.GetUserNotifications(userID, scopes, category, unreadOnly, cutoff, limit)
	if err != nil {
		return NotificationListData{}, err
	}

	items := make([]NotificationItemDTO, 0, len(rows))
	for _, r := range rows {
		var statusPtr *string
		if st := strings.TrimSpace(r.Status); st != "" {
			statusPtr = &st
		}
		eventType := strings.TrimSpace(r.EventType)
		if eventType == "" {
			eventType = model.NotificationEventSensorStatus
		}
		items = append(items, NotificationItemDTO{
			ID:           r.ID,
			Category:     r.Category,
			EventType:    eventType,
			Title:        r.Title,
			Status:       statusPtr,
			Description:  r.Description,
			SensorCode:   r.SensorCode,
			TicketNumber: r.TicketNumber,
			ReferenceID:  r.ReferenceID,
			IsRead:       r.ReadAt != nil,
			ReadAt:       r.ReadAt,
			CreatedAt:    r.CreatedAt,
		})
	}

	data := NotificationListData{
		Summary: NotificationSummaryDTO{
			TotalAll:           counts.TotalAll,
			TotalTicket:        counts.TotalTicket,
			TotalGeneral:       counts.TotalGeneral,
			UnreadCount:        counts.UnreadCount,
			UnreadTicketCount:  counts.UnreadTicketCount,
			UnreadGeneralCount: counts.UnreadGeneralCount,
		},
		Items: items,
	}

	return data, nil
}

// Ambil ringkasan jumlah notifikasi belum dibaca untuk badge lonceng navbar
func (s *NotificationService) GetUnreadCount(userID uuid.UUID, role string) (NotificationUnreadSummaryDTO, error) {
	scopes := ResolveNotificationScopes(role)
	cutoff := GetNotificationRetentionCutoff(time.Now())

	counts, err := s.repo.GetSummaryCounts(userID, scopes, cutoff)
	if err != nil {
		return NotificationUnreadSummaryDTO{}, err
	}

	return NotificationUnreadSummaryDTO{
		UnreadCount:        counts.UnreadCount,
		UnreadTicketCount:  counts.UnreadTicketCount,
		UnreadGeneralCount: counts.UnreadGeneralCount,
	}, nil
}

// Tandai 1 notifikasi sebagai dibaca oleh user yang login
func (s *NotificationService) MarkAsRead(userID uuid.UUID, role string, notifID uuid.UUID) (MarkReadResultDTO, error) {
	scopes := ResolveNotificationScopes(role)
	now := time.Now()
	cutoff := GetNotificationRetentionCutoff(now)

	canAccess, err := s.repo.CanUserAccessNotification(userID, scopes, notifID, cutoff)
	if err != nil {
		return MarkReadResultDTO{}, err
	}
	if !canAccess {
		return MarkReadResultDTO{}, ErrNotificationNotFound
	}

	if err := s.repo.MarkAsRead(userID, notifID, now); err != nil {
		return MarkReadResultDTO{}, err
	}

	counts, err := s.repo.GetSummaryCounts(userID, scopes, cutoff)
	if err != nil {
		return MarkReadResultDTO{}, err
	}

	return MarkReadResultDTO{
		ID:          notifID,
		IsRead:      true,
		ReadAt:      now,
		UnreadCount: counts.UnreadCount,
	}, nil
}

// Tandai seluruh notifikasi dalam retensi aktif milik user sebagai dibaca
func (s *NotificationService) MarkAllAsRead(userID uuid.UUID, role string, rawCategory string) (MarkAllReadResultDTO, error) {
	category, err := NormalizeNotificationCategory(rawCategory)
	if err != nil {
		return MarkAllReadResultDTO{}, err
	}

	scopes := ResolveNotificationScopes(role)
	now := time.Now()
	cutoff := GetNotificationRetentionCutoff(now)

	marked, err := s.repo.MarkAllAsRead(userID, scopes, category, cutoff, now)
	if err != nil {
		return MarkAllReadResultDTO{}, err
	}

	counts, err := s.repo.GetSummaryCounts(userID, scopes, cutoff)
	if err != nil {
		return MarkAllReadResultDTO{}, err
	}

	return MarkAllReadResultDTO{
		MarkedCount: marked,
		UnreadCount: counts.UnreadCount,
	}, nil
}

// Hapus notifikasi kadaluarsa dari database sesuai batas retensi aktif
func (s *NotificationService) PurgeExpiredNotifications() (int64, error) {
	if s == nil || s.repo == nil {
		return 0, nil
	}
	cutoff := GetNotificationRetentionCutoff(time.Now())
	return s.repo.PurgeOlderThan(cutoff)
}
