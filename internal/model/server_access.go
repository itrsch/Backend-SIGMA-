package model

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type ServerAccess struct {
	ID               uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	UserID           uuid.UUID  `gorm:"type:uuid;not null;index" json:"user_id"`
	User             *User      `gorm:"foreignKey:UserID" json:"user,omitempty"`
	NIK              string     `gorm:"type:varchar(50);not null;index" json:"nik"`
	Purpose          *string    `gorm:"type:varchar(150)" json:"purpose"`
	EntryTime        *time.Time `gorm:"index" json:"entry_time"`
	ExitTime         *time.Time `gorm:"index" json:"exit_time"`
	ExpiresAt        *time.Time `gorm:"index" json:"expires_at"`
	VerificationMode string     `gorm:"type:varchar(50);default:'HIKVision'" json:"verification_mode"`
	Status           string     `gorm:"type:varchar(30);not null;default:'Sedang Berlangsung'" json:"status"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

func (s *ServerAccess) BeforeCreate(tx *gorm.DB) (err error) {
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	return
}
