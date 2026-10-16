package repository

import (
	"time"

	"server-room-auth/internal/model"

	"gorm.io/gorm"
)

type SensorRepository struct {
	db *gorm.DB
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
	err := r.db.Where("sensor_id = ? AND is_active = ?", sensorID, true).Find(&configs).Error
	return configs, err
}

// Ambil telemetri terbaru sensor
func (r *SensorRepository) GetLatestTelemetry(sensorID string) (*model.SensorTelemetry, error) {
	var telemetries []model.SensorTelemetry
	err := r.db.Where("sensor_id = ?", sensorID).Order("recorded_at desc").Limit(1).Find(&telemetries).Error
	if err != nil {
		return nil, err
	}
	if len(telemetries) == 0 {
		return nil, nil // Belum ada data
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

// Cek alarm aktif dengan level yang sama
func (r *SensorRepository) HasActiveAlarm(sensorID string, alarmLevel string) (bool, error) {
	var count int64
	err := r.db.Model(&model.Alarm{}).
		Where("sensor_id = ? AND alarm_level = ? AND status = 'ACTIVE'", sensorID, alarmLevel).
		Count(&count).Error
	return count > 0, err
}

// Cek keberadaan alarm aktif
func (r *SensorRepository) HasAnyActiveAlarm(sensorID string) (bool, error) {
	var count int64
	err := r.db.Model(&model.Alarm{}).
		Where("sensor_id = ? AND status = 'ACTIVE'", sensorID).
		Count(&count).Error
	return count > 0, err
}

// Cek tiket helpdesk aktif untuk sensor
func (r *SensorRepository) HasActiveTicketForSensor(sensorID string) (bool, error) {
	var count int64
	err := r.db.Model(&model.HelpdeskTicket{}).
		Joins("JOIN alarms ON alarms.id = helpdesk_tickets.alarm_id").
		Where("alarms.sensor_id = ? AND helpdesk_tickets.status IN ('OPEN', 'IN_PROGRESS')", sensorID).
		Count(&count).Error
	return count > 0, err
}

// Ambil tiket helpdesk aktif untuk sensor
func (r *SensorRepository) GetActiveTicketForSensor(sensorID string) (*model.HelpdeskTicket, error) {
	var ticket model.HelpdeskTicket
	err := r.db.Model(&model.HelpdeskTicket{}).
		Joins("JOIN alarms ON alarms.id = helpdesk_tickets.alarm_id").
		Where("alarms.sensor_id = ? AND helpdesk_tickets.status IN ('OPEN', 'IN_PROGRESS')", sensorID).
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

// Buat tiket helpdesk baru
func (r *SensorRepository) CreateHelpdeskTicket(ticket *model.HelpdeskTicket) error {
	return r.db.Create(ticket).Error
}

// Cek tiket aktif untuk alarm
func (r *SensorRepository) HasActiveTicketForAlarm(alarmID string) (bool, error) {
	var count int64
	err := r.db.Model(&model.HelpdeskTicket{}).
		Where("alarm_id = ? AND status IN ('OPEN', 'IN_PROGRESS')", alarmID).
		Count(&count).Error
	return count > 0, err
}

// Ambil alarm aktif untuk sensor
func (r *SensorRepository) GetActiveAlarmsForSensor(sensorID string) ([]model.Alarm, error) {
	var alarms []model.Alarm
	err := r.db.Where("sensor_id = ? AND status = 'ACTIVE'", sensorID).Find(&alarms).Error
	return alarms, err
}

// Update data alarm
func (r *SensorRepository) UpdateAlarm(alarm *model.Alarm) error {
	return r.db.Save(alarm).Error
}

// Ambil tiket helpdesk dengan status OPEN
func (r *SensorRepository) GetOpenHelpdeskTickets() ([]model.HelpdeskTicket, error) {
	var tickets []model.HelpdeskTicket
	err := r.db.Where("status = ?", "OPEN").Order("created_at desc").Find(&tickets).Error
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

// Ambil tiket OPEN dengan level CRITICAL atau EMERGENCY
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
		Where("helpdesk_tickets.status = 'OPEN' AND alarms.alarm_level IN ('CRITICAL', 'EMERGENCY')").
		Order("helpdesk_tickets.created_at asc").
		Scan(&results).Error
	return results, err
}

// Cek apakah tiket masih berstatus OPEN
func (r *SensorRepository) IsTicketStillOpen(ticketNumber string) (bool, error) {
	var count int64
	err := r.db.Model(&model.HelpdeskTicket{}).
		Where("ticket_number = ? AND status = 'OPEN'", ticketNumber).
		Count(&count).Error
	return count > 0, err
}




