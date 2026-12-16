package model

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type HelpdeskTicket struct {
	ID              uuid.UUID  `gorm:"type:uuid;primaryKey" json:"id"`
	TicketNumber    string     `gorm:"type:varchar(30);uniqueIndex;not null" json:"ticket_number"`
	AlarmID         uuid.UUID  `gorm:"type:uuid;not null;index" json:"alarm_id"`
	Alarm           *Alarm     `gorm:"foreignKey:AlarmID" json:"alarm,omitempty"`
	Severity        string     `gorm:"type:varchar(20);default:'Kritis'" json:"severity"`
	AssignedBy      *uuid.UUID `gorm:"type:uuid" json:"assigned_by"`
	AssignedTo      *uuid.UUID `gorm:"type:uuid" json:"assigned_to"`
	Title           string     `gorm:"type:varchar(255);not null" json:"title"`
	Description     string     `gorm:"type:text" json:"description"`
	Status          string     `gorm:"type:varchar(20);default:'Aktif'" json:"status"`
	ResolutionNotes string     `gorm:"type:text" json:"resolution_notes"`
	ClosedBy        *uuid.UUID `gorm:"type:uuid" json:"closed_by"`
	AssignedAt      *time.Time `json:"assigned_at"`
	HandledAt       *time.Time `json:"handled_at"`
	ClosedAt        *time.Time `json:"closed_at"`
	CreatedAt       time.Time  `gorm:"autoCreateTime" json:"created_at"`
}

func (h *HelpdeskTicket) BeforeCreate(tx *gorm.DB) (err error) {
	if h.ID == uuid.Nil {
		h.ID = uuid.New()
	}
	return
}
