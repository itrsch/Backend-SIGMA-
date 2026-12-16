package model

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type User struct {
	ID                uuid.UUID      `gorm:"type:uuid;primaryKey" json:"id"`
	NIK               string         `gorm:"type:varchar(50);not null" json:"nik"`
	Nama              string         `gorm:"type:varchar(150);not null" json:"name"`
	Jabatan           string         `gorm:"type:varchar(100);default:''" json:"position"`
	Unit              string         `gorm:"type:varchar(100);default:''" json:"unit"`
	TipePegawai       string         `gorm:"type:varchar(20);default:'Internal'" json:"employee_type"`
	NoHP              string         `gorm:"type:varchar(30);default:''" json:"phone_number"`
	IDTelegram        string         `gorm:"type:varchar(50);default:''" json:"id_telegram"`
	IsTelegramEnabled bool           `gorm:"default:false" json:"is_telegram_enabled"`
	PasswordHash      string         `gorm:"type:varchar(255);not null" json:"-"`
	Role              string         `gorm:"type:varchar(50);not null" json:"role"`
	SignatureURL      string         `gorm:"type:varchar(255);default:''" json:"signature_url"`
	IsActive          bool           `gorm:"default:true" json:"is_active"`
	LastLogin         *time.Time     `json:"last_login"`
	CreatedAt         time.Time      `json:"created_at"`
	UpdatedAt         time.Time      `json:"updated_at"`
	DeletedAt         gorm.DeletedAt `gorm:"index" json:"-"`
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
