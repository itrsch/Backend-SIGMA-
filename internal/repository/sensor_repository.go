package repository

import (
	"server-room-auth/internal/model"

	"gorm.io/gorm"
)

type SensorRepository struct {
	db *gorm.DB
}

func NewSensorRepository(db *gorm.DB) *SensorRepository {
	return &SensorRepository{db: db}
}

// GetAllSensorsWithConfig mengambil semua sensor beserta konfigurasi ambang batasnya
func (r *SensorRepository) GetAllSensorsWithConfig() ([]model.Sensor, error) {
	var sensors []model.Sensor
	// Karena kita belum mengatur foreign key HasMany di model Sensor ke Configuration,
	// kita bisa mengambilnya secara terpisah atau menggunakan preload jika sudah di-set.
	// Untuk saat ini, kita ambil semua sensor saja.
	err := r.db.Find(&sensors).Error
	return sensors, err
}

// GetConfigurationsBySensorID mengambil konfigurasi aktif untuk sebuah sensor
func (r *SensorRepository) GetConfigurationsBySensorID(sensorID string) ([]model.SensorConfiguration, error) {
	var configs []model.SensorConfiguration
	err := r.db.Where("sensor_id = ? AND is_active = ?", sensorID, true).Find(&configs).Error
	return configs, err
}

// GetLatestTelemetry mengambil 1 data telemetri terbaru dari sebuah sensor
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

// GetSensorByType mencari sensor berdasarkan tipenya (e.g. TEMPERATURE, HUMIDITY, VIBRATION)
func (r *SensorRepository) GetSensorByType(sensorType string) (*model.Sensor, error) {
	var sensor model.Sensor
	err := r.db.Where("sensor_type = ?", sensorType).First(&sensor).Error
	if err != nil {
		return nil, err
	}
	return &sensor, nil
}

// GetSensorByName mencari sensor berdasarkan namanya secara eksak (e.g. "Suhu Ruangan (Depan)")
func (r *SensorRepository) GetSensorByName(sensorName string) (*model.Sensor, error) {
	var sensor model.Sensor
	err := r.db.Where("sensor_name = ?", sensorName).First(&sensor).Error
	if err != nil {
		return nil, err
	}
	return &sensor, nil
}

// SaveTelemetry menyimpan satu rekaman telemetri sensor baru ke database
func (r *SensorRepository) SaveTelemetry(telemetry *model.SensorTelemetry) error {
	return r.db.Create(telemetry).Error
}

// SaveAlarm menyimpan rekaman alarm / anomali baru
func (r *SensorRepository) SaveAlarm(alarm *model.Alarm) error {
	return r.db.Create(alarm).Error
}

// HasActiveAlarm mengecek apakah ada alarm aktif dengan level yang sama untuk sensor tersebut
func (r *SensorRepository) HasActiveAlarm(sensorID string, alarmLevel string) (bool, error) {
	var count int64
	err := r.db.Model(&model.Alarm{}).
		Where("sensor_id = ? AND alarm_level = ? AND status = 'ACTIVE'", sensorID, alarmLevel).
		Count(&count).Error
	return count > 0, err
}

// GetTelemetryHistory mengambil riwayat telemetri dengan filter sensorID opsional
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

// GetAlarms mengambil daftar alarm dengan filter status opsional
func (r *SensorRepository) GetAlarms(status string, limit int) ([]model.Alarm, error) {
	var alarms []model.Alarm
	if limit <= 0 {
		limit = 50
	}
	query := r.db.Preload("Sensor").Order("triggered_at desc").Limit(limit)
	if status != "" {
		query = query.Where("status = ?", status)
	}
	err := query.Find(&alarms).Error
	return alarms, err
}

// CreateHelpdeskTicket membuat tiket helpdesk baru
func (r *SensorRepository) CreateHelpdeskTicket(ticket *model.HelpdeskTicket) error {
	return r.db.Create(ticket).Error
}

// HasActiveTicketForAlarm mengecek apakah alarm ini sudah memiliki tiket aktif
func (r *SensorRepository) HasActiveTicketForAlarm(alarmID string) (bool, error) {
	var count int64
	err := r.db.Model(&model.HelpdeskTicket{}).
		Where("alarm_id = ? AND status IN ('OPEN', 'IN_PROGRESS')", alarmID).
		Count(&count).Error
	return count > 0, err
}

// GetActiveAlarmsForSensor mengambil semua alarm aktif untuk suatu sensor
func (r *SensorRepository) GetActiveAlarmsForSensor(sensorID string) ([]model.Alarm, error) {
	var alarms []model.Alarm
	err := r.db.Where("sensor_id = ? AND status = 'ACTIVE'", sensorID).Find(&alarms).Error
	return alarms, err
}

// UpdateAlarm memperbarui data alarm di database
func (r *SensorRepository) UpdateAlarm(alarm *model.Alarm) error {
	return r.db.Save(alarm).Error
}

// GetOpenHelpdeskTickets mengambil semua tiket helpdesk yang berstatus OPEN
func (r *SensorRepository) GetOpenHelpdeskTickets() ([]model.HelpdeskTicket, error) {
	var tickets []model.HelpdeskTicket
	err := r.db.Where("status = ?", "OPEN").Find(&tickets).Error
	return tickets, err
}



