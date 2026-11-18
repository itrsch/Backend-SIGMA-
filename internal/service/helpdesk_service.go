package service

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"
	"server-room-auth/pkg/response"

	"github.com/google/uuid"
)

type HelpdeskService struct {
	repo     *repository.HelpdeskRepository
	userRepo *repository.UserRepository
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
	Witness         string     `json:"witness"`
	ImageBefore     string     `json:"image_before"`
	ImageAfter      string     `json:"image_after"`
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
func (s *HelpdeskService) GetHelpdeskOverview(status, sensorFilter, search string, assignedTo *uuid.UUID, page, limit int) (*HelpdeskOverviewResponse, error) {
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

	tickets, totalRows, err := s.repo.GetAllTickets(status, resolvedSensorName, search, assignedTo, page, limit)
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

	tickets, totalRows, err := s.repo.GetAllTickets(status, "", search, nil, page, limit)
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

	_, _, err = s.repo.StartWorkingTicket(ticketID, actorID)
	if err != nil {
		return nil, err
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

	_, _, err = s.repo.AssignTicket(ticketID, req.AssignedTo, actorID, req.Notes)
	if err != nil {
		return nil, err
	}

	return s.GetTicketDetail(idStr)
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

	_, _, err = s.repo.AddTicketFeedback(ticketID, actorID, trimmedFeedback)
	if err != nil {
		return nil, err
	}

	return s.GetTicketDetail(idStr)
}

// ResolveTicket menyelesaikan penanganan tiket insiden oleh IT Support/Super Admin dan memperbarui linimasa riwayat
func (s *HelpdeskService) ResolveTicket(idStr string, actorID uuid.UUID) (*HelpdeskDetailResponse, error) {
	ticketID, err := uuid.Parse(idStr)
	if err != nil {
		return nil, errors.New("format ID tiket tidak valid")
	}

	_, _, err = s.repo.ResolveTicket(ticketID, actorID)
	if err != nil {
		return nil, err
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
	if input.Witness != "" {
		ticket.Witness = input.Witness
	}
	if input.ImageBefore != "" {
		ticket.ImageBefore = input.ImageBefore
	}
	if input.ImageAfter != "" {
		ticket.ImageAfter = input.ImageAfter
	}

	if err := s.repo.UpdateTicket(ticket); err != nil {
		return nil, fmt.Errorf("gagal memperbarui tiket: %w", err)
	}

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
	return s.repo.UpdateTicketStatus(id, status, notes)
}

func (s *HelpdeskService) GetFeedbackForAssigner(userID uuid.UUID) ([]model.HelpdeskTicketHistory, error) {
	return s.repo.GetFeedbackForAssigner(userID)
}
