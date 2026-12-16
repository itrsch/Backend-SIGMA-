package model

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Sensor struct {
	ID         uuid.UUID `gorm:"type:uuid;primaryKey" json:"id"`
	SensorName string    `gorm:"type:varchar(100);not null" json:"sensor_name"`
	SensorType string    `gorm:"type:varchar(50);not null" json:"sensor_type"`
	Unit       string    `gorm:"type:varchar(30)" json:"unit"` // e.g., Celcius, %, Boolean
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func (s *Sensor) BeforeCreate(tx *gorm.DB) (err error) {
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	return
}
