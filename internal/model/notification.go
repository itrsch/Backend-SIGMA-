package model

import (
	"time"

	"github.com/google/uuid"
)

// Notification menyimpan 1 baris per kejadian notifikasi web (pola fan-out-on-read)
type Notification struct {
	ID           uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	Category     string     `gorm:"type:varchar(20);not null;index:idx_notif_cat_scope_created,priority:1" json:"category"`
	EventType    string     `gorm:"type:varchar(40);not null;default:'sensor_status'" json:"event_type"`
	TargetScope  string     `gorm:"type:varchar(20);not null;default:'all';index:idx_notif_cat_scope_created,priority:2" json:"target_scope"`
	TargetUserID *uuid.UUID `gorm:"type:uuid;index:idx_notif_target_user" json:"target_user_id"`
	Title        string     `gorm:"type:varchar(150);not null" json:"title"`
	Status       string     `gorm:"type:varchar(30);not null;default:''" json:"status"`
	Description  string     `gorm:"type:text;not null" json:"description"`
	SensorCode   *string    `gorm:"type:varchar(20)" json:"sensor_code"`
	TicketNumber *string    `gorm:"type:varchar(30)" json:"ticket_number"`
	ReferenceID  *uuid.UUID `gorm:"type:uuid" json:"reference_id"`
	CreatedAt    time.Time  `gorm:"not null;default:CURRENT_TIMESTAMP;index:idx_notif_created_at,sort:desc;index:idx_notif_cat_scope_created,priority:3,sort:desc" json:"created_at"`
}

func (Notification) TableName() string {
	return "notifications"
}

// NotificationRead menyimpan status dibaca secara independen per pengguna
type NotificationRead struct {
	UserID         uuid.UUID    `gorm:"type:uuid;primaryKey;index:idx_notif_reads_user_id" json:"user_id"`
	NotificationID uuid.UUID    `gorm:"type:uuid;primaryKey" json:"notification_id"`
	ReadAt         time.Time    `gorm:"not null;default:CURRENT_TIMESTAMP" json:"read_at"`
	User           User         `gorm:"foreignKey:UserID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"-"`
	Notification   Notification `gorm:"foreignKey:NotificationID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"-"`
}

func (NotificationRead) TableName() string {
	return "notification_reads"
}
