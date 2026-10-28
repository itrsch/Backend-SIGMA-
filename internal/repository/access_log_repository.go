package repository

import (
	"server-room-auth/internal/model"

	"gorm.io/gorm"
)

type AccessLogRepository struct {
	db *gorm.DB
}

func NewAccessLogRepository(db *gorm.DB) *AccessLogRepository {
	return &AccessLogRepository{db: db}
}

// Ambil riwayat akses masuk terakhir
func (r *AccessLogRepository) GetLastEntry(sensorID string) (*model.AccessLog, error) {
	var log model.AccessLog
	err := r.db.Where("sensor_id = ? AND access_direction = ?", sensorID, "In").
		Order("access_time desc").
		First(&log).Error

	if err != nil {
		return nil, err
	}
	return &log, nil
}

// Simpan log akses pintu
func (r *AccessLogRepository) Create(log *model.AccessLog) error {
	return r.db.Create(log).Error
}

// Ambil semua log akses pintu
func (r *AccessLogRepository) GetAll(limit int) ([]model.AccessLog, error) {
	var logs []model.AccessLog
	if limit <= 0 {
		limit = 50
	}
	err := r.db.Preload("User").Preload("Sensor").Order("access_time desc").Limit(limit).Find(&logs).Error
	return logs, err
}

// Ambil semua log audit aktivitas sistem
func (r *AccessLogRepository) GetAuditLogs(limit int) ([]model.AuditLog, error) {
	var logs []model.AuditLog
	if limit <= 0 {
		limit = 50
	}
	err := r.db.Order("created_at desc").Limit(limit).Find(&logs).Error
	return logs, err
}
