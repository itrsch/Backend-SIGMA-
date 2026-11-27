package service

import (
	"testing"
	"time"
)

func TestTelegramReminderService_TwoStageStateTransition(t *testing.T) {
	svc := NewTelegramReminderService(nil, nil)

	createdAt := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	assignedAt := time.Date(2026, 11, 27, 9, 14, 0, 0, time.UTC)

	// 1. Tahap 1: Tiket baru terdaftar untuk Admin (Super Admin & IT Support)
	svc.RegisterActiveTicket("TKT-01", "Suhu Ruang Server", 31.0, "°C", "Kritis", 30, 100, createdAt)

	svc.lastSentMu.Lock()
	_, hasAdmin := svc.lastSentMap[reminderPrefixAdmin+"TKT-01"]
	_, hasPIC := svc.lastSentMap[reminderPrefixPIC+"TKT-01"]
	svc.lastSentMu.Unlock()

	if !hasAdmin {
		t.Fatalf("Tahap 1 harus mendaftarkan tracking admin:TKT-01")
	}
	if hasPIC {
		t.Fatalf("Tahap 1 tidak boleh mendaftarkan tracking pic:TKT-01")
	}

	// 2. Transisi ke Tahap 2: Admin menugaskan PIC -> tracking Admin dihapus, tracking PIC dimulai dari assignedAt
	svc.RegisterAssignedTicket("TKT-01", assignedAt)

	svc.lastSentMu.Lock()
	_, hasAdmin = svc.lastSentMap[reminderPrefixAdmin+"TKT-01"]
	picLastSent, hasPIC := svc.lastSentMap[reminderPrefixPIC+"TKT-01"]
	svc.lastSentMu.Unlock()

	if hasAdmin {
		t.Fatalf("tracking Tahap 1 (admin:TKT-01) harus langsung dihapus saat tiket ditugaskan ke PIC")
	}
	if !hasPIC {
		t.Fatalf("tracking Tahap 2 (pic:TKT-01) harus aktif setelah penugasan")
	}
	if !picLastSent.Equal(assignedAt) {
		t.Fatalf("baseline timer PIC harus sama dengan assignedAt (%v), didapat %v", assignedAt, picLastSent)
	}

	// 3. Tahap 3: PIC menekan tombol Kerjakan -> seluruh tracking reminder dibersihkan
	svc.ClearTicketReminder("TKT-01")

	svc.lastSentMu.Lock()
	_, hasAdmin = svc.lastSentMap[reminderPrefixAdmin+"TKT-01"]
	_, hasPIC = svc.lastSentMap[reminderPrefixPIC+"TKT-01"]
	svc.lastSentMu.Unlock()

	if hasAdmin || hasPIC {
		t.Fatalf("seluruh tracking reminder harus bersih setelah PIC mulai mengerjakan tiket")
	}
}
