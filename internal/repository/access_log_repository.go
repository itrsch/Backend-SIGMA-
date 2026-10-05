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

// GetLastEntry mencari data orang yang MASUK paling terakhir di pintu (sensor) tertentu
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

// Create menyimpan rekaman log baru ke database
func (r *AccessLogRepository) Create(log *model.AccessLog) error {
	return r.db.Create(log).Error
}

// GetAll mengambil semua log akses pintu terbaru beserta data User dan Sensor
func (r *AccessLogRepository) GetAll(limit int) ([]model.AccessLog, error) {
	var logs []model.AccessLog
	if limit <= 0 {
		limit = 50
	}
	err := r.db.Preload("User").Preload("Sensor").Order("access_time desc").Limit(limit).Find(&logs).Error
	return logs, err
}

