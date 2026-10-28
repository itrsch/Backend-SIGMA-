package repository

import (
	"fmt"
	"strings"

	"server-room-auth/internal/model"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type HelpdeskRepository struct {
	db *gorm.DB
}

func NewHelpdeskRepository(db *gorm.DB) *HelpdeskRepository {
	return &HelpdeskRepository{db: db}
}

// GetAllTickets mengambil daftar tiket dengan filter dan pagination
func (r *HelpdeskRepository) GetAllTickets(status, severity, search string, page, limit int) ([]model.HelpdeskTicket, int64, error) {
	if page < 1 {
		page = 1
	}
	if limit <= 0 {
		limit = 20
	}
	offset := (page - 1) * limit

	var tickets []model.HelpdeskTicket
	var totalRows int64

	query := r.db.Model(&model.HelpdeskTicket{}).Preload("Alarm").Preload("Alarm.Sensor")

	if status != "" {
		query = query.Where("status = ?", status)
	}
	if severity != "" {
		query = query.Where("severity = ?", severity)
	}
	if search != "" {
		searchPattern := "%" + strings.ToLower(search) + "%"
		query = query.Where("LOWER(ticket_number) LIKE ? OR LOWER(title) LIKE ? OR LOWER(description) LIKE ?", searchPattern, searchPattern, searchPattern)
	}

	if err := query.Count(&totalRows).Error; err != nil {
		return nil, 0, err
	}

	if err := query.Order("created_at desc").Offset(offset).Limit(limit).Find(&tickets).Error; err != nil {
		return nil, 0, err
	}

	return tickets, totalRows, nil
}

// GetTicketByID mengambil detail tiket berdasarkan UUID
func (r *HelpdeskRepository) GetTicketByID(id uuid.UUID) (*model.HelpdeskTicket, error) {
	var ticket model.HelpdeskTicket
	err := r.db.Preload("Alarm").Preload("Alarm.Sensor").Where("id = ?", id).First(&ticket).Error
	if err != nil {
		return nil, err
	}
	return &ticket, nil
}

// CreateTicket menyimpan tiket baru
func (r *HelpdeskRepository) CreateTicket(ticket *model.HelpdeskTicket) error {
	return r.db.Create(ticket).Error
}

// UpdateTicket memperbarui seluruh data tiket
func (r *HelpdeskRepository) UpdateTicket(ticket *model.HelpdeskTicket) error {
	return r.db.Save(ticket).Error
}

// UpdateTicketStatus memperbarui status tiket secara terarah
func (r *HelpdeskRepository) UpdateTicketStatus(id uuid.UUID, status string, notes string) error {
	updates := map[string]interface{}{
		"status": status,
	}
	if notes != "" {
		updates["resolution_notes"] = notes
	}
	res := r.db.Model(&model.HelpdeskTicket{}).Where("id = ?", id).Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return fmt.Errorf("tiket dengan ID %s tidak ditemukan", id)
	}
	return nil
}
