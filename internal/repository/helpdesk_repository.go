package repository

import (
	"fmt"
	"strings"
	"time"

	"server-room-auth/internal/model"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type HelpdeskRepository struct {
	db *gorm.DB
}

func NewHelpdeskRepository(db *gorm.DB) *HelpdeskRepository {
	return &HelpdeskRepository{db: db}
}

// GetAllTickets mengambil daftar tiket dengan filter dan pagination
func (r *HelpdeskRepository) GetAllTickets(status, sensorName, search string, assignedTo *uuid.UUID, startDate, endDate *time.Time, page, limit int) ([]model.HelpdeskTicket, int64, error) {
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

	if assignedTo != nil && *assignedTo != uuid.Nil {
		query = query.Where("helpdesk_tickets.assigned_to = ?", *assignedTo)
	}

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

	if startDate != nil {
		query = query.Where("helpdesk_tickets.created_at >= ?", *startDate)
	}
	if endDate != nil {
		query = query.Where("helpdesk_tickets.created_at <= ?", *endDate)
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

// GetAllTicketsForExport mengambil seluruh daftar tiket tanpa batas paginasi untuk ekspor laporan PDF resmi
func (r *HelpdeskRepository) GetAllTicketsForExport(status, sensorName, search string, startDate, endDate *time.Time) ([]model.HelpdeskTicket, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}

	var tickets []model.HelpdeskTicket

	query := r.db.Model(&model.HelpdeskTicket{}).
		Joins("LEFT JOIN alarms ON alarms.id = helpdesk_tickets.alarm_id").
		Joins("LEFT JOIN sensors ON sensors.id = alarms.sensor_id")

	if status != "" && !strings.EqualFold(status, "ALL") && !strings.EqualFold(status, "Semua Status") {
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

	if sensorName != "" && !strings.EqualFold(sensorName, "ALL") && !strings.EqualFold(sensorName, "Semua Sensor") {
		query = query.Where("sensors.sensor_name = ?", sensorName)
	}

	if startDate != nil {
		query = query.Where("helpdesk_tickets.created_at >= ?", *startDate)
	}
	if endDate != nil {
		query = query.Where("helpdesk_tickets.created_at <= ?", *endDate)
	}

	if search != "" {
		p := "%" + strings.ToLower(search) + "%"
		query = query.Where("LOWER(helpdesk_tickets.ticket_number) LIKE ? OR LOWER(sensors.sensor_name) LIKE ? OR LOWER(alarms.message) LIKE ? OR LOWER(helpdesk_tickets.description) LIKE ? OR LOWER(helpdesk_tickets.title) LIKE ?", p, p, p, p, p)
	}

	if err := query.Preload("Alarm").Preload("Alarm.Sensor").
		Order("helpdesk_tickets.created_at desc").
		Find(&tickets).Error; err != nil {
		return nil, err
	}

	return tickets, nil
}

// GetTicketSummaryCounts mengambil ringkasan jumlah seluruh tiket, tiket aktif, proses, dan selesai
func (r *HelpdeskRepository) GetTicketSummaryCounts(assignedTo *uuid.UUID) (int64, int64, int64, int64, error) {
	type StatusCount struct {
		Status string
		Count  int64
	}
	var rows []StatusCount

	query := r.db.Model(&model.HelpdeskTicket{})
	if assignedTo != nil && *assignedTo != uuid.Nil {
		query = query.Where("assigned_to = ?", *assignedTo)
	}

	err := query.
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
	err := r.db.Preload("Alarm").Preload("Alarm.Sensor").Preload("Alarm.SensorTelemetry").Where("id = ?", id).First(&ticket).Error
	if err != nil {
		return nil, err
	}
	return &ticket, nil
}

// GetPendingAssignmentByUserID mengambil tiket aktif terbaru yang ditugaskan kepada user (PIC)
func (r *HelpdeskRepository) GetPendingAssignmentByUserID(userID uuid.UUID) (*model.HelpdeskTicket, error) {
	var ticket model.HelpdeskTicket
	err := r.db.Preload("Alarm").Preload("Alarm.Sensor").Preload("Alarm.SensorTelemetry").
		Where("assigned_to = ? AND status IN (?, ?)", userID, model.TicketStatusAktif, "Terbuka").
		Order("created_at desc").
		First(&ticket).Error
	if err != nil {
		return nil, err
	}
	return &ticket, nil
}

func (r *HelpdeskRepository) GetFeedbackForAssigner(userID uuid.UUID) ([]model.HelpdeskTicketHistory, error) {
	var feedback []model.HelpdeskTicketHistory
	err := r.db.Joins("JOIN helpdesk_tickets ON helpdesk_tickets.id = helpdesk_ticket_histories.ticket_id").
		Where("helpdesk_tickets.assigned_by = ? AND helpdesk_tickets.status IN ? AND helpdesk_ticket_histories.action = ?",
			userID, []string{model.TicketStatusProses, "Diproses"}, "Umpan balik").
		Order("helpdesk_ticket_histories.created_at DESC").Find(&feedback).Error
	return feedback, err
}

// StartWorkingTicket memproses pengerjaan tiket oleh PIC dan mencatat riwayat 'Sedang dikerjakan' dalam transaksi ACID
func (r *HelpdeskRepository) StartWorkingTicket(ticketID uuid.UUID, actorID uuid.UUID) (*model.HelpdeskTicket, *model.HelpdeskTicketHistory, error) {
	var updatedTicket model.HelpdeskTicket
	var newHistory model.HelpdeskTicketHistory

	err := r.db.Transaction(func(tx *gorm.DB) error {
		// 1. Ambil data tiket
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Preload("Alarm").Preload("Alarm.Sensor").Preload("Alarm.SensorTelemetry").Where("id = ?", ticketID).First(&updatedTicket).Error; err != nil {
			return fmt.Errorf("tiket tidak ditemukan: %w", err)
		}

		// 2. Validasi status tiket (harus Aktif / Terbuka)
		if updatedTicket.Status != model.TicketStatusAktif && updatedTicket.Status != "Terbuka" {
			return fmt.Errorf("tiket sudah dalam penanganan atau telah selesai (status saat ini: %s)", updatedTicket.Status)
		}

		// 3. Ambil data aktor penangan
		var actor model.User
		actorName := "PIC"
		if actorID != uuid.Nil {
			if err := tx.Where("id = ?", actorID).First(&actor).Error; err == nil && actor.Nama != "" {
				actorName = actor.Nama
			}
		}

		if updatedTicket.AssignedTo == nil || *updatedTicket.AssignedTo != actorID {
			return fmt.Errorf("hanya PIC yang ditugaskan yang dapat memulai pengerjaan tiket ini")
		}

		now := time.Now()

		// 4. Ubah status tiket menjadi Proses
		updatedTicket.Status = model.TicketStatusProses
		updatedTicket.HandledAt = &now
		if err := tx.Save(&updatedTicket).Error; err != nil {
			return fmt.Errorf("gagal memperbarui status pengerjaan tiket: %w", err)
		}

		// 5. Ubah status alarm terkait menjadi Diakui
		if updatedTicket.AlarmID != uuid.Nil {
			if err := tx.Model(&model.Alarm{}).Where("id = ?", updatedTicket.AlarmID).Update("status", model.AlarmStatusDiakui).Error; err != nil {
				return fmt.Errorf("gagal memperbarui status alarm: %w", err)
			}
		}

		// 6. Catat titik riwayat baru pada linimasa "Sedang dikerjakan"
		var actorPtr *uuid.UUID
		if actorID != uuid.Nil {
			actorPtr = &actorID
		}

		newHistory = model.HelpdeskTicketHistory{
			ID:          uuid.New(),
			TicketID:    ticketID,
			Action:      "Sedang dikerjakan",
			Description: "Insiden sedang ditangani",
			Status:      model.TicketStatusProses,
			ActorID:     actorPtr,
			ActorName:   actorName,
			PICID:       updatedTicket.AssignedTo,
			PICName:     actorName,
			CreatedAt:   now,
		}

		if err := tx.Create(&newHistory).Error; err != nil {
			return fmt.Errorf("gagal mencatat riwayat pengerjaan tiket: %w", err)
		}

		return nil
	})

	if err != nil {
		return nil, nil, err
	}

	return &updatedTicket, &newHistory, nil
}

// AddTicketFeedback menambahkan catatan umpan balik dari PIC dan mencatat riwayat 'Umpan balik' dalam transaksi ACID
func (r *HelpdeskRepository) AddTicketFeedback(ticketID uuid.UUID, actorID uuid.UUID, feedback string) (*model.HelpdeskTicket, *model.HelpdeskTicketHistory, error) {
	var updatedTicket model.HelpdeskTicket
	var newHistory model.HelpdeskTicketHistory

	err := r.db.Transaction(func(tx *gorm.DB) error {
		// 1. Ambil data tiket
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Preload("Alarm").Preload("Alarm.Sensor").Preload("Alarm.SensorTelemetry").Where("id = ?", ticketID).First(&updatedTicket).Error; err != nil {
			return fmt.Errorf("tiket tidak ditemukan: %w", err)
		}

		// 2. Validasi status tiket (harus Proses / Diproses)
		if updatedTicket.Status != model.TicketStatusProses && updatedTicket.Status != "Diproses" {
			return fmt.Errorf("umpan balik hanya dapat diberikan pada tiket yang sedang diproses (status saat ini: %s)", updatedTicket.Status)
		}

		if updatedTicket.AssignedTo == nil || *updatedTicket.AssignedTo != actorID {
			return fmt.Errorf("hanya PIC yang ditugaskan yang dapat mengirim umpan balik")
		}

		// 3. Ambil data aktor pengirim umpan balik
		var actor model.User
		actorName := "PIC"
		if actorID != uuid.Nil {
			if err := tx.Where("id = ?", actorID).First(&actor).Error; err == nil && actor.Nama != "" {
				actorName = actor.Nama
			}
		}

		now := time.Now()

		// 4. Simpan catatan umpan balik pada resolution_notes
		updatedTicket.ResolutionNotes = feedback
		if err := tx.Save(&updatedTicket).Error; err != nil {
			return fmt.Errorf("gagal menyimpan catatan umpan balik tiket: %w", err)
		}

		// 5. Catat titik riwayat baru pada linimasa "Umpan balik"
		var actorPtr *uuid.UUID
		if actorID != uuid.Nil {
			actorPtr = &actorID
		}

		newHistory = model.HelpdeskTicketHistory{
			ID:          uuid.New(),
			TicketID:    ticketID,
			Action:      "Umpan balik",
			Description: feedback,
			Status:      model.TicketStatusProses,
			ActorID:     actorPtr,
			ActorName:   actorName,
			PICID:       updatedTicket.AssignedTo,
			PICName:     actorName,
			Notes:       feedback,
			CreatedAt:   now,
		}

		if err := tx.Create(&newHistory).Error; err != nil {
			return fmt.Errorf("gagal mencatat riwayat umpan balik tiket: %w", err)
		}

		return nil
	})

	if err != nil {
		return nil, nil, err
	}

	return &updatedTicket, &newHistory, nil
}

// ResolveTicket menyelesaikan tiket insiden oleh IT Support/Super Admin dan mencatat riwayat 'Selesai' dalam transaksi ACID
func (r *HelpdeskRepository) ResolveTicket(ticketID uuid.UUID, actorID uuid.UUID) (*model.HelpdeskTicket, *model.HelpdeskTicketHistory, error) {
	var updatedTicket model.HelpdeskTicket
	var newHistory model.HelpdeskTicketHistory

	err := r.db.Transaction(func(tx *gorm.DB) error {
		// 1. Ambil data tiket
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Preload("Alarm").Preload("Alarm.Sensor").Preload("Alarm.SensorTelemetry").Where("id = ?", ticketID).First(&updatedTicket).Error; err != nil {
			return fmt.Errorf("tiket tidak ditemukan: %w", err)
		}

		// 2. Validasi status tiket (harus Proses / Diproses)
		if updatedTicket.Status != model.TicketStatusProses && updatedTicket.Status != "Diproses" {
			return fmt.Errorf("hanya tiket dalam status Proses yang dapat diselesaikan (status saat ini: %s)", updatedTicket.Status)
		}

		// 3. Ambil data aktor penyelesai
		var actor model.User
		actorName := "IT Support"
		if actorID != uuid.Nil {
			if err := tx.Where("id = ?", actorID).First(&actor).Error; err == nil && actor.Nama != "" {
				actorName = actor.Nama
			}
		}

		// Validasi otorisasi: pastikan aktor adalah Super Admin atau IT Support
		if actor.Role != model.RoleSuperAdmin && actor.Role != model.RoleITSupport {
			return fmt.Errorf("hanya Super Admin atau IT Support yang berwenang menyelesaikan tiket insiden")
		}

		if updatedTicket.AssignedBy != nil && *updatedTicket.AssignedBy != actorID {
			return fmt.Errorf("tiket harus diselesaikan oleh petugas yang menugaskan PIC")
		}
		var feedbackCount int64
		if err := tx.Model(&model.HelpdeskTicketHistory{}).
			Where("ticket_id = ? AND action = ?", ticketID, "Umpan balik").Count(&feedbackCount).Error; err != nil {
			return err
		}
		if feedbackCount == 0 {
			return fmt.Errorf("tiket belum menerima umpan balik dari PIC")
		}

		now := time.Now()

		// 4. Ubah status tiket menjadi Selesai
		var actorPtr *uuid.UUID
		if actorID != uuid.Nil {
			actorPtr = &actorID
		}

		updatedTicket.Status = model.TicketStatusSelesai
		updatedTicket.ClosedAt = &now
		updatedTicket.ClosedBy = actorPtr
		if err := tx.Save(&updatedTicket).Error; err != nil {
			return fmt.Errorf("gagal memperbarui status penyelesaian tiket: %w", err)
		}

		// 5. Ubah status alarm terkait menjadi Selesai
		if updatedTicket.AlarmID != uuid.Nil {
			if err := tx.Model(&model.Alarm{}).Where("id = ?", updatedTicket.AlarmID).Updates(map[string]any{
				"status":      model.AlarmStatusSelesai,
				"resolved_at": now,
			}).Error; err != nil {
				return fmt.Errorf("gagal memperbarui status alarm menjadi Selesai: %w", err)
			}
		}

		// Ambil nama PIC penangan jika ada
		picName := ""
		if updatedTicket.AssignedTo != nil {
			var picUser model.User
			if err := tx.Where("id = ?", *updatedTicket.AssignedTo).First(&picUser).Error; err == nil {
				picName = picUser.Nama
			}
		}

		// 6. Catat titik riwayat baru pada linimasa "Selesai"
		newHistory = model.HelpdeskTicketHistory{
			ID:          uuid.New(),
			TicketID:    ticketID,
			Action:      "Selesai",
			Description: "Tiket telah selesai ditangani",
			Status:      model.TicketStatusSelesai,
			ActorID:     actorPtr,
			ActorName:   actorName,
			PICID:       updatedTicket.AssignedTo,
			PICName:     picName,
			CreatedAt:   now,
		}

		if err := tx.Create(&newHistory).Error; err != nil {
			return fmt.Errorf("gagal mencatat riwayat penyelesaian tiket: %w", err)
		}

		return nil
	})

	if err != nil {
		return nil, nil, err
	}

	return &updatedTicket, &newHistory, nil
}

// GetTicketHistories mengambil seluruh lini masa riwayat tiket secara kronologis
func (r *HelpdeskRepository) GetTicketHistories(ticketID uuid.UUID) ([]model.HelpdeskTicketHistory, error) {
	var histories []model.HelpdeskTicketHistory
	err := r.db.Where("ticket_id = ?", ticketID).Order("created_at asc").Find(&histories).Error
	return histories, err
}

// AssignTicket menugaskan tiket kepada PIC terpilih dan mencatat riwayat penugasan dalam satu transaksi ACID
func (r *HelpdeskRepository) AssignTicket(ticketID uuid.UUID, picID uuid.UUID, actorID uuid.UUID, notes string) (*model.HelpdeskTicket, *model.HelpdeskTicketHistory, error) {
	var updatedTicket model.HelpdeskTicket
	var newHistory model.HelpdeskTicketHistory

	err := r.db.Transaction(func(tx *gorm.DB) error {
		// 1. Validasi keberadaan tiket
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Preload("Alarm").Preload("Alarm.Sensor").Preload("Alarm.SensorTelemetry").Where("id = ?", ticketID).First(&updatedTicket).Error; err != nil {
			return fmt.Errorf("tiket tidak ditemukan: %w", err)
		}

		if updatedTicket.AssignedTo != nil || (updatedTicket.Status != model.TicketStatusAktif && updatedTicket.Status != "Terbuka") {
			return fmt.Errorf("tiket sudah ditugaskan atau tidak lagi aktif")
		}

		// 2. Validasi kandidat PIC (wajib aktif dan role Security atau Engineering)
		var pic model.User
		if err := tx.Where("id = ?", picID).First(&pic).Error; err != nil {
			return fmt.Errorf("kandidat PIC tidak ditemukan: %w", err)
		}
		if !pic.IsActive {
			return fmt.Errorf("pengguna %s sedang tidak aktif", pic.Nama)
		}
		if pic.Role != model.RoleSecurity && pic.Role != model.RoleEngineering {
			return fmt.Errorf("penugasan hanya dapat diberikan kepada role Security atau Engineering (role pengguna saat ini: %s)", pic.Role)
		}

		// 3. Ambil data nama aktor yang menugaskan
		actorName := "Agung Sunaryo"
		var actorPtr *uuid.UUID
		if actorID != uuid.Nil {
			actorPtr = &actorID
			var actor model.User
			if err := tx.Where("id = ?", actorID).First(&actor).Error; err == nil && actor.Nama != "" {
				actorName = actor.Nama
			}
		}

		now := time.Now()

		// 4. Perbarui data tiket (status tetap dipertahankan sesuai mockup)
		updatedTicket.AssignedTo = &picID
		updatedTicket.AssignedBy = actorPtr
		updatedTicket.AssignedAt = &now
		if notes != "" {
			updatedTicket.ResolutionNotes = notes
		}

		if err := tx.Save(&updatedTicket).Error; err != nil {
			return fmt.Errorf("gagal menyimpan perubahan penugasan tiket: %w", err)
		}

		// Assignment acknowledges this alarm in the same transaction as the PIC.
		// Never reopen an alarm which has already been resolved.
		if updatedTicket.AlarmID != uuid.Nil {
			if err := tx.Model(&model.Alarm{}).
				Where("id = ? AND status = ?", updatedTicket.AlarmID, model.AlarmStatusAktif).
				Update("status", model.AlarmStatusDiakui).Error; err != nil {
				return fmt.Errorf("gagal mengakui alarm penugasan: %w", err)
			}
		}

		// 5. Catat titik riwayat baru pada linimasa tiket
		newHistory = model.HelpdeskTicketHistory{
			ID:          uuid.New(),
			TicketID:    ticketID,
			Action:      "Penugasan",
			Description: fmt.Sprintf("Ditugaskan kepada %s", pic.Nama),
			Status:      updatedTicket.Status,
			ActorID:     actorPtr,
			ActorName:   actorName,
			PICID:       &picID,
			PICName:     pic.Nama,
			Notes:       notes,
			CreatedAt:   now,
		}

		if err := tx.Create(&newHistory).Error; err != nil {
			return fmt.Errorf("gagal mencatat riwayat penugasan: %w", err)
		}

		return nil
	})

	if err != nil {
		return nil, nil, err
	}

	return &updatedTicket, &newHistory, nil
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
