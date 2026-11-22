package model

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// RestoreHistory mencatat riwayat aktivitas export (backup) dan import (restore) database oleh Super Admin
type RestoreHistory struct {
	ID            uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	UserID        *uuid.UUID `gorm:"type:uuid;index" json:"user_id"`
	PerformedBy   string     `gorm:"type:varchar(150);not null" json:"performed_by"`
	FileName      string     `gorm:"type:varchar(255);not null" json:"file_name"`
	FileSizeBytes int64      `gorm:"not null" json:"file_size_bytes"`
	ActionType    string     `gorm:"type:varchar(20);not null;index" json:"action_type"`
	CreatedAt     time.Time  `gorm:"index" json:"created_at"`
}

func (r *RestoreHistory) BeforeCreate(tx *gorm.DB) (err error) {
	if r.ID == uuid.Nil {
		r.ID = uuid.New()
	}
	return
}
