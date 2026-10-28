package model

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type AccessLog struct {
	ID               uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	SensorID         uuid.UUID  `gorm:"type:uuid;not null;index" json:"sensor_id"`
	Sensor           *Sensor    `gorm:"foreignKey:SensorID" json:"sensor,omitempty"`
	UserID           *uuid.UUID `gorm:"type:uuid;index" json:"user_id"` // Opsional (Pointer) agar bisa bernilai NULL saat ditekan via tombol exit
	User             *User      `gorm:"foreignKey:UserID" json:"user,omitempty"`
	AccessTime       time.Time  `gorm:"not null;index" json:"access_time"`
	AccessDirection  string     `gorm:"type:varchar(20);not null" json:"access_direction"`         // In / Out
	VerificationMode string     `gorm:"type:varchar(50);not null" json:"verification_mode"`        // Fingerprint / Exit Button
	Status           string     `gorm:"type:varchar(20);not null;default:'Success'" json:"status"` // Success / Denied
	CreatedAt        time.Time  `json:"created_at"`
}

func (a *AccessLog) BeforeCreate(tx *gorm.DB) (err error) {
	if a.ID == uuid.Nil {
		a.ID = uuid.New()
	}
	return
}
