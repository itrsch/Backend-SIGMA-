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

// Ambil daftar tiket helpdesk dengan filter dan paginasi
func (s *HelpdeskService) GetTickets(status, severity, search string, page, limit int) ([]model.HelpdeskTicket, response.PaginationMeta, error) {
	if page < 1 {
		page = 1
	}
	if limit <= 0 {
		limit = 20
	}

	tickets, totalRows, err := s.repo.GetAllTickets(status, severity, search, page, limit)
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

	randomSuffix := strings.ToUpper(uuid.New().String()[:4])
	ticketNumber := fmt.Sprintf("HD-%s-%s", time.Now().Format("20060102150405"), randomSuffix)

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
		Status:       model.TicketStatusTerbuka,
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
		if input.Status == model.TicketStatusDiproses && ticket.HandledAt == nil {
			now := time.Now()
			ticket.HandledAt = &now
		} else if input.Status == model.TicketStatusSelesai || input.Status == model.TicketStatusDitutup {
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
