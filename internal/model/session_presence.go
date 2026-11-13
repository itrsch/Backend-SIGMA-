package model

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// SessionPresence mencatat kehadiran setiap tab/jendela browser yang aktif dalam satu sesi pengguna
type SessionPresence struct {
	ID         uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	SessionJTI string     `gorm:"type:varchar(64);not null;index:idx_presence_session_tab,unique" json:"session_jti"`
	TabID      uuid.UUID  `gorm:"type:uuid;not null;index:idx_presence_session_tab,unique" json:"tab_id"`
	LastSeenAt time.Time  `gorm:"type:timestamptz;not null;index:idx_presence_last_seen" json:"last_seen_at"`
	ClosedAt   *time.Time `gorm:"type:timestamptz" json:"closed_at"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

func (s *SessionPresence) BeforeCreate(tx *gorm.DB) (err error) {
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	return
}

