package service

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"
	"server-room-auth/pkg/response"
	"server-room-auth/pkg/telegram"

	"github.com/google/uuid"
	"github.com/jung-kurt/gofpdf"
)

var ErrHelpdeskExportPDFOnly = errors.New("format ekspor tidak didukung (helpdesk hanya mendukung format pdf)")

type HelpdeskService struct {
	repo                *repository.HelpdeskRepository
	userRepo            *repository.UserRepository
	notificationService *NotificationService
}

// Pasang layanan notifikasi web pada HelpdeskService
func (s *HelpdeskService) SetNotificationService(svc *NotificationService) {
	s.notificationService = svc
}

// Ambil nama sensor dan keterangan bersih tiket untuk notifikasi web
func resolveTicketNotificationMeta(ticket *model.HelpdeskTicket) (string, string) {
	if ticket == nil {
		return "", ""
	}
	sensorName := ""
	description := ""
	if ticket.Alarm != nil {
		if ticket.Alarm.Sensor != nil {
			sensorName = ticket.Alarm.Sensor.SensorName
		}
		if strings.TrimSpace(ticket.Alarm.Message) != "" {
			description = strings.TrimSpace(ticket.Alarm.Message)
		}
	}
	if description == "" {
		description = strings.TrimSpace(ticket.Description)
	}
	if description == "" {
		description = strings.TrimSpace(ticket.Title)
	}

	// Bersihkan imbuhan instruksional tiket agar murni kalimat telemetri sensor
	cleanDesc := cleanTelemetryDescription(description)

	if sensorName == "" {
		sensorName = ResolveSensorNameFromFilter(cleanDesc)
	}
	if sensorName == "" {
		sensorName = ResolveSensorNameFromFilter(ticket.Title)
	}
	return sensorName, cleanDesc
}

func cleanTelemetryDescription(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimSuffix(s, ". Harap segera ditindaklanjuti.")
	s = strings.TrimSuffix(s, " Harap segera ditindaklanjuti.")
	s = strings.TrimSuffix(s, "Harap segera ditindaklanjuti.")
	s = strings.TrimSpace(s)
	if s == "Pintu pada ruang server kebuka" {
		return "Pintu ruang server terbuka"
	}
	return s
}

func ticketNotificationStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "proses", "diproses":
		return "Diproses"
	case "selesai", "ditutup":
		return model.TicketStatusSelesai
	default:
		return ""
	}
}

func (s *HelpdeskService) notifyTicketStatusChange(ticket *model.HelpdeskTicket, previousStatus string) {
	status := ticketNotificationStatus(ticket.Status)
	if s.notificationService == nil || status == "" || status == ticketNotificationStatus(previousStatus) {
		return
	}
	sensorName, desc := resolveTicketNotificationMeta(ticket)
	s.notificationService.NotifyTicketEvent(&ticket.ID, ticket.TicketNumber, status, status, sensorName, desc, time.Now())
}

func NewHelpdeskService(repo *repository.HelpdeskRepository, userRepo ...*repository.UserRepository) *HelpdeskService {
	var ur *repository.UserRepository
	if len(userRepo) > 0 && userRepo[0] != nil {
		ur = userRepo[0]
	} else {
		ur = repository.NewUserRepository()
	}
	return &HelpdeskService{repo: repo, userRepo: ur}
}

// Opsi PIC untuk dropdown penugasan (role Security & Engineering)
type PICOpsionItem struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Role     string    `json:"role"`
	Position string    `json:"position"`
}

// Titik riwayat lini masa tiket
type TicketHistoryItem struct {
	ID          uuid.UUID `json:"id"`
	Action      string    `json:"action"`      // "Tiket dibuat", "Penugasan"
	Description string    `json:"description"` // "Ditugaskan kepada Suhartono"
	Status      string    `json:"status"`      // "Aktif"
	CreatedBy   string    `json:"created_by"`  // "Agung Sunaryo", "Sistem"
	PICName     string    `json:"pic_name"`    // "Suhartono"
	Notes       string    `json:"notes"`       // "Segera ditanganin ya mas..."
	CreatedAt   time.Time `json:"created_at"`
}

// Request penugasan PIC
type AssignTicketRequest struct {
	AssignedTo uuid.UUID `json:"assigned_to" binding:"required"`
	Notes      string    `json:"notes"`
}

// Detail tiket helpdesk komprehensif untuk modal UI
type HelpdeskDetailResponse struct {
	ID           uuid.UUID           `json:"id"`
	AlarmID      uuid.UUID           `json:"alarm_id"`
	TicketNumber string              `json:"ticket_number"`
	Description  string              `json:"description"`
	SensorCode   string              `json:"sensor_code"`
	SensorName   string              `json:"sensor_name"`
	SensorValue  *float64            `json:"sensor_value"`
	Unit         string              `json:"unit"`
	Status       string              `json:"status"`
	Severity     string              `json:"severity"`
	AssignedBy   string              `json:"assigned_by"`
	AssignedByID *uuid.UUID          `json:"assigned_by_id,omitempty"`
	AssignedTo   *uuid.UUID          `json:"assigned_to"`
	PICName      string              `json:"pic_name"`
	Notes        string              `json:"notes"`
	CreatedAt    time.Time           `json:"created_at"`
	Timeline     []TicketHistoryItem `json:"timeline"`
}

type CreateTicketInput struct {
	Title       string     `json:"title" binding:"required"`
	Description string     `json:"description"`
	Severity    string     `json:"severity"`
	AlarmID     *uuid.UUID `json:"alarm_id"`
	AssignedTo  *uuid.UUID `json:"assigned_to"`
}

type UpdateTicketInput struct {
	Title           string     `json:"title"`
	Description     string     `json:"description"`
	Status          string     `json:"status"`
	AssignedTo      *uuid.UUID `json:"assigned_to"`
	ResolutionNotes string     `json:"resolution_notes"`
}

type TicketFeedbackRequest struct {
	Feedback string `json:"feedback" binding:"required"`
}

type HelpdeskSummary struct {
	TotalTickets      int64 `json:"total_tickets"`
	ActiveTickets     int64 `json:"active_tickets"`
	InProgressTickets int64 `json:"in_progress_tickets"`
	ResolvedTickets   int64 `json:"resolved_tickets"`
}

type HelpdeskTicketItem struct {
	ID           uuid.UUID `json:"id"`
	TicketNumber string    `json:"ticket_number"`
	SensorCode   string    `json:"sensor_code"`
	SensorName   string    `json:"sensor_name"`
	Status       string    `json:"status"`
	Severity     string    `json:"severity"`
	Description  string    `json:"description"`
	CreatedAt    time.Time `json:"created_at"`
}

type HelpdeskOverviewResponse struct {
	Summary    HelpdeskSummary         `json:"summary"`
	Data       []HelpdeskTicketItem    `json:"data"`
	Pagination response.PaginationMeta `json:"pagination"`
}

// ResolveSensorNameFromFilter mencocokkan filter input kode sensor (MOV-01) atau nama sensor
func ResolveSensorNameFromFilter(filter string) string {
	if filter == "" {
		return ""
	}
	trimmed := strings.TrimSpace(filter)
	upper := strings.ToUpper(trimmed)
	for name, code := range SensorCodeMap {
		if strings.ToUpper(code) == upper || strings.EqualFold(name, trimmed) {
			return name
		}
	}
	return trimmed
}

// ResolveSensorCode menghasilkan kode resmi sensor (misal MOV-01) berdasarkan nama sensor
func ResolveSensorCode(sensorName string) string {
	if code, ok := SensorCodeMap[sensorName]; ok {
		return code
	}
	for name, code := range SensorCodeMap {
		if strings.Contains(strings.ToLower(sensorName), strings.ToLower(name)) {
			return code
		}
	}
	return "GEN-01"
}

// GetHelpdeskOverview memuat data kartu KPI summary, data list tiket terpaginasi, dan filter terpadu
func (s *HelpdeskService) GetHelpdeskOverview(status, sensorFilter, search, startDateStr, endDateStr string, assignedTo *uuid.UUID, page, limit int) (*HelpdeskOverviewResponse, error) {
	if page < 1 {
		page = 1
	}
	if limit <= 0 {
		limit = 8
	}

	// 1. Ambil summary counts seluruh tiket (dengan filter penugasan opsional)
	total, aktif, proses, selesai, err := s.repo.GetTicketSummaryCounts(assignedTo)
	if err != nil {
		return nil, fmt.Errorf("gagal memuat ringkasan tiket: %w", err)
	}

	summary := HelpdeskSummary{
		TotalTickets:      total,
		ActiveTickets:     aktif,
		InProgressTickets: proses,
		ResolvedTickets:   selesai,
	}

	// 2. Saring data berdasarkan sensor filter
	resolvedSensorName := ResolveSensorNameFromFilter(sensorFilter)

	startDate, endDate := parseDateRange(startDateStr, endDateStr)
	tickets, totalRows, err := s.repo.GetAllTickets(status, resolvedSensorName, search, assignedTo, startDate, endDate, page, limit)
	if err != nil {
		return nil, fmt.Errorf("gagal memuat daftar tiket: %w", err)
	}

	// 3. Mapping tiket ke format seragam tabel helpdesk
	items := make([]HelpdeskTicketItem, 0, len(tickets))
	for _, t := range tickets {
		sensorName := ""
		description := ""

		if t.Alarm != nil {
			if t.Alarm.Sensor != nil && t.Alarm.Sensor.SensorName != "" {
				sensorName = t.Alarm.Sensor.SensorName
			}
			if t.Alarm.Message != "" {
				description = t.Alarm.Message
			}
		}

		if sensorName == "" {
			// Coba deteksi dari deskripsi atau judul tiket jika alarm tidak terisi
			for sName := range SensorCodeMap {
				if strings.Contains(t.Description, sName) || strings.Contains(t.Title, sName) {
					sensorName = sName
					break
				}
			}
			if sensorName == "" {
				sensorName = "Sensor Ruang Server"
			}
		}

		if description == "" {
			if t.Description != "" && !strings.HasPrefix(t.Description, "[") {
				description = t.Description
			} else if t.Title != "" && !strings.HasPrefix(t.Title, "[") {
				description = t.Title
			} else {
				description = fmt.Sprintf("Terdeteksi anomali pada %s", sensorName)
			}
		}

		// Standarisasi status kanonis (Aktif, Proses, Selesai)
		canonStatus := t.Status
		switch t.Status {
		case "Terbuka", model.TicketStatusAktif:
			canonStatus = model.TicketStatusAktif
		case "Diproses", model.TicketStatusProses:
			canonStatus = model.TicketStatusProses
		case "Ditutup", model.TicketStatusSelesai:
			canonStatus = model.TicketStatusSelesai
		}

		sensorCode := ResolveSensorCode(sensorName)
		severity := t.Severity
		if severity == "" && t.Alarm != nil {
			severity = t.Alarm.AlarmLevel
		}

		items = append(items, HelpdeskTicketItem{
			ID:           t.ID,
			TicketNumber: t.TicketNumber,
			SensorCode:   sensorCode,
			SensorName:   sensorName,
			Status:       canonStatus,
			Severity:     severity,
			Description:  description,
			CreatedAt:    t.CreatedAt,
		})
	}

	totalPages := int(math.Ceil(float64(totalRows) / float64(limit)))

	pagination := response.PaginationMeta{
		CurrentPage:  page,
		PerPage:      limit,
		TotalRecords: totalRows,
		TotalPages:   totalPages,
	}

	return &HelpdeskOverviewResponse{
		Summary:    summary,
		Data:       items,
		Pagination: pagination,
	}, nil
}

// Ambil daftar tiket helpdesk dengan filter dan paginasi (kompatibilitas)
func (s *HelpdeskService) GetTickets(status, severity, search string, page, limit int) ([]model.HelpdeskTicket, response.PaginationMeta, error) {
	if page < 1 {
		page = 1
	}
	if limit <= 0 {
		limit = 20
	}

	tickets, totalRows, err := s.repo.GetAllTickets(status, "", search, nil, nil, nil, page, limit)
	if err != nil {
		return nil, response.PaginationMeta{}, err
	}

	totalPages := int(math.Ceil(float64(totalRows) / float64(limit)))

	pagination := response.PaginationMeta{
		CurrentPage:  page,
		PerPage:      limit,
		TotalRecords: totalRows,
		TotalPages:   totalPages,
	}

	return tickets, pagination, nil
}

// Ambil detail tiket berdasarkan UUID (model internal)
func (s *HelpdeskService) GetTicketByID(idStr string) (*model.HelpdeskTicket, error) {
	id, err := uuid.Parse(idStr)
	if err != nil {
		return nil, errors.New("format ID tiket tidak valid")
	}
	return s.repo.GetTicketByID(id)
}

// formatTicketDetail mengonversi entitas HelpdeskTicket ke DTO HelpdeskDetailResponse dengan timeline lengkap
func (s *HelpdeskService) formatTicketDetail(ticket *model.HelpdeskTicket) *HelpdeskDetailResponse {
	if ticket == nil {
		return nil
	}

	// 1. Ekstrak data sensor
	sensorName := ""
	unit := ""
	var sensorVal *float64

	if ticket.Alarm != nil {
		if ticket.Alarm.Sensor != nil {
			sensorName = ticket.Alarm.Sensor.SensorName
			unit = ticket.Alarm.Sensor.Unit
		}
		if ticket.Alarm.SensorTelemetry != nil {
			val := ticket.Alarm.SensorTelemetry.SensorValue
			sensorVal = &val
		}
	}
	if sensorName == "" {
		sensorName = ResolveSensorNameFromFilter(ticket.Description)
	}
	if sensorName == "" {
		sensorName = ResolveSensorNameFromFilter(ticket.Title)
	}
	sensorCode := ResolveSensorCode(sensorName)

	// 2. Normalisasi status kanonis
	canonStatus := ticket.Status
	switch ticket.Status {
	case "Terbuka", model.TicketStatusAktif:
		canonStatus = model.TicketStatusAktif
	case "Diproses", model.TicketStatusProses:
		canonStatus = model.TicketStatusProses
	case "Ditutup", model.TicketStatusSelesai:
		canonStatus = model.TicketStatusSelesai
	}

	// 3. Nama Pelapor (Default: "Agung Sunaryo" jika sistem / belum diset)
	pelaporName := "Agung Sunaryo"
	if ticket.AssignedBy != nil && s.userRepo != nil {
		if u, err := s.userRepo.FindByID(ticket.AssignedBy.String()); err == nil && u != nil && u.Nama != "" {
			pelaporName = u.Nama
		}
	}

	// 4. Nama PIC yang ditugaskan
	picName := ""
	if ticket.AssignedTo != nil && s.userRepo != nil {
		if u, err := s.userRepo.FindByID(ticket.AssignedTo.String()); err == nil && u != nil && u.Nama != "" {
			picName = u.Nama
		}
	}

	// 5. Riwayat Linimasa Tiket
	histories, _ := s.repo.GetTicketHistories(ticket.ID)
	var timeline []TicketHistoryItem
	for _, h := range histories {
		timeline = append(timeline, TicketHistoryItem{
			ID:          h.ID,
			Action:      h.Action,
			Description: h.Description,
			Status:      h.Status,
			CreatedBy:   h.ActorName,
			PICName:     h.PICName,
			Notes:       h.Notes,
			CreatedAt:   h.CreatedAt,
		})
	}

	// Jika belum ada riwayat (tiket lama), buat titik awal "Tiket dibuat"
	if len(timeline) == 0 {
		timeline = append(timeline, TicketHistoryItem{
			ID:          uuid.New(),
			Action:      "Tiket dibuat",
			Description: fmt.Sprintf("Tiket insiden dibuat dengan status %s", canonStatus),
			Status:      canonStatus,
			CreatedBy:   "Sistem",
			CreatedAt:   ticket.CreatedAt,
		})
		if ticket.AssignedTo != nil && picName != "" {
			assignedTime := ticket.CreatedAt
			if ticket.AssignedAt != nil {
				assignedTime = *ticket.AssignedAt
			}
			timeline = append(timeline, TicketHistoryItem{
				ID:          uuid.New(),
				Action:      "Penugasan",
				Description: fmt.Sprintf("Ditugaskan kepada %s", picName),
				Status:      canonStatus,
				CreatedBy:   pelaporName,
				PICName:     picName,
				Notes:       ticket.ResolutionNotes,
				CreatedAt:   assignedTime,
			})
		}
	}

	// 6. Deskripsi / keterangan tiket kanonis (kalimat alami sistem telemetri)
	desc := ticket.Description
	if ticket.Alarm != nil && ticket.Alarm.Message != "" {
		desc = ticket.Alarm.Message
	} else if ticket.Title != "" && !strings.HasPrefix(ticket.Title, "[") {
		desc = ticket.Title
	}
	if strings.HasPrefix(desc, "[") && ticket.Description != "" && !strings.HasPrefix(ticket.Description, "[") {
		desc = ticket.Description
	}

	return &HelpdeskDetailResponse{
		ID:           ticket.ID,
		AlarmID:      ticket.AlarmID,
		TicketNumber: ticket.TicketNumber,
		Description:  desc,
		SensorCode:   sensorCode,
		SensorName:   sensorName,
		SensorValue:  sensorVal,
		Unit:         unit,
		Status:       canonStatus,
		Severity:     ticket.Severity,
		AssignedBy:   pelaporName,
		AssignedByID: ticket.AssignedBy,
		AssignedTo:   ticket.AssignedTo,
		PICName:      picName,
		Notes:        ticket.ResolutionNotes,
		CreatedAt:    ticket.CreatedAt,
		Timeline:     timeline,
	}
}

// GetTicketDetail mengambil detail tiket helpdesk secara lengkap dan terstruktur untuk modal UI
func (s *HelpdeskService) GetTicketDetail(idStr string) (*HelpdeskDetailResponse, error) {
	id, err := uuid.Parse(idStr)
	if err != nil {
		return nil, errors.New("format ID tiket tidak valid")
	}

	ticket, err := s.repo.GetTicketByID(id)
	if err != nil {
		return nil, err
	}

	return s.formatTicketDetail(ticket), nil
}

// GetPendingAssignment mengambil penugasan tiket aktif terbaru untuk PIC yang sedang login
func (s *HelpdeskService) GetPendingAssignment(userID uuid.UUID) (*HelpdeskDetailResponse, error) {
	if userID == uuid.Nil {
		return nil, nil
	}

	ticket, err := s.repo.GetPendingAssignmentByUserID(userID)
	if err != nil {
		// Jika tidak ada tiket aktif yang ditugaskan, kembalikan nil tanpa error 500
		return nil, nil
	}

	return s.formatTicketDetail(ticket), nil
}

// StartWorkingTicket memproses aksi tombol 'Kerjakan' oleh PIC, mengubah status tiket ke 'Proses' dan menambah linimasa
func (s *HelpdeskService) StartWorkingTicket(idStr string, actorID uuid.UUID) (*HelpdeskDetailResponse, error) {
	ticketID, err := uuid.Parse(idStr)
	if err != nil {
		return nil, errors.New("format ID tiket tidak valid")
	}

	updatedTicket, _, err := s.repo.StartWorkingTicket(ticketID, actorID)
	if err != nil {
		return nil, err
	}

	// Hentikan pengingat Telegram Tahap 2 karena PIC sudah mulai mengerjakan tiket
	if GlobalReminderService != nil && updatedTicket != nil {
		GlobalReminderService.ClearTicketReminder(updatedTicket.TicketNumber)
	}

	// Catat notifikasi web tiket Diproses untuk Super Admin & IT Support
	if s.notificationService != nil && updatedTicket != nil {
		sensorName, desc := resolveTicketNotificationMeta(updatedTicket)
		tID := updatedTicket.ID
		s.notificationService.NotifyTicketEvent(&tID, updatedTicket.TicketNumber, "Diproses", "Diproses", sensorName, desc, time.Now())
	}

	return s.GetTicketDetail(idStr)
}

// AssignTicket menugaskan tiket kepada PIC terpilih dan mencatat riwayat
func (s *HelpdeskService) AssignTicket(idStr string, req AssignTicketRequest, actorID uuid.UUID) (*HelpdeskDetailResponse, error) {
	ticketID, err := uuid.Parse(idStr)
	if err != nil {
		return nil, errors.New("format ID tiket tidak valid")
	}

	if req.AssignedTo == uuid.Nil {
		return nil, errors.New("pilih PIC yang akan ditugaskan")
	}

	updatedTicket, history, err := s.repo.AssignTicket(ticketID, req.AssignedTo, actorID, req.Notes)
	if err != nil {
		return nil, err
	}

	// Pindahkan tracking reminder dari Tahap 1 (Admin) ke Tahap 2 (PIC) dan kirim notifikasi penugasan ke PIC
	if updatedTicket != nil {
		assignedAt := time.Now()
		if updatedTicket.AssignedAt != nil && !updatedTicket.AssignedAt.IsZero() {
			assignedAt = *updatedTicket.AssignedAt
		}
		if GlobalReminderService != nil {
			GlobalReminderService.RegisterAssignedTicket(updatedTicket.TicketNumber, assignedAt)
		}

		s.notifyAssignedPIC(updatedTicket, history, req.AssignedTo, req.Notes, assignedAt)

		// Catat notifikasi web penugasan tiket khusus untuk Petugas PIC terkait
		if s.notificationService != nil {
			sensorName, desc := resolveTicketNotificationMeta(updatedTicket)
			tID := updatedTicket.ID
			s.notificationService.NotifyTicketAssignmentToPIC(&tID, updatedTicket.TicketNumber, req.AssignedTo, sensorName, desc, assignedAt)
		}
	}

	return s.GetTicketDetail(idStr)
}

// Kirim notifikasi Telegram penugasan secara asynchronous ke PIC yang ditugaskan
func (s *HelpdeskService) notifyAssignedPIC(ticket *model.HelpdeskTicket, history *model.HelpdeskTicketHistory, picID uuid.UUID, notes string, assignedAt time.Time) {
	if s.userRepo == nil || ticket == nil {
		return
	}

	picUser, err := s.userRepo.FindByID(picID.String())
	if err != nil || picUser == nil {
		return
	}
	if !picUser.IsActive || !picUser.IsTelegramEnabled || strings.TrimSpace(picUser.IDTelegram) == "" {
		return
	}

	sensorName := ""
	sensorType := ""
	unit := ""
	value := 0.0
	severity := ticket.Severity
	if ticket.Alarm != nil {
		if ticket.Alarm.AlarmLevel != "" {
			severity = ticket.Alarm.AlarmLevel
		}
		if ticket.Alarm.Sensor != nil {
			sensorName = ticket.Alarm.Sensor.SensorName
			sensorType = ticket.Alarm.Sensor.SensorType
			unit = ticket.Alarm.Sensor.Unit
		}
		if ticket.Alarm.SensorTelemetry != nil {
			value = ticket.Alarm.SensorTelemetry.SensorValue
		}
	}
	if sensorName == "" {
		sensorName = ResolveSensorNameFromFilter(ticket.Description)
	}
	if sensorName == "" {
		sensorName = ResolveSensorNameFromFilter(ticket.Title)
	}
	inferredUnit, minVal, maxVal := inferSensorReminderDisplay(sensorType, severity, value)
	if inferredUnit != "" {
		unit = inferredUnit
	}

	assignedBy := "IT Support"
	if history != nil && strings.TrimSpace(history.ActorName) != "" {
		assignedBy = history.ActorName
	}

	payload := telegram.TicketAssignmentAlertPayload{
		TicketNumber: ticket.TicketNumber,
		SensorName:   sensorName,
		Value:        value,
		Unit:         unit,
		Severity:     severity,
		MinVal:       minVal,
		MaxVal:       maxVal,
		AssignedBy:   assignedBy,
		Notes:        strings.TrimSpace(notes),
		EventTime:    assignedAt,
	}

	chatID := strings.TrimSpace(picUser.IDTelegram)
	go func() {
		_ = telegram.SendTicketAssignmentAlert(chatID, payload)
	}()
}

// SubmitTicketFeedback memproses pengiriman umpan balik dari PIC dan memperbarui linimasa riwayat
func (s *HelpdeskService) SubmitTicketFeedback(idStr string, req TicketFeedbackRequest, actorID uuid.UUID) (*HelpdeskDetailResponse, error) {
	ticketID, err := uuid.Parse(idStr)
	if err != nil {
		return nil, errors.New("format ID tiket tidak valid")
	}

	trimmedFeedback := strings.TrimSpace(req.Feedback)
	if trimmedFeedback == "" {
		return nil, errors.New("umpan balik wajib diisi")
	}

	ticket, history, err := s.repo.AddTicketFeedback(ticketID, actorID, trimmedFeedback)
	if err != nil {
		return nil, err
	}

	if s.notificationService != nil {
		s.notificationService.NotifyTicketFeedback(ticket, history)
	}

	return s.GetTicketDetail(idStr)
}

// ResolveTicket menyelesaikan penanganan tiket insiden oleh IT Support/Super Admin dan memperbarui linimasa riwayat
func (s *HelpdeskService) ResolveTicket(idStr string, actorID uuid.UUID) (*HelpdeskDetailResponse, error) {
	ticketID, err := uuid.Parse(idStr)
	if err != nil {
		return nil, errors.New("format ID tiket tidak valid")
	}

	updatedTicket, _, err := s.repo.ResolveTicket(ticketID, actorID)
	if err != nil {
		return nil, err
	}

	if GlobalReminderService != nil && updatedTicket != nil {
		GlobalReminderService.ClearTicketReminder(updatedTicket.TicketNumber)
	}

	// Catat notifikasi web tiket Selesai untuk Super Admin & IT Support
	if s.notificationService != nil && updatedTicket != nil {
		sensorName, desc := resolveTicketNotificationMeta(updatedTicket)
		tID := updatedTicket.ID
		s.notificationService.NotifyTicketEvent(&tID, updatedTicket.TicketNumber, "Selesai", model.TicketStatusSelesai, sensorName, desc, time.Now())
	}

	return s.GetTicketDetail(idStr)
}

// GetPICCandidates mengambil daftar kandidat PIC dengan role Security dan Engineering
func (s *HelpdeskService) GetPICCandidates() ([]PICOpsionItem, error) {
	if s.userRepo == nil {
		return []PICOpsionItem{}, nil
	}

	users, err := s.userRepo.GetPICCandidates()
	if err != nil {
		return nil, err
	}

	var result []PICOpsionItem
	for _, u := range users {
		result = append(result, PICOpsionItem{
			ID:       u.ID,
			Name:     u.Nama,
			Role:     u.Role,
			Position: u.Jabatan,
		})
	}

	return result, nil
}

// Buat tiket helpdesk baru
func (s *HelpdeskService) CreateTicket(input CreateTicketInput, creatorUserID *uuid.UUID) (*model.HelpdeskTicket, error) {
	if strings.TrimSpace(input.Title) == "" {
		return nil, errors.New("judul tiket wajib diisi")
	}

	severity := input.Severity
	if severity == "" {
		severity = model.SeverityKritis
	}

	ticketNumber, err := s.repo.GenerateNextTicketNumber()
	if err != nil || ticketNumber == "" {
		randomSuffix := strings.ToUpper(uuid.New().String()[:4])
		ticketNumber = fmt.Sprintf("HD-%s-%s", time.Now().Format("20060102150405"), randomSuffix)
	}

	var alarmID uuid.UUID
	if input.AlarmID != nil {
		alarmID = *input.AlarmID
	} else {
		alarmID = uuid.Nil
	}

	now := time.Now()
	ticket := &model.HelpdeskTicket{
		ID:           uuid.New(),
		TicketNumber: ticketNumber,
		AlarmID:      alarmID,
		Severity:     severity,
		Title:        input.Title,
		Description:  input.Description,
		Status:       model.TicketStatusAktif,
		AssignedBy:   creatorUserID,
		AssignedTo:   input.AssignedTo,
		CreatedAt:    now,
	}

	if err := s.repo.CreateTicket(ticket); err != nil {
		return nil, fmt.Errorf("gagal membuat tiket di database: %w", err)
	}

	// Catat notifikasi web tiket Dibuat untuk Super Admin & IT Support
	if s.notificationService != nil {
		sensorName, desc := resolveTicketNotificationMeta(ticket)
		tID := ticket.ID
		s.notificationService.NotifyTicketEvent(&tID, ticket.TicketNumber, "Dibuat", model.TicketStatusAktif, sensorName, desc, now)

		// Apabila tiket langsung ditugaskan ke PIC saat pembuatan, catat notifikasi untuk PIC
		if ticket.AssignedTo != nil && *ticket.AssignedTo != uuid.Nil {
			s.notificationService.NotifyTicketAssignmentToPIC(&tID, ticket.TicketNumber, *ticket.AssignedTo, sensorName, desc, now)
		}
	}

	return ticket, nil
}

// Perbarui data tiket helpdesk
func (s *HelpdeskService) UpdateTicket(idStr string, input UpdateTicketInput, actorUserID *uuid.UUID) (*model.HelpdeskTicket, error) {
	ticket, err := s.GetTicketByID(idStr)
	if err != nil {
		return nil, err
	}

	if ticket.Alarm != nil && ticket.Alarm.AlarmLevel == model.SeverityKritis &&
		(input.AssignedTo != nil || (input.Status != "" && input.Status != ticket.Status)) {
		return nil, errors.New("gunakan aksi penugasan atau penanganan untuk mengubah tiket alarm kritis")
	}

	previousStatus := ticket.Status
	if input.Title != "" {
		ticket.Title = input.Title
	}
	if input.Description != "" {
		ticket.Description = input.Description
	}
	if input.Status != "" {
		ticket.Status = input.Status
		if (input.Status == model.TicketStatusProses || input.Status == "Diproses") && ticket.HandledAt == nil {
			now := time.Now()
			ticket.HandledAt = &now
		} else if input.Status == model.TicketStatusSelesai || input.Status == "Ditutup" {
			if ticket.ClosedAt == nil {
				now := time.Now()
				ticket.ClosedAt = &now
			}
			if actorUserID != nil && ticket.ClosedBy == nil {
				ticket.ClosedBy = actorUserID
			}
		}
	}
	if input.AssignedTo != nil {
		ticket.AssignedTo = input.AssignedTo
		now := time.Now()
		ticket.AssignedAt = &now
	}
	if input.ResolutionNotes != "" {
		ticket.ResolutionNotes = input.ResolutionNotes
	}

	if err := s.repo.UpdateTicket(ticket); err != nil {
		return nil, fmt.Errorf("gagal memperbarui tiket: %w", err)
	}

	s.notifyTicketStatusChange(ticket, previousStatus)
	return ticket, nil
}

// Perbarui status tiket helpdesk
func (s *HelpdeskService) UpdateTicketStatus(idStr, status, notes string) error {
	id, err := uuid.Parse(idStr)
	if err != nil {
		return errors.New("format ID tiket tidak valid")
	}
	ticket, err := s.repo.GetTicketByID(id)
	if err != nil {
		return err
	}
	if ticket.Alarm != nil && ticket.Alarm.AlarmLevel == model.SeverityKritis && ticket.Status != status {
		return errors.New("gunakan aksi penanganan untuk mengubah status tiket alarm kritis")
	}
	if err := s.repo.UpdateTicketStatus(id, status, notes); err != nil {
		return err
	}
	previousStatus := ticket.Status
	ticket.Status = status
	s.notifyTicketStatusChange(ticket, previousStatus)
	return nil
}

// ExportHelpdeskTickets mengekspor daftar tiket helpdesk ke berkas PDF resmi rumah sakit
func (s *HelpdeskService) ExportHelpdeskTickets(status, sensorFilter, search, startDateStr, endDateStr, format string, actorID ...uuid.UUID) ([]byte, string, error) {
	cleanFormat := strings.ToLower(strings.TrimSpace(format))
	if cleanFormat == "" {
		cleanFormat = "pdf"
	}
	if cleanFormat != "pdf" {
		return nil, "", ErrHelpdeskExportPDFOnly
	}

	loc := time.FixedZone("WIB", 7*3600)
	now := time.Now().In(loc)

	var startPtr, endPtr *time.Time
	periodeDisplay := "Semua Periode"
	periodeFile := "Semua Periode"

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
		sDisp := startPtr.In(loc).Format("02/01/2006")
		eDisp := endPtr.In(loc).Format("02/01/2006")
		sFile := startPtr.In(loc).Format("02-01-2006")
		eFile := endPtr.In(loc).Format("02-01-2006")
		if sFile == eFile {
			periodeDisplay = sDisp
			periodeFile = sFile
		} else {
			periodeDisplay = fmt.Sprintf("%s - %s", sDisp, eDisp)
			periodeFile = fmt.Sprintf("%s sd %s", sFile, eFile)
		}
	} else if startPtr != nil {
		periodeDisplay = fmt.Sprintf("Mulai %s", startPtr.In(loc).Format("02/01/2006"))
		periodeFile = fmt.Sprintf("Mulai %s", startPtr.In(loc).Format("02-01-2006"))
	} else if endPtr != nil {
		periodeDisplay = fmt.Sprintf("Sampai %s", endPtr.In(loc).Format("02/01/2006"))
		periodeFile = fmt.Sprintf("Sampai %s", endPtr.In(loc).Format("02-01-2006"))
	}

	resolvedSensorName := ResolveSensorNameFromFilter(sensorFilter)

	var tickets []model.HelpdeskTicket
	if s.repo != nil {
		var err error
		tickets, err = s.repo.GetAllTicketsForExport(status, resolvedSensorName, search, startPtr, endPtr)
		if err != nil {
			return nil, "", fmt.Errorf("gagal memuat tiket untuk ekspor: %w", err)
		}
	}

	// Buat peta nama pengguna untuk resolusi PIC secara efisien tanpa N+1 query
	userMap := make(map[uuid.UUID]string)
	if s.userRepo != nil {
		if users, _, err := s.userRepo.GetAllUsers("", "", "", 0, 0); err == nil {
			for _, u := range users {
				userMap[u.ID] = u.Nama
			}
		}
	}

	filename := fmt.Sprintf("Riwayat Tiket Helpdesk (%s).pdf", periodeFile)
	pdfBytes, err := s.generateHelpdeskPDF(tickets, userMap, status, periodeDisplay, now, loc)
	if err != nil {
		return nil, "", err
	}
	if s.notificationService != nil {
		s.notificationService.NotifyExportSuccess(firstActorID(actorID...), model.NotificationEventHelpdeskExported, "Helpdesk")
	}

	return pdfBytes, filename, nil
}

// generateHelpdeskPDF merender dokumen PDF A4 Portrait standar institusional RS Citra Husada
func (s *HelpdeskService) generateHelpdeskPDF(tickets []model.HelpdeskTicket, userMap map[uuid.UUID]string, statusFilter, periodeStr string, now time.Time, loc *time.Location) ([]byte, error) {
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

	// 1. Kop Surat Resmi RS Citra Husada Jember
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

	// 2. Judul Dokumen Resmi
	pdf.SetFont("Times", "B", 12.5)
	pdf.SetTextColor(31, 41, 55)
	pdf.CellFormat(186, 6.5, tr("LAPORAN REKAPITULASI TIKET HELPDESK & PENANGANAN INSIDEN"), "", 1, "C", false, 0, "")
	pdf.Ln(2)

	// 3. Info Metadata
	statusDisplay := "Semua Status"
	if statusFilter != "" {
		statusDisplay = statusFilter
	}

	pdf.SetFont("Times", "", 8.5)
	pdf.SetTextColor(55, 65, 81)

	pdf.CellFormat(36, 5, "Rentang Periode", "", 0, "L", false, 0, "")
	pdf.CellFormat(66, 5, ": "+periodeStr, "", 0, "L", false, 0, "")
	pdf.CellFormat(36, 5, "Tanggal Cetak", "", 0, "L", false, 0, "")
	pdf.CellFormat(48, 5, ": "+now.Format("02/01/2006 15:04")+" WIB", "", 1, "L", false, 0, "")

	pdf.CellFormat(36, 5, "Filter Status", "", 0, "L", false, 0, "")
	pdf.CellFormat(66, 5, ": "+statusDisplay, "", 0, "L", false, 0, "")
	pdf.CellFormat(36, 5, "Jumlah Data", "", 0, "L", false, 0, "")
	pdf.CellFormat(48, 5, fmt.Sprintf(": %d Tiket Insiden", len(tickets)), "", 1, "L", false, 0, "")

	pdf.Ln(4)

	// 4. Header Tabel (Total: 8 + 18 + 27 + 18 + 29 + 16 + 24 + 46 = 186mm)
	printHeader := func() {
		pdf.SetFillColor(55, 65, 81) // Dark Slate / Charcoal #374151
		pdf.SetTextColor(255, 255, 255)
		pdf.SetFont("Times", "B", 8.5)
		pdf.SetDrawColor(156, 163, 175)

		pdf.CellFormat(8, 7, "No", "1", 0, "C", true, 0, "")
		pdf.CellFormat(18, 7, "Nomor Tiket", "1", 0, "C", true, 0, "")
		pdf.CellFormat(27, 7, "Waktu Dibuat", "1", 0, "C", true, 0, "")
		pdf.CellFormat(18, 7, "Kode Sensor", "1", 0, "C", true, 0, "")
		pdf.CellFormat(29, 7, "Nama Sensor", "1", 0, "C", true, 0, "")
		pdf.CellFormat(16, 7, "Status", "1", 0, "C", true, 0, "")
		pdf.CellFormat(24, 7, "Petugas PIC", "1", 0, "C", true, 0, "")
		pdf.CellFormat(46, 7, "Keterangan", "1", 1, "C", true, 0, "")
	}

	printHeader()

	pdf.SetFont("Times", "", 8.0)
	pdf.SetDrawColor(156, 163, 175)

	if len(tickets) == 0 {
		pdf.SetFillColor(255, 255, 255)
		pdf.SetTextColor(107, 114, 128)
		pdf.CellFormat(186, 8, tr("Tidak ada data tiket helpdesk pada periode ini"), "1", 1, "C", true, 0, "")
	} else {
		for i, t := range tickets {
			if pdf.GetY() > 268 {
				pdf.AddPage()
				printHeader()
				pdf.SetFont("Times", "", 8.0)
				pdf.SetDrawColor(156, 163, 175)
			}

			if i%2 == 0 {
				pdf.SetFillColor(255, 255, 255)
			} else {
				pdf.SetFillColor(249, 250, 251)
			}

			sensorName := ""
			description := ""
			if t.Alarm != nil {
				if t.Alarm.Sensor != nil && t.Alarm.Sensor.SensorName != "" {
					sensorName = t.Alarm.Sensor.SensorName
				}
				if t.Alarm.Message != "" {
					description = t.Alarm.Message
				}
			}
			if sensorName == "" {
				for sName := range SensorCodeMap {
					if strings.Contains(t.Description, sName) || strings.Contains(t.Title, sName) {
						sensorName = sName
						break
					}
				}
				if sensorName == "" {
					sensorName = "Sensor Ruang Server"
				}
			}
			if description == "" {
				if t.Description != "" && !strings.HasPrefix(t.Description, "[") {
					description = t.Description
				} else if t.Title != "" && !strings.HasPrefix(t.Title, "[") {
					description = t.Title
				} else {
					description = fmt.Sprintf("Terdeteksi anomali pada %s", sensorName)
				}
			}

			sensorCode := ResolveSensorCode(sensorName)

			canonStatus := t.Status
			switch t.Status {
			case "Terbuka", model.TicketStatusAktif:
				canonStatus = model.TicketStatusAktif
			case "Diproses", model.TicketStatusProses:
				canonStatus = model.TicketStatusProses
			case "Ditutup", model.TicketStatusSelesai:
				canonStatus = model.TicketStatusSelesai
			}

			picName := "-"
			if t.AssignedTo != nil && *t.AssignedTo != uuid.Nil {
				if name, ok := userMap[*t.AssignedTo]; ok && name != "" {
					picName = name
				}
			}

			pdf.SetTextColor(55, 65, 81)
			pdf.SetFont("Times", "", 8.0)
			pdf.CellFormat(8, 6, fmt.Sprintf("%d", i+1), "1", 0, "C", true, 0, "")
			pdf.CellFormat(18, 6, t.TicketNumber, "1", 0, "C", true, 0, "")
			pdf.CellFormat(27, 6, t.CreatedAt.In(loc).Format("02/01/2006 15:04:05"), "1", 0, "C", true, 0, "")
			pdf.CellFormat(18, 6, sensorCode, "1", 0, "C", true, 0, "")

			nameStr := " " + tr(sensorName)
			if pdf.GetStringWidth(nameStr) > 27 {
				pdf.SetFont("Times", "", 7.0)
			}
			pdf.CellFormat(29, 6, nameStr, "1", 0, "L", true, 0, "")
			pdf.SetFont("Times", "", 8.0)

			severity := t.Severity
			if severity == "" && t.Alarm != nil {
				severity = t.Alarm.AlarmLevel
			}

			// Status dengan pewarnaan semantik
			switch canonStatus {
			case model.TicketStatusAktif:
				if severity == model.SeverityPeringatan {
					pdf.SetTextColor(180, 83, 9) // #B45309 Amber untuk level peringatan
				} else {
					pdf.SetTextColor(185, 28, 28) // #B91C1C Red untuk level kritis
				}
			case model.TicketStatusProses:
				pdf.SetTextColor(180, 83, 9) // #B45309 Amber
			case model.TicketStatusSelesai:
				pdf.SetTextColor(21, 128, 61) // #15803D Forest Green
			default:
				pdf.SetTextColor(55, 65, 81)
			}
			pdf.SetFont("Times", "B", 8.0)
			pdf.CellFormat(16, 6, canonStatus, "1", 0, "C", true, 0, "")

			// Petugas PIC
			pdf.SetTextColor(55, 65, 81)
			pdf.SetFont("Times", "", 7.8)
			picTr := tr(picName)
			if pdf.GetStringWidth(picTr) > 22 {
				pdf.SetFont("Times", "", 6.8)
			}
			pdf.CellFormat(24, 6, picTr, "1", 0, "C", true, 0, "")

			// Keterangan
			pdf.SetFont("Times", "", 7.5)
			ketStr := " " + tr(description)
			if pdf.GetStringWidth(ketStr) > 44 {
				pdf.SetFont("Times", "", 6.6)
				if pdf.GetStringWidth(ketStr) > 44 {
					pdf.SetFont("Times", "", 6.0)
				}
			}
			pdf.CellFormat(46, 6, ketStr, "1", 1, "L", true, 0, "")
		}
	}

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (s *HelpdeskService) GetFeedbackForAssigner(userID uuid.UUID) ([]model.HelpdeskTicketHistory, error) {
	return s.repo.GetFeedbackForAssigner(userID)
}
