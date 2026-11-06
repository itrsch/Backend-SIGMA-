package model

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// HelpdeskTicketHistory mencatat riwayat perubahan dan penugasan tiket insiden
type HelpdeskTicketHistory struct {
	ID          uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	TicketID    uuid.UUID  `gorm:"type:uuid;not null;index" json:"ticket_id"`
	Action      string     `gorm:"type:varchar(50);not null" json:"action"` // "Tiket dibuat", "Penugasan", "Penanganan", "Selesai"
	Description string     `gorm:"type:text;not null" json:"description"`   // "Tiket insiden dibuat dengan status Aktif", "Ditugaskan kepada Suhartono"
	Status      string     `gorm:"type:varchar(20);not null" json:"status"` // "Aktif", "Proses", "Selesai"
	ActorID     *uuid.UUID `gorm:"type:uuid" json:"actor_id,omitempty"`
	ActorName   string     `gorm:"type:varchar(100)" json:"created_by"`      // Nama pembuat titik riwayat (misal: "Agung Sunaryo", "Sistem")
	PICID       *uuid.UUID `gorm:"type:uuid" json:"pic_id"`                 // ID user PIC jika penugasan
	PICName     string     `gorm:"type:varchar(100)" json:"pic_name"`        // Nama PIC (misal: "Suhartono")
	Notes       string     `gorm:"type:text" json:"notes"`                  // Catatan penugasan/opsional
	CreatedAt   time.Time  `gorm:"autoCreateTime" json:"created_at"`
}

func (h *HelpdeskTicketHistory) BeforeCreate(tx *gorm.DB) (err error) {
	if h.ID == uuid.Nil {
		h.ID = uuid.New()
	}
	return
}

