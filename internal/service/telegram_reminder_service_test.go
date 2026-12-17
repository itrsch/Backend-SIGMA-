package service

import (
	"testing"
	"time"
)

func TestTelegramReminderService_ThreeStageStateTransition(t *testing.T) {
	svc := NewTelegramReminderService(nil, nil)

	createdAt := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	assignedAt := time.Date(2026, 11, 27, 9, 14, 0, 0, time.UTC)
	feedbackAt := time.Date(2026, 11, 27, 9, 30, 0, 0, time.UTC)

	// 1. Tahap 1: Tiket baru terdaftar untuk Admin (Super Admin & IT Support)
	svc.RegisterActiveTicket("TKT-01", "Suhu Ruang Server", 31.0, "°C", "Kritis", 30, 100, createdAt)

	svc.lastSentMu.Lock()
	_, hasAdmin := svc.lastSentMap[reminderPrefixAdmin+"TKT-01"]
	_, hasPIC := svc.lastSentMap[reminderPrefixPIC+"TKT-01"]
	_, hasFeedback := svc.lastSentMap[reminderPrefixFeedback+"TKT-01"]
	svc.lastSentMu.Unlock()

	if !hasAdmin || hasPIC || hasFeedback {
		t.Fatalf("Tahap 1 hanya boleh mendaftarkan admin:TKT-01 (admin=%v, pic=%v, feedback=%v)", hasAdmin, hasPIC, hasFeedback)
	}

	// 2. Transisi ke Tahap 2: Admin menugaskan PIC -> tracking Admin dihapus, tracking PIC dimulai dari assignedAt
	svc.RegisterAssignedTicket("TKT-01", assignedAt)

	svc.lastSentMu.Lock()
	_, hasAdmin = svc.lastSentMap[reminderPrefixAdmin+"TKT-01"]
	picLastSent, hasPIC := svc.lastSentMap[reminderPrefixPIC+"TKT-01"]
	svc.lastSentMu.Unlock()

	if hasAdmin || !hasPIC || !picLastSent.Equal(assignedAt) {
		t.Fatalf("Tahap 2 tidak valid (hasAdmin=%v, hasPIC=%v, picLastSent=%v)", hasAdmin, hasPIC, picLastSent)
	}

	// 3. PIC menekan tombol Kerjakan -> seluruh tracking sementara dibersihkan
	svc.ClearTicketReminder("TKT-01")

	svc.lastSentMu.Lock()
	_, hasAdmin = svc.lastSentMap[reminderPrefixAdmin+"TKT-01"]
	_, hasPIC = svc.lastSentMap[reminderPrefixPIC+"TKT-01"]
	svc.lastSentMu.Unlock()

	if hasAdmin || hasPIC {
		t.Fatalf("tracking reminder harus bersih saat PIC mulai mengerjakan tiket")
	}

	// 4. Transisi ke Tahap 3: PIC mengirim umpan balik -> tracking feedback:TKT-01 aktif dari feedbackAt
	svc.RegisterFeedbackTicket("", feedbackAt)
	svc.RegisterFeedbackTicket("TKT-01", feedbackAt)

	svc.lastSentMu.Lock()
	_, hasEmpty := svc.lastSentMap[reminderPrefixFeedback]
	fbLastSent, hasFeedback := svc.lastSentMap[reminderPrefixFeedback+"TKT-01"]
	svc.lastSentMu.Unlock()

	if hasEmpty {
		t.Fatalf("nomor tiket kosong tidak boleh didaftarkan ke tracking feedback")
	}
	if !hasFeedback || !fbLastSent.Equal(feedbackAt) {
		t.Fatalf("Tahap 3 tidak valid (hasFeedback=%v, fbLastSent=%v, want=%v)", hasFeedback, fbLastSent, feedbackAt)
	}

	// 5. Super Admin/Penugas menekan tombol Selesai -> tracking feedback dibersihkan
	svc.ClearTicketReminder("TKT-01")

	svc.lastSentMu.Lock()
	_, hasAdmin = svc.lastSentMap[reminderPrefixAdmin+"TKT-01"]
	_, hasPIC = svc.lastSentMap[reminderPrefixPIC+"TKT-01"]
	_, hasFeedback = svc.lastSentMap[reminderPrefixFeedback+"TKT-01"]
	svc.lastSentMu.Unlock()

	if hasAdmin || hasPIC || hasFeedback {
		t.Fatalf("seluruh tracking reminder harus bersih setelah tiket selesai (admin=%v, pic=%v, feedback=%v)", hasAdmin, hasPIC, hasFeedback)
	}
}

func TestTelegramReminderService_BackoffLastSent(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 15, 0, 0, time.UTC)

	// Interval 15 menit: saat gagal total, retry berikutnya harus tertahan 5 menit (bukan 30 detik)
	svc := &TelegramReminderService{interval: 15 * time.Minute}
	ts := svc.backoffLastSent(now)

	if now.Add(4*time.Minute).Sub(ts) >= svc.interval {
		t.Fatalf("retry seharusnya masih ditahan sebelum 5 menit")
	}
	if now.Add(5*time.Minute).Sub(ts) < svc.interval {
		t.Fatalf("retry seharusnya sudah boleh jalan tepat setelah 5 menit")
	}

	// Interval <= 5 menit: gunakan waktu penuh interval
	shortSvc := &TelegramReminderService{interval: 3 * time.Minute}
	shortTS := shortSvc.backoffLastSent(now)
	if !shortTS.Equal(now) {
		t.Fatalf("untuk interval <= 5 menit, backoffLastSent diharapkan sama dengan now (%v), didapat %v", now, shortTS)
	}
}
