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
	repo *repository.HelpdeskRepository
}

func NewHelpdeskService(repo *repository.HelpdeskRepository) *HelpdeskService {
	return &HelpdeskService{repo: repo}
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

type HelpdeskSummary struct {
	TotalTiket   int64 `json:"total_tiket"`
	TiketAktif   int64 `json:"tiket_aktif"`
	TiketProses  int64 `json:"tiket_proses"`
	TiketSelesai int64 `json:"tiket_selesai"`
}

type HelpdeskTicketItem struct {
	ID           uuid.UUID `json:"id"`
	TicketNumber string    `json:"ticket_number"`
	SensorCode   string    `json:"sensor_code"`
	SensorName   string    `json:"sensor_name"`
	Status       string    `json:"status"`
	Keterangan   string    `json:"keterangan"`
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
func (s *HelpdeskService) GetHelpdeskOverview(status, sensorFilter, search string, page, limit int) (*HelpdeskOverviewResponse, error) {
	if page < 1 {
		page = 1
	}
	if limit <= 0 {
		limit = 8
	}

	// 1. Ambil summary counts seluruh tiket
	total, aktif, proses, selesai, err := s.repo.GetTicketSummaryCounts()
	if err != nil {
		return nil, fmt.Errorf("gagal memuat ringkasan tiket: %w", err)
	}

	summary := HelpdeskSummary{
		TotalTiket:   total,
		TiketAktif:   aktif,
		TiketProses:  proses,
		TiketSelesai: selesai,
	}

	// 2. Saring data berdasarkan sensor filter
	resolvedSensorName := ResolveSensorNameFromFilter(sensorFilter)

	tickets, totalRows, err := s.repo.GetAllTickets(status, resolvedSensorName, search, page, limit)
	if err != nil {
		return nil, fmt.Errorf("gagal memuat daftar tiket: %w", err)
	}

	// 3. Mapping tiket ke format seragam tabel helpdesk
	items := make([]HelpdeskTicketItem, 0, len(tickets))
	for _, t := range tickets {
		sensorName := ""
		keterangan := ""

		if t.Alarm != nil {
			if t.Alarm.Sensor != nil && t.Alarm.Sensor.SensorName != "" {
				sensorName = t.Alarm.Sensor.SensorName
			}
			if t.Alarm.Message != "" {
				keterangan = t.Alarm.Message
			}
		}

		if sensorName == "" {
			// Coba deteksi dari judul tiket jika alarm tidak terisi
			for sName := range SensorCodeMap {
				if strings.Contains(t.Title, sName) {
					sensorName = sName
					break
				}
			}
			if sensorName == "" {
				sensorName = "Sensor Ruang Server"
			}
		}

		if keterangan == "" {
			if t.Description != "" {
				keterangan = t.Description
			} else {
				keterangan = fmt.Sprintf("Aktivitas pada %s terdeteksi", sensorName)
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

		items = append(items, HelpdeskTicketItem{
			ID:           t.ID,
			TicketNumber: t.TicketNumber,
			SensorCode:   sensorCode,
			SensorName:   sensorName,
			Status:       canonStatus,
			Keterangan:   keterangan,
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

	tickets, totalRows, err := s.repo.GetAllTickets(status, "", search, page, limit)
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

// Ambil detail tiket berdasarkan UUID
func (s *HelpdeskService) GetTicketByID(idStr string) (*model.HelpdeskTicket, error) {
	id, err := uuid.Parse(idStr)
	if err != nil {
		return nil, errors.New("format ID tiket tidak valid")
	}
	return s.repo.GetTicketByID(id)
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
	return s.repo.UpdateTicketStatus(id, status, notes)
}
