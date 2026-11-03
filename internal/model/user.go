package model

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type User struct {
	ID                uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	NIK               string     `gorm:"uniqueIndex;not null" json:"nik"`
	Nama              string     `gorm:"not null" json:"nama"`
	Jabatan           string     `gorm:"default:''" json:"jabatan"`
	Unit              string     `gorm:"default:''" json:"unit"`
	TipePegawai       string     `gorm:"default:'Internal'" json:"tipe_pegawai"`
	NoHP              string     `gorm:"default:''" json:"no_hp"`
	IDTelegram        string     `gorm:"default:''" json:"id_telegram"`
	IsTelegramEnabled bool       `gorm:"default:false" json:"is_telegram_enabled"`
	PasswordHash      string     `gorm:"not null" json:"-"`
	Role              string     `gorm:"not null" json:"role"`
	SignatureURL      string     `gorm:"type:varchar(255);default:''" json:"signature_url"`
	IsActive          bool       `gorm:"default:true" json:"is_active"`
	LastLogin         *time.Time `json:"last_login,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

func (u *User) GetNIK() string {
	return u.NIK
}

// Hook generate UUID otomatis
func (u *User) BeforeCreate(tx *gorm.DB) (err error) {
	if u.ID == uuid.Nil {
		u.ID = uuid.New()
	}
	return
}
