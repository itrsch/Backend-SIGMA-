package model

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Ringkasan agregasi tren per slot 4 jam WIB dari seluruh pesan IoT suhu dan kelembapan
type SensorTrendSummary struct {
	ID          uuid.UUID `gorm:"type:uuid;primaryKey" json:"id"`
	SensorID    uuid.UUID `gorm:"type:uuid;not null;uniqueIndex:idx_sensor_trend_bucket" json:"sensor_id"`
	Sensor      *Sensor   `gorm:"foreignKey:SensorID" json:"sensor,omitempty"`
	BucketStart time.Time `gorm:"not null;uniqueIndex:idx_sensor_trend_bucket;index" json:"bucket_start"`
	BucketEnd   time.Time `gorm:"not null" json:"bucket_end"`
	AvgValue    float64   `gorm:"not null" json:"avg_value"`
	MinValue    float64   `gorm:"not null" json:"min_value"`
	MaxValue    float64   `gorm:"not null" json:"max_value"`
	SumValue    float64   `gorm:"not null" json:"sum_value"`
	SampleCount int64     `gorm:"not null" json:"sample_count"`
	UpdatedAt   time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

func (SensorTrendSummary) TableName() string {
	return "sensor_trend_summaries"
}

func (s *SensorTrendSummary) BeforeCreate(tx *gorm.DB) error {
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	return nil
}
