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
func (r *HelpdeskRepository) GetAllTickets(status, sensorName, search string, page, limit int) ([]model.HelpdeskTicket, int64, error) {
	if page < 1 {
		page = 1
	}
	if limit <= 0 {
		limit = 8
	}
	offset := (page - 1) * limit

	var tickets []model.HelpdeskTicket
	var totalRows int64

	query := r.db.Model(&model.HelpdeskTicket{}).
		Joins("LEFT JOIN alarms ON alarms.id = helpdesk_tickets.alarm_id").
		Joins("LEFT JOIN sensors ON sensors.id = alarms.sensor_id")

	if status != "" {
		switch status {
		case model.TicketStatusAktif, "Terbuka":
			query = query.Where("helpdesk_tickets.status IN (?, ?)", model.TicketStatusAktif, "Terbuka")
		case model.TicketStatusProses, "Diproses":
			query = query.Where("helpdesk_tickets.status IN (?, ?)", model.TicketStatusProses, "Diproses")
		case model.TicketStatusSelesai, "Ditutup":
			query = query.Where("helpdesk_tickets.status IN (?, ?)", model.TicketStatusSelesai, "Ditutup")
		default:
			query = query.Where("helpdesk_tickets.status = ?", status)
		}
	}

	if sensorName != "" {
		query = query.Where("sensors.sensor_name = ?", sensorName)
	}

	if search != "" {
		p := "%" + strings.ToLower(search) + "%"
		query = query.Where("LOWER(helpdesk_tickets.ticket_number) LIKE ? OR LOWER(sensors.sensor_name) LIKE ? OR LOWER(alarms.message) LIKE ? OR LOWER(helpdesk_tickets.description) LIKE ? OR LOWER(helpdesk_tickets.title) LIKE ?", p, p, p, p, p)
	}

	if err := query.Count(&totalRows).Error; err != nil {
		return nil, 0, err
	}

	if err := query.Preload("Alarm").Preload("Alarm.Sensor").
		Order("helpdesk_tickets.created_at desc").
		Offset(offset).Limit(limit).
		Find(&tickets).Error; err != nil {
		return nil, 0, err
	}

	return tickets, totalRows, nil
}

// GetTicketSummaryCounts mengambil ringkasan jumlah seluruh tiket, tiket aktif, proses, dan selesai
func (r *HelpdeskRepository) GetTicketSummaryCounts() (int64, int64, int64, int64, error) {
	type StatusCount struct {
		Status string
		Count  int64
	}
	var rows []StatusCount
	err := r.db.Model(&model.HelpdeskTicket{}).
		Select("status, count(*) as count").
		Group("status").
		Scan(&rows).Error
	if err != nil {
		return 0, 0, 0, 0, err
	}

	var total, aktif, proses, selesai int64
	for _, row := range rows {
		total += row.Count
		switch row.Status {
		case model.TicketStatusAktif, "Terbuka":
			aktif += row.Count
		case model.TicketStatusProses, "Diproses":
			proses += row.Count
		case model.TicketStatusSelesai, "Ditutup":
			selesai += row.Count
		}
	}
	return total, aktif, proses, selesai, nil
}

// GenerateNextTicketNumber menghasilkan nomor tiket berikutnya dengan format resmi TKT-XX
func (r *HelpdeskRepository) GenerateNextTicketNumber() (string, error) {
	var count int64
	if err := r.db.Model(&model.HelpdeskTicket{}).Count(&count).Error; err != nil {
		return "", err
	}
	return fmt.Sprintf("TKT-%02d", count+1), nil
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
