package model

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// AuditLog mencatat riwayat sesi aktivitas masuk (login) dan keluar (logout) pengguna
type AuditLog struct {
	ID         uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	UserID     *uuid.UUID `gorm:"type:uuid;index" json:"user_id"`
	SessionJTI *string    `gorm:"type:varchar(64);uniqueIndex;index" json:"session_jti,omitempty"`
	User       *User      `gorm:"foreignKey:UserID" json:"user,omitempty"`
	Name       string     `gorm:"type:varchar(150);not null;index" json:"name"`
	NIK        string     `gorm:"type:varchar(50);not null;index" json:"nik"`
	Role       string     `gorm:"type:varchar(50);not null;index" json:"role"`
	IPAddress  string     `gorm:"type:varchar(50);not null" json:"ip_address"`
	LoginAt    time.Time  `gorm:"type:timestamptz;not null;index" json:"login_at"`
	LogoutAt   *time.Time `gorm:"type:timestamptz" json:"logout_at"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

func (a *AuditLog) BeforeCreate(tx *gorm.DB) (err error) {
	if a.ID == uuid.Nil {
		a.ID = uuid.New()
	}
	return
}
