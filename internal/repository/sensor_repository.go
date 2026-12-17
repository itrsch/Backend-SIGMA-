package repository

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"server-room-auth/internal/model"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type SensorRepository struct {
	db       *gorm.DB
	ticketMu sync.Mutex
}

func NewSensorRepository(db *gorm.DB) *SensorRepository {
	return &SensorRepository{db: db}
}

// Ambil semua sensor
func (r *SensorRepository) GetAllSensorsWithConfig() ([]model.Sensor, error) {
	var sensors []model.Sensor
	err := r.db.Find(&sensors).Error
	return sensors, err
}

// Ambil konfigurasi aktif sensor
func (r *SensorRepository) GetConfigurationsBySensorID(sensorID string) ([]model.SensorConfiguration, error) {
	var configs []model.SensorConfiguration
	err := r.db.Where("sensor_id = ? AND is_active = ?", sensorID, true).Order("min_threshold asc").Find(&configs).Error
	return configs, err
}

// Ambil seluruh konfigurasi aktif sensor sekaligus
func (r *SensorRepository) GetAllActiveConfigurations() (map[string][]model.SensorConfiguration, error) {
	var configs []model.SensorConfiguration
	if err := r.db.Where("is_active = ?", true).Order("min_threshold asc").Find(&configs).Error; err != nil {
		return nil, err
	}
	result := make(map[string][]model.SensorConfiguration)
	for _, cfg := range configs {
		sid := cfg.SensorID.String()
		result[sid] = append(result[sid], cfg)
	}
	return result, nil
}

// Perbarui konfigurasi ambang batas sensor dalam satu transaksi
func (r *SensorRepository) UpdateSensorConfigurations(sensorID uuid.UUID, newConfigs []model.SensorConfiguration) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("sensor_id = ?", sensorID).Delete(&model.SensorConfiguration{}).Error; err != nil {
			return fmt.Errorf("gagal menghapus konfigurasi lama: %w", err)
		}
		for i := range newConfigs {
			newConfigs[i].ID = uuid.New()
			newConfigs[i].SensorID = sensorID
			newConfigs[i].IsActive = true
			if err := tx.Create(&newConfigs[i]).Error; err != nil {
				return fmt.Errorf("gagal menyimpan konfigurasi baru: %w", err)
			}
		}
		return nil
	})
}

// Ambil telemetri terbaru sensor
func (r *SensorRepository) GetLatestTelemetry(sensorID string) (*model.SensorTelemetry, error) {
	var telemetries []model.SensorTelemetry
	err := r.db.Where("sensor_id = ?", sensorID).Order("recorded_at desc").Limit(1).Find(&telemetries).Error
	if err != nil {
		return nil, err
	}
	if len(telemetries) == 0 {
		return nil, nil
	}
	return &telemetries[0], nil
}

// Cari sensor berdasarkan tipe
func (r *SensorRepository) GetSensorByType(sensorType string) (*model.Sensor, error) {
	var sensor model.Sensor
	err := r.db.Where("sensor_type = ?", sensorType).First(&sensor).Error
	if err != nil {
		return nil, err
	}
	return &sensor, nil
}

// Cari sensor berdasarkan nama
func (r *SensorRepository) GetSensorByName(sensorName string) (*model.Sensor, error) {
	var sensor model.Sensor
	err := r.db.Where("sensor_name = ?", sensorName).First(&sensor).Error
	if err != nil {
		return nil, err
	}
	return &sensor, nil
}

// Simpan telemetri sensor
func (r *SensorRepository) SaveTelemetry(telemetry *model.SensorTelemetry) error {
	return r.db.Create(telemetry).Error
}

// Simpan data alarm
func (r *SensorRepository) SaveAlarm(alarm *model.Alarm) error {
	return r.db.Create(alarm).Error
}

// Simpan telemetri, alarm, dan tiket helpdesk dalam satu transaksi ACID
func (r *SensorRepository) SaveAnomalyTransaction(telemetry *model.SensorTelemetry, alarm *model.Alarm, sensorName string, value float64) (string, bool, error) {
	var ticketNumber string
	var createdNewTicket bool

	// Kunci proses pengecekan & pembuatan tiket agar goroutine MQTT paralel tidak membuat tiket kembar
	if alarm.AlarmLevel == model.SeverityKritis {
		r.ticketMu.Lock()
		defer r.ticketMu.Unlock()
	}

	err := r.db.Transaction(func(tx *gorm.DB) error {
		// Apabila gagal simpan telemetri, batalkan transaksi
		if err := tx.Create(telemetry).Error; err != nil {
			return fmt.Errorf("gagal menyimpan telemetri: %w", err)
		}

		// Apabila gagal simpan alarm, batalkan transaksi
		if err := tx.Create(alarm).Error; err != nil {
			return fmt.Errorf("gagal menyimpan alarm: %w", err)
		}

		// Buat tiket helpdesk otomatis khusus level Kritis (maksimal 1 tiket terbuka per sensor)
		if alarm.AlarmLevel == model.SeverityKritis {
			var existingTicket model.HelpdeskTicket
			errExisting := tx.Model(&model.HelpdeskTicket{}).
				Joins("JOIN alarms ON alarms.id = helpdesk_tickets.alarm_id").
				Where("alarms.sensor_id = ? AND helpdesk_tickets.status IN ?", alarm.SensorID, []string{model.TicketStatusAktif, model.TicketStatusProses}).
				Order("helpdesk_tickets.created_at DESC").
				First(&existingTicket).Error

			if errExisting == nil && existingTicket.ID != uuid.Nil {
				ticketNumber = existingTicket.TicketNumber
				createdNewTicket = false
				return nil
			}
			if errExisting != nil && !errors.Is(errExisting, gorm.ErrRecordNotFound) {
				return fmt.Errorf("gagal memeriksa tiket terbuka sensor: %w", errExisting)
			}

			var count int64
			tx.Model(&model.HelpdeskTicket{}).Count(&count)
			ticketNumber = fmt.Sprintf("TKT-%02d", count+1)

			desc := fmt.Sprintf("%s. Harap segera ditindaklanjuti.", alarm.Message)
			if alarm.Message == "" {
				desc = fmt.Sprintf("Sistem mendeteksi bahaya pada %s dengan nilai: %.2f. Harap segera ditindaklanjuti.", sensorName, value)
			}

			now := time.Now()
			ticketTitle := desc
			if ticketTitle == "" {
				ticketTitle = fmt.Sprintf("Terdeteksi anomali pada %s", sensorName)
			}

			ticket := model.HelpdeskTicket{
				ID:           uuid.New(),
				TicketNumber: ticketNumber,
				AlarmID:      alarm.ID,
				Severity:     alarm.AlarmLevel,
				Title:        ticketTitle,
				Description:  ticketTitle,
				Status:       model.TicketStatusAktif,
				CreatedAt:    now,
			}

			if err := tx.Create(&ticket).Error; err != nil {
				return fmt.Errorf("gagal membuat tiket helpdesk: %w", err)
			}

			// Catat titik riwayat pertama (Tiket dibuat oleh Sistem)
			initHist := model.HelpdeskTicketHistory{
				ID:          uuid.New(),
				TicketID:    ticket.ID,
				Action:      "Tiket dibuat",
				Description: "Tiket insiden dibuat dengan status " + ticket.Status,
				Status:      ticket.Status,
				ActorName:   "Sistem",
				CreatedAt:   now,
			}
			if err := tx.Create(&initHist).Error; err != nil {
				return fmt.Errorf("gagal mencatat riwayat awal tiket: %w", err)
			}
			createdNewTicket = true
		}

		return nil
	})

	return ticketNumber, createdNewTicket, err
}

// Simpan telemetri dan alarm pemulihan dalam satu transaksi
func (r *SensorRepository) SaveTelemetryAndAlarmTransaction(telemetry *model.SensorTelemetry, alarm *model.Alarm) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(telemetry).Error; err != nil {
			return fmt.Errorf("gagal menyimpan telemetri: %w", err)
		}
		if alarm != nil {
			if err := tx.Create(alarm).Error; err != nil {
				return fmt.Errorf("gagal menyimpan alarm: %w", err)
			}
		}
		return nil
	})
}

// Cek alarm aktif dengan level yang sama
func (r *SensorRepository) HasActiveAlarm(sensorID string, alarmLevel string) (bool, error) {
	var count int64
	err := r.db.Model(&model.Alarm{}).
		Where("sensor_id = ? AND alarm_level = ? AND status = ?", sensorID, alarmLevel, model.AlarmStatusAktif).
		Count(&count).Error
	return count > 0, err
}

// Cek keberadaan alarm aktif
func (r *SensorRepository) HasAnyActiveAlarm(sensorID string) (bool, error) {
	var count int64
	err := r.db.Model(&model.Alarm{}).
		Where("sensor_id = ? AND status = ?", sensorID, model.AlarmStatusAktif).
		Count(&count).Error
	return count > 0, err
}

// Cek tiket helpdesk aktif untuk sensor
func (r *SensorRepository) HasActiveTicketForSensor(sensorID string) (bool, error) {
	var count int64
	err := r.db.Model(&model.HelpdeskTicket{}).
		Joins("JOIN alarms ON alarms.id = helpdesk_tickets.alarm_id").
		Where("alarms.sensor_id = ? AND helpdesk_tickets.status IN (?, ?)",
			sensorID, model.TicketStatusTerbuka, model.TicketStatusDiproses).
		Count(&count).Error
	return count > 0, err
}

// Ambil tiket helpdesk aktif untuk sensor
func (r *SensorRepository) GetActiveTicketForSensor(sensorID string) (*model.HelpdeskTicket, error) {
	var ticket model.HelpdeskTicket
	err := r.db.Model(&model.HelpdeskTicket{}).
		Joins("JOIN alarms ON alarms.id = helpdesk_tickets.alarm_id").
		Where("alarms.sensor_id = ? AND helpdesk_tickets.status IN (?, ?)",
			sensorID, model.TicketStatusTerbuka, model.TicketStatusDiproses).
		Order("helpdesk_tickets.created_at desc").
		First(&ticket).Error
	if err != nil {
		return nil, err
	}
	return &ticket, nil
}

// Cek insiden aktif pada sensor
func (r *SensorRepository) HasActiveIncident(sensorID string) (bool, error) {
	hasAlarm, err := r.HasAnyActiveAlarm(sensorID)
	if err != nil || hasAlarm {
		return hasAlarm, err
	}
	return r.HasActiveTicketForSensor(sensorID)
}

// Ambil riwayat telemetri
func (r *SensorRepository) GetTelemetryHistory(sensorID string, limit int) ([]model.SensorTelemetry, error) {
	var histories []model.SensorTelemetry
	if limit <= 0 {
		limit = 100
	}
	query := r.db.Preload("Sensor").Order("recorded_at desc").Limit(limit)
	if sensorID != "" {
		query = query.Where("sensor_id = ?", sensorID)
	}
	err := query.Find(&histories).Error
	return histories, err
}

// Ambil riwayat telemetri dengan pagination dan filter tanggal
func (r *SensorRepository) GetTelemetryHistoryPaged(sensorID string, startDate, endDate *time.Time, page, limit int) ([]model.SensorTelemetry, int64, error) {
	if page < 1 {
		page = 1
	}
	if limit <= 0 {
		limit = 8
	}
	offset := (page - 1) * limit

	var telemetries []model.SensorTelemetry
	var totalRows int64

	query := r.db.Model(&model.SensorTelemetry{})
	if sensorID != "" {
		query = query.Where("sensor_id = ?", sensorID)
	}
	if startDate != nil {
		query = query.Where("recorded_at >= ?", *startDate)
	}
	if endDate != nil {
		query = query.Where("recorded_at <= ?", *endDate)
	}

	err := query.Count(&totalRows).Error
	if err != nil {
		return nil, 0, err
	}

	err = query.Preload("Sensor").Order("recorded_at desc").Offset(offset).Limit(limit).Find(&telemetries).Error
	return telemetries, totalRows, err
}

// Ambil riwayat telemetri untuk export
func (r *SensorRepository) GetTelemetryForExport(sensorIDs []string, startDate, endDate *time.Time) ([]model.SensorTelemetry, error) {
	query := r.db.Model(&model.SensorTelemetry{}).Preload("Sensor")
	if len(sensorIDs) > 0 {
		query = query.Where("sensor_id IN ?", sensorIDs)
	}
	if startDate != nil {
		query = query.Where("recorded_at >= ?", *startDate)
	}
	if endDate != nil {
		query = query.Where("recorded_at <= ?", *endDate)
	}
	var telemetries []model.SensorTelemetry
	err := query.Order("recorded_at asc").Find(&telemetries).Error
	return telemetries, err
}

// Ambil daftar alarm
func (r *SensorRepository) GetAlarms(status string, limit int) ([]model.Alarm, error) {
	var alarms []model.Alarm
	if limit <= 0 {
		limit = 50
	}
	query := r.db.Preload("Sensor").Preload("SensorTelemetry").Order("triggered_at desc").Limit(limit)
	if status != "" {
		query = query.Where("status = ?", status)
	}
	err := query.Find(&alarms).Error
	return alarms, err
}

// GetActiveCriticalAlarm mengambil satu alarm kritis aktif terbaru yang belum ditugaskan kepada PIC
func (r *SensorRepository) GetUnassignedCriticalTickets() ([]model.HelpdeskTicket, error) {
	var tickets []model.HelpdeskTicket
	err := r.db.Preload("Alarm").Preload("Alarm.Sensor").Preload("Alarm.SensorTelemetry").
		Joins("JOIN alarms ON alarms.id = helpdesk_tickets.alarm_id").
		Where("alarms.alarm_level = ? AND helpdesk_tickets.assigned_to IS NULL AND helpdesk_tickets.status IN ?", model.SeverityKritis, []string{model.TicketStatusAktif, "Terbuka"}).
		Order("alarms.triggered_at DESC, alarms.id DESC").Find(&tickets).Error
	return tickets, err
}

func (r *SensorRepository) GetLatestAlarmLevel(sensorID uuid.UUID) (string, error) {
	var alarm model.Alarm
	err := r.db.Select("alarm_level").Where("sensor_id = ?", sensorID).Order("triggered_at DESC").First(&alarm).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.SeverityNormal, nil
	}
	return alarm.AlarmLevel, err
}

// Ambil alarm berdasarkan daftar ID telemetri
func (r *SensorRepository) GetAlarmsByTelemetryIDs(telemetryIDs []uuid.UUID) ([]model.Alarm, error) {
	var alarms []model.Alarm
	if len(telemetryIDs) == 0 {
		return alarms, nil
	}
	err := r.db.Where("sensor_telemetry_id IN ?", telemetryIDs).Find(&alarms).Error
	return alarms, err
}

// Buat tiket helpdesk baru
func (r *SensorRepository) CreateHelpdeskTicket(ticket *model.HelpdeskTicket) error {
	return r.db.Create(ticket).Error
}

// Cek tiket aktif untuk alarm
func (r *SensorRepository) HasActiveTicketForAlarm(alarmID string) (bool, error) {
	var count int64
	err := r.db.Model(&model.HelpdeskTicket{}).
		Where("alarm_id = ? AND status IN (?, ?)", alarmID, model.TicketStatusTerbuka, model.TicketStatusDiproses).
		Count(&count).Error
	return count > 0, err
}

// Ambil alarm aktif untuk sensor
func (r *SensorRepository) GetActiveAlarmsForSensor(sensorID string) ([]model.Alarm, error) {
	var alarms []model.Alarm
	err := r.db.Where("sensor_id = ? AND status = ?", sensorID, model.AlarmStatusAktif).Find(&alarms).Error
	return alarms, err
}

// Update data alarm
func (r *SensorRepository) UpdateAlarm(alarm *model.Alarm) error {
	return r.db.Save(alarm).Error
}

// Ambil tiket helpdesk yang belum selesai (Aktif atau Proses)
func (r *SensorRepository) GetOpenHelpdeskTickets() ([]model.HelpdeskTicket, error) {
	var tickets []model.HelpdeskTicket
	err := r.db.Preload("Alarm").
		Where("status IN ?", []string{model.TicketStatusAktif, model.TicketStatusProses}).
		Order("created_at desc").
		Find(&tickets).Error
	return tickets, err
}

type OpenTicketReminderData struct {
	TicketNumber string    `gorm:"column:ticket_number"`
	Status       string    `gorm:"column:status"`
	Title        string    `gorm:"column:title"`
	CreatedAt    time.Time `gorm:"column:created_at"`
	AlarmLevel   string    `gorm:"column:alarm_level"`
	TriggeredAt  time.Time `gorm:"column:triggered_at"`
	SensorName   string    `gorm:"column:sensor_name"`
	SensorType   string    `gorm:"column:sensor_type"`
	Unit         string    `gorm:"column:unit"`
	Value        float64   `gorm:"column:value"`
}

// Ambil tiket Aktif (Open) yang belum ditugaskan dengan level Kritis
func (r *SensorRepository) GetOpenHighSeverityTickets() ([]OpenTicketReminderData, error) {
	var results []OpenTicketReminderData
	err := r.db.Table("helpdesk_tickets").
		Select(`
			helpdesk_tickets.ticket_number,
			helpdesk_tickets.status,
			helpdesk_tickets.title,
			helpdesk_tickets.created_at,
			alarms.alarm_level,
			alarms.triggered_at,
			sensors.sensor_name,
			sensors.sensor_type,
			sensors.unit,
			COALESCE(sensor_telemetries.sensor_value, 0) as value
		`).
		Joins("JOIN alarms ON alarms.id = helpdesk_tickets.alarm_id").
		Joins("JOIN sensors ON sensors.id = alarms.sensor_id").
		Joins("LEFT JOIN sensor_telemetries ON sensor_telemetries.id = alarms.sensor_telemetry_id").
		Where("helpdesk_tickets.status IN ? AND helpdesk_tickets.assigned_to IS NULL AND alarms.alarm_level = ?",
			[]string{model.TicketStatusAktif, "Terbuka"}, model.SeverityKritis).
		Order("helpdesk_tickets.created_at asc").
		Scan(&results).Error
	return results, err
}

// Cek apakah tiket masih berstatus Aktif (Open) dan belum ditugaskan
func (r *SensorRepository) IsTicketStillOpen(ticketNumber string) (bool, error) {
	var count int64
	err := r.db.Model(&model.HelpdeskTicket{}).
		Where("ticket_number = ? AND status IN ? AND assigned_to IS NULL",
			ticketNumber, []string{model.TicketStatusAktif, "Terbuka"}).
		Count(&count).Error
	return count > 0, err
}

// Data tiket Tahap 2 yang sudah ditugaskan ke PIC namun belum dikerjakan
type AssignedTicketReminderData struct {
	TicketNumber      string     `gorm:"column:ticket_number"`
	Status            string     `gorm:"column:status"`
	CreatedAt         time.Time  `gorm:"column:created_at"`
	AssignedAt        *time.Time `gorm:"column:assigned_at"`
	ResolutionNotes   string     `gorm:"column:resolution_notes"`
	AlarmLevel        string     `gorm:"column:alarm_level"`
	TriggeredAt       time.Time  `gorm:"column:triggered_at"`
	SensorName        string     `gorm:"column:sensor_name"`
	SensorType        string     `gorm:"column:sensor_type"`
	Unit              string     `gorm:"column:unit"`
	Value             float64    `gorm:"column:value"`
	PICID             uuid.UUID  `gorm:"column:pic_id"`
	PICName           string     `gorm:"column:pic_name"`
	PICTelegramID     string     `gorm:"column:pic_telegram_id"`
	PICTelegramActive bool       `gorm:"column:pic_telegram_active"`
	PICIsActive       bool       `gorm:"column:pic_is_active"`
	AssignedByName    string     `gorm:"column:assigned_by_name"`
}

// Ambil daftar tiket Aktif yang sudah ditugaskan ke PIC namun belum ditekan tombol Kerjakan
func (r *SensorRepository) GetAssignedPendingTickets() ([]AssignedTicketReminderData, error) {
	var results []AssignedTicketReminderData
	err := r.db.Table("helpdesk_tickets").
		Select(`
			helpdesk_tickets.ticket_number,
			helpdesk_tickets.status,
			helpdesk_tickets.created_at,
			helpdesk_tickets.assigned_at,
			helpdesk_tickets.resolution_notes,
			COALESCE(alarms.alarm_level, helpdesk_tickets.severity) as alarm_level,
			COALESCE(alarms.triggered_at, helpdesk_tickets.created_at) as triggered_at,
			COALESCE(sensors.sensor_name, '') as sensor_name,
			COALESCE(sensors.sensor_type, '') as sensor_type,
			COALESCE(sensors.unit, '') as unit,
			COALESCE(sensor_telemetries.sensor_value, 0) as value,
			pic.id as pic_id,
			COALESCE(pic.nama, '') as pic_name,
			COALESCE(pic.id_telegram, '') as pic_telegram_id,
			COALESCE(pic.is_telegram_enabled, false) as pic_telegram_active,
			COALESCE(pic.is_active, false) as pic_is_active,
			COALESCE(assigner.nama, 'IT Support') as assigned_by_name
		`).
		Joins("JOIN users pic ON pic.id = helpdesk_tickets.assigned_to").
		Joins("LEFT JOIN users assigner ON assigner.id = helpdesk_tickets.assigned_by").
		Joins("LEFT JOIN alarms ON alarms.id = helpdesk_tickets.alarm_id").
		Joins("LEFT JOIN sensors ON sensors.id = alarms.sensor_id").
		Joins("LEFT JOIN sensor_telemetries ON sensor_telemetries.id = alarms.sensor_telemetry_id").
		Where("helpdesk_tickets.status IN ? AND helpdesk_tickets.assigned_to IS NOT NULL",
			[]string{model.TicketStatusAktif, "Terbuka"}).
		Order("helpdesk_tickets.assigned_at asc, helpdesk_tickets.created_at asc").
		Scan(&results).Error
	return results, err
}

// Cek apakah tiket yang sudah ditugaskan ke PIC masih menunggu tombol Kerjakan
func (r *SensorRepository) IsAssignedTicketStillPending(ticketNumber string) (bool, error) {
	var count int64
	err := r.db.Model(&model.HelpdeskTicket{}).
		Where("ticket_number = ? AND status IN ? AND assigned_to IS NOT NULL",
			ticketNumber, []string{model.TicketStatusAktif, "Terbuka"}).
		Count(&count).Error
	return count > 0, err
}

// Data tiket Tahap 3 yang sudah diberi umpan balik PIC namun belum diselesaikan
type FeedbackTicketReminderData struct {
	TicketNumber           string    `gorm:"column:ticket_number"`
	Status                 string    `gorm:"column:status"`
	Title                  string    `gorm:"column:title"`
	Description            string    `gorm:"column:description"`
	CreatedAt              time.Time `gorm:"column:created_at"`
	AlarmLevel             string    `gorm:"column:alarm_level"`
	SensorName             string    `gorm:"column:sensor_name"`
	SensorType             string    `gorm:"column:sensor_type"`
	Unit                   string    `gorm:"column:unit"`
	Value                  float64   `gorm:"column:value"`
	PICName                string    `gorm:"column:pic_name"`
	FeedbackText           string    `gorm:"column:feedback_text"`
	FeedbackAt             time.Time `gorm:"column:feedback_at"`
	AssignerTelegramID     string    `gorm:"column:assigner_telegram_id"`
	AssignerTelegramActive bool      `gorm:"column:assigner_telegram_active"`
	AssignerIsActive       bool      `gorm:"column:assigner_is_active"`
}

// Ambil daftar tiket Proses yang sudah menerima umpan balik PIC namun belum diselesaikan
func (r *SensorRepository) GetFeedbackPendingTickets() ([]FeedbackTicketReminderData, error) {
	var results []FeedbackTicketReminderData
	err := r.db.Table("helpdesk_tickets").
		Select(`
			helpdesk_tickets.ticket_number,
			helpdesk_tickets.status,
			helpdesk_tickets.title,
			helpdesk_tickets.description,
			helpdesk_tickets.created_at,
			COALESCE(alarms.alarm_level, helpdesk_tickets.severity) as alarm_level,
			COALESCE(sensors.sensor_name, '') as sensor_name,
			COALESCE(sensors.sensor_type, '') as sensor_type,
			COALESCE(sensors.unit, '') as unit,
			COALESCE(sensor_telemetries.sensor_value, 0) as value,
			COALESCE(NULLIF(TRIM(fb.actor_name), ''), NULLIF(TRIM(fb.pic_name), ''), NULLIF(TRIM(pic.nama), ''), 'Petugas PIC') as pic_name,
			COALESCE(NULLIF(TRIM(fb.description), ''), NULLIF(TRIM(fb.notes), ''), COALESCE(helpdesk_tickets.resolution_notes, '')) as feedback_text,
			fb.created_at as feedback_at,
			COALESCE(assigner.id_telegram, '') as assigner_telegram_id,
			COALESCE(assigner.is_telegram_enabled, false) as assigner_telegram_active,
			COALESCE(assigner.is_active, false) as assigner_is_active
		`).
		Joins(`JOIN (
			SELECT ticket_id, actor_name, pic_name, description, notes, created_at,
				ROW_NUMBER() OVER (PARTITION BY ticket_id ORDER BY created_at DESC, id DESC) as rn
			FROM helpdesk_ticket_histories
			WHERE action = ?
		) fb ON fb.ticket_id = helpdesk_tickets.id AND fb.rn = 1`, "Umpan balik").
		Joins("LEFT JOIN users pic ON pic.id = helpdesk_tickets.assigned_to").
		Joins("LEFT JOIN users assigner ON assigner.id = helpdesk_tickets.assigned_by AND assigner.deleted_at IS NULL").
		Joins("LEFT JOIN alarms ON alarms.id = helpdesk_tickets.alarm_id").
		Joins("LEFT JOIN sensors ON sensors.id = alarms.sensor_id").
		Joins("LEFT JOIN sensor_telemetries ON sensor_telemetries.id = alarms.sensor_telemetry_id").
		Where("helpdesk_tickets.status IN ?", []string{model.TicketStatusProses, "Diproses"}).
		Order("fb.created_at asc, helpdesk_tickets.created_at asc").
		Scan(&results).Error
	return results, err
}

// Cek apakah tiket masih berstatus Proses dan sudah memiliki umpan balik PIC
func (r *SensorRepository) IsFeedbackTicketStillPending(ticketNumber string) (bool, error) {
	var count int64
	err := r.db.Model(&model.HelpdeskTicket{}).
		Joins("JOIN helpdesk_ticket_histories fb ON fb.ticket_id = helpdesk_tickets.id AND fb.action = ?", "Umpan balik").
		Where("helpdesk_tickets.ticket_number = ? AND helpdesk_tickets.status IN ?",
			ticketNumber, []string{model.TicketStatusProses, "Diproses"}).
		Count(&count).Error
	return count > 0, err
}

// Cek apakah telemetri sensor pada waktu tertentu sudah ada
func (r *SensorRepository) CheckTelemetryExists(sensorID uuid.UUID, recordedAt time.Time) (bool, error) {
	var count int64
	err := r.db.Model(&model.SensorTelemetry{}).
		Where("sensor_id = ? AND recorded_at = ?", sensorID, recordedAt).
		Count(&count).Error
	return count > 0, err
}

// HasActiveServerAccess mengecek apakah saat ini terdapat pengguna di dalam ruang server (sudah fingerprint masuk, belum fingerprint keluar, dan belum melewati batas auto-timeout 4 jam)
func (r *SensorRepository) HasActiveServerAccess() bool {
	if r == nil || r.db == nil {
		return false
	}

	now := time.Now()
	maxDuration := time.Duration(model.ServerAccessAutoTimeoutHours) * time.Hour
	cutoff := now.Add(-maxDuration)

	// Tutup otomatis sesi menggantung yang sudah melewati batas 4 jam
	var expiredList []model.ServerAccess
	if err := r.db.Where("entry_time IS NOT NULL AND exit_time IS NULL AND entry_time <= ?", cutoff).Find(&expiredList).Error; err == nil && len(expiredList) > 0 {
		for i := range expiredList {
			if expiredList[i].EntryTime == nil {
				continue
			}
			autoExit := expiredList[i].EntryTime.Add(maxDuration)
			expiredList[i].ExitTime = &autoExit
			expiredList[i].Status = model.ServerAccessStatusCompleted
			_ = r.db.Save(&expiredList[i]).Error
		}
	}

	var count int64
	if err := r.db.Model(&model.ServerAccess{}).Where("entry_time IS NOT NULL AND exit_time IS NULL AND entry_time > ?", cutoff).Limit(1).Count(&count).Error; err != nil {
		return false
	}
	return count > 0
}

// Ambil data pengguna aktif berdasarkan Chat ID Telegram untuk autentikasi & RBAC bot
func (r *SensorRepository) GetActiveUserByTelegramID(chatID string) (*model.User, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(chatID)
	if trimmed == "" || trimmed == "-" || strings.HasPrefix(trimmed, "@") {
		return nil, nil
	}
	var user model.User
	err := r.db.Where("id_telegram = ? AND is_active = ?", trimmed, true).First(&user).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &user, nil
}

// Ambil UUID tiket helpdesk berdasarkan nomor tiket (misal TKT-05)
func (r *SensorRepository) GetTicketIDByNumber(ticketNumber string) *uuid.UUID {
	if r == nil || r.db == nil || strings.TrimSpace(ticketNumber) == "" {
		return nil
	}
	var ticket model.HelpdeskTicket
	if err := r.db.Select("id").Where("ticket_number = ?", strings.TrimSpace(ticketNumber)).First(&ticket).Error; err != nil {
		return nil
	}
	id := ticket.ID
	return &id
}

// Hitung batas awal slot 10 menit dalam zona waktu WIB (dikembalikan dalam UTC)
func ComputeTrendBucket10MWIB(at time.Time) time.Time {
	wib := time.FixedZone("WIB", 7*3600)
	local := at.In(wib)
	slotMinute := (local.Minute() / 10) * 10
	return time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), slotMinute, 0, 0, wib).UTC()
}

// Hitung batas awal slot 4 jam dalam zona waktu WIB (dikembalikan dalam UTC)
func ComputeTrendBucket4HWIB(at time.Time) time.Time {
	wib := time.FixedZone("WIB", 7*3600)
	local := at.In(wib)
	slotHour := (local.Hour() / 4) * 4
	return time.Date(local.Year(), local.Month(), local.Day(), slotHour, 0, 0, 0, wib).UTC()
}

// Hitung batas awal hari kalender dalam zona waktu WIB (dikembalikan dalam UTC)
func ComputeTrendBucketDayWIB(at time.Time) time.Time {
	wib := time.FixedZone("WIB", 7*3600)
	local := at.In(wib)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, wib).UTC()
}

// Perbarui ringkasan tren 10 menit secara atomik dari setiap pesan IoT suhu dan kelembapan
func (r *SensorRepository) RecordTrendSample(sensorID uuid.UUID, value float64, recordedAt time.Time) error {
	if r == nil || r.db == nil || sensorID == uuid.Nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return nil
	}
	if recordedAt.IsZero() {
		recordedAt = time.Now()
	}

	bucketStart := ComputeTrendBucket10MWIB(recordedAt)
	nowUTC := time.Now().UTC()
	newID := uuid.New()

	if r.db.Dialector != nil && r.db.Dialector.Name() == "postgres" {
		sql := `
			INSERT INTO sensor_trend_summaries (
				id, sensor_id, bucket_start,
				avg_value, sum_value, sample_count, updated_at
			)
			VALUES (?, ?, ?, ?, ?, 1, ?)
			ON CONFLICT (sensor_id, bucket_start) DO UPDATE SET
				sum_value    = sensor_trend_summaries.sum_value + EXCLUDED.sum_value,
				sample_count = sensor_trend_summaries.sample_count + 1,
				avg_value    = (sensor_trend_summaries.sum_value + EXCLUDED.sum_value) / (sensor_trend_summaries.sample_count + 1),
				updated_at   = EXCLUDED.updated_at
		`
		return r.db.Exec(sql, newID, sensorID, bucketStart, value, value, nowUTC).Error
	}

	// Fallback SQLite untuk unit test
	sql := `
		INSERT INTO sensor_trend_summaries (
			id, sensor_id, bucket_start,
			avg_value, sum_value, sample_count, updated_at
		)
		VALUES (?, ?, ?, ?, ?, 1, ?)
		ON CONFLICT (sensor_id, bucket_start) DO UPDATE SET
			sum_value    = sensor_trend_summaries.sum_value + excluded.sum_value,
			sample_count = sensor_trend_summaries.sample_count + 1,
			avg_value    = (sensor_trend_summaries.sum_value + excluded.sum_value) / (sensor_trend_summaries.sample_count + 1),
			updated_at   = excluded.updated_at
	`
	return r.db.Exec(sql, newID, sensorID, bucketStart, value, value, nowUTC).Error
}

// Ambil daftar ringkasan tren 10 menit untuk sekumpulan sensor dalam rentang waktu UTC
func (r *SensorRepository) GetTrendSummaries(sensorIDs []uuid.UUID, startUTC, endUTC time.Time) ([]model.SensorTrendSummary, error) {
	if r == nil || r.db == nil || len(sensorIDs) == 0 {
		return []model.SensorTrendSummary{}, nil
	}
	var rows []model.SensorTrendSummary
	err := r.db.
		Where("sensor_id IN ? AND bucket_start >= ? AND bucket_start < ?", sensorIDs, startUTC.UTC(), endUTC.UTC()).
		Order("bucket_start asc").
		Find(&rows).Error
	return rows, err
}

// Ambil ringkasan tren teragregasi sesuai unit bucket (SQL GROUP BY pushdown di PostgreSQL)
func (r *SensorRepository) GetAggregatedTrendSummaries(sensorIDs []uuid.UUID, startUTC, endUTC time.Time, bucketUnit string) ([]model.SensorTrendSummary, error) {
	if r == nil || r.db == nil || len(sensorIDs) == 0 {
		return []model.SensorTrendSummary{}, nil
	}
	if bucketUnit == model.TrendBucketUnit10Minutes || r.db.Dialector == nil || r.db.Dialector.Name() != "postgres" {
		return r.GetTrendSummaries(sensorIDs, startUTC, endUTC)
	}

	var rows []model.SensorTrendSummary
	var query string
	switch bucketUnit {
	case model.TrendBucketUnit4Hours:
		query = `
			SELECT
				sensor_id,
				(date_trunc('day', bucket_start AT TIME ZONE 'Asia/Jakarta')
					+ (FLOOR(EXTRACT(HOUR FROM bucket_start AT TIME ZONE 'Asia/Jakarta') / 4) * INTERVAL '4 hours'))
					AT TIME ZONE 'Asia/Jakarta' AS bucket_start,
				SUM(sum_value) AS sum_value,
				SUM(sample_count) AS sample_count,
				CASE WHEN SUM(sample_count) > 0 THEN SUM(sum_value) / SUM(sample_count) ELSE 0 END AS avg_value
			FROM sensor_trend_summaries
			WHERE sensor_id IN ? AND bucket_start >= ? AND bucket_start < ?
			GROUP BY sensor_id, 2
			ORDER BY 2 ASC
		`
	case model.TrendBucketUnitDay:
		query = `
			SELECT
				sensor_id,
				date_trunc('day', bucket_start AT TIME ZONE 'Asia/Jakarta') AT TIME ZONE 'Asia/Jakarta' AS bucket_start,
				SUM(sum_value) AS sum_value,
				SUM(sample_count) AS sample_count,
				CASE WHEN SUM(sample_count) > 0 THEN SUM(sum_value) / SUM(sample_count) ELSE 0 END AS avg_value
			FROM sensor_trend_summaries
			WHERE sensor_id IN ? AND bucket_start >= ? AND bucket_start < ?
			GROUP BY sensor_id, 2
			ORDER BY 2 ASC
		`
	default:
		return r.GetTrendSummaries(sensorIDs, startUTC, endUTC)
	}

	err := r.db.Raw(query, sensorIDs, startUTC.UTC(), endUTC.UTC()).Scan(&rows).Error
	return rows, err
}

// Hapus ringkasan tren lama di luar masa retensi 90 hari
func (r *SensorRepository) PurgeTrendSummariesOlderThan(cutoffUTC time.Time) (int64, error) {
	if r == nil || r.db == nil {
		return 0, nil
	}
	res := r.db.Where("bucket_start < ?", cutoffUTC.UTC()).Delete(&model.SensorTrendSummary{})
	return res.RowsAffected, res.Error
}
