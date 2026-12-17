package repository

import (
	"strings"
	"testing"
	"time"

	"server-room-auth/internal/model"

	"github.com/google/uuid"
)

func TestFeedbackPendingTicketsAndSingleFeedbackGuard(t *testing.T) {
	db := openTestPostgresDB(t)
	sensorRepo := NewSensorRepository(db)
	helpdeskRepo := NewHelpdeskRepository(db)

	suffix := uuid.NewString()[:8]
	assigner := model.User{
		ID:                uuid.New(),
		NIK:               "TST-IT-" + suffix,
		Nama:              "IT Penugas " + suffix,
		Role:              model.RoleITSupport,
		PasswordHash:      "x",
		IDTelegram:        "77001122",
		IsTelegramEnabled: true,
		IsActive:          true,
	}
	pic := model.User{
		ID:           uuid.New(),
		NIK:          "TST-PIC-" + suffix,
		Nama:         "PIC Uji " + suffix,
		Role:         model.RoleSecurity,
		PasswordHash: "x",
		IsActive:     true,
	}
	sensor := model.Sensor{
		ID:         uuid.New(),
		SensorName: "Deteksi Gerakan",
		SensorType: "Gerakan",
		Unit:       "Boolean",
	}
	if err := db.Create(&assigner).Error; err != nil {
		t.Fatalf("gagal insert assigner: %v", err)
	}
	if err := db.Create(&pic).Error; err != nil {
		t.Fatalf("gagal insert pic: %v", err)
	}
	if err := db.Create(&sensor).Error; err != nil {
		t.Fatalf("gagal insert sensor: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	tel := model.SensorTelemetry{
		ID:          uuid.New(),
		SensorID:    sensor.ID,
		SensorValue: 1,
		RecordedAt:  now,
	}
	alarm := model.Alarm{
		ID:                uuid.New(),
		SensorID:          sensor.ID,
		SensorTelemetryID: tel.ID,
		AlarmLevel:        model.SeverityKritis,
		Message:           "Terdeteksi gerakan pada ruang server",
		Status:            model.AlarmStatusAktif,
		TriggeredAt:       now,
	}
	ticket := model.HelpdeskTicket{
		ID:           uuid.New(),
		TicketNumber: "TKT-TST-" + suffix,
		AlarmID:      alarm.ID,
		Severity:     model.SeverityKritis,
		Title:        "Uji Umpan Balik",
		Description:  "Terdeteksi gerakan pada ruang server",
		Status:       model.TicketStatusAktif,
		CreatedAt:    now,
	}
	if err := db.Create(&tel).Error; err != nil {
		t.Fatalf("gagal insert telemetry: %v", err)
	}
	if err := db.Create(&alarm).Error; err != nil {
		t.Fatalf("gagal insert alarm: %v", err)
	}
	if err := db.Create(&ticket).Error; err != nil {
		t.Fatalf("gagal insert ticket: %v", err)
	}

	t.Cleanup(func() {
		db.Unscoped().Where("ticket_id = ?", ticket.ID).Delete(&model.HelpdeskTicketHistory{})
		db.Unscoped().Where("id = ?", ticket.ID).Delete(&model.HelpdeskTicket{})
		db.Unscoped().Where("id = ?", alarm.ID).Delete(&model.Alarm{})
		db.Unscoped().Where("id = ?", tel.ID).Delete(&model.SensorTelemetry{})
		db.Unscoped().Where("id = ?", sensor.ID).Delete(&model.Sensor{})
		db.Unscoped().Where("id IN ?", []uuid.UUID{assigner.ID, pic.ID}).Delete(&model.User{})
	})

	// 1. Tugaskan ke PIC lalu mulai kerjakan
	if _, _, err := helpdeskRepo.AssignTicket(ticket.ID, pic.ID, assigner.ID, "Cek lokasi"); err != nil {
		t.Fatalf("AssignTicket gagal: %v", err)
	}
	if _, _, err := helpdeskRepo.StartWorkingTicket(ticket.ID, pic.ID); err != nil {
		t.Fatalf("StartWorkingTicket gagal: %v", err)
	}

	// Sebelum feedback: belum masuk pending feedback
	pendingBefore, err := sensorRepo.IsFeedbackTicketStillPending(ticket.TicketNumber)
	if err != nil || pendingBefore {
		t.Fatalf("sebelum feedback harus pending=false, didapat (%v, %v)", pendingBefore, err)
	}

	// 2. Kirim feedback pertama -> harus sukses
	_, hist, err := helpdeskRepo.AddTicketFeedback(ticket.ID, pic.ID, "Pintu sudah terkunci aman.")
	if err != nil {
		t.Fatalf("AddTicketFeedback pertama gagal: %v", err)
	}

	// 3. Kirim feedback kedua -> harus ditolak oleh guard backend
	if _, _, err := helpdeskRepo.AddTicketFeedback(ticket.ID, pic.ID, "Feedback ganda"); err == nil || !strings.Contains(err.Error(), "sudah pernah dikirim") {
		t.Fatalf("AddTicketFeedback kedua harus ditolak dengan pesan duplikat, didapat: %v", err)
	}

	// 4. Verifikasi GetFeedbackPendingTickets dan IsFeedbackTicketStillPending
	pendingAfter, err := sensorRepo.IsFeedbackTicketStillPending(ticket.TicketNumber)
	if err != nil || !pendingAfter {
		t.Fatalf("setelah feedback harus pending=true, didapat (%v, %v)", pendingAfter, err)
	}

	rows, err := sensorRepo.GetFeedbackPendingTickets()
	if err != nil {
		t.Fatalf("GetFeedbackPendingTickets gagal: %v", err)
	}
	var matched []FeedbackTicketReminderData
	for _, r := range rows {
		if r.TicketNumber == ticket.TicketNumber {
			matched = append(matched, r)
		}
	}
	if len(matched) != 1 {
		t.Fatalf("diharapkan tepat 1 baris untuk %s, didapat %d", ticket.TicketNumber, len(matched))
	}
	if matched[0].PICName != pic.Nama || matched[0].FeedbackText != "Pintu sudah terkunci aman." ||
		matched[0].AssignerTelegramID != "77001122" || !matched[0].AssignerIsActive || !matched[0].AssignerTelegramActive {
		t.Fatalf("isi baris reminder feedback tidak sesuai: %+v", matched[0])
	}
	if matched[0].FeedbackAt.Sub(hist.CreatedAt).Abs() > time.Second {
		t.Fatalf("feedback_at tidak sesuai (%v vs %v)", matched[0].FeedbackAt, hist.CreatedAt)
	}

	// 5. Setelah ResolveTicket -> keluar dari pending feedback
	if _, _, err := helpdeskRepo.ResolveTicket(ticket.ID, assigner.ID); err != nil {
		t.Fatalf("ResolveTicket gagal: %v", err)
	}
	pendingDone, err := sensorRepo.IsFeedbackTicketStillPending(ticket.TicketNumber)
	if err != nil || pendingDone {
		t.Fatalf("setelah selesai harus pending=false, didapat (%v, %v)", pendingDone, err)
	}
}

func TestNotificationRepository_SuperAdminAndAssignerVisibility(t *testing.T) {
	db := openTestPostgresDB(t)
	repo := NewNotificationRepository(db)

	suffix := uuid.NewString()[:8]
	superAdmin := model.User{ID: uuid.New(), NIK: "TST-SA-" + suffix, Nama: "SA " + suffix, Role: model.RoleSuperAdmin, PasswordHash: "x", IsActive: true}
	assignerIT := model.User{ID: uuid.New(), NIK: "TST-ITA-" + suffix, Nama: "IT A " + suffix, Role: model.RoleITSupport, PasswordHash: "x", IsActive: true}
	otherIT := model.User{ID: uuid.New(), NIK: "TST-ITB-" + suffix, Nama: "IT B " + suffix, Role: model.RoleITSupport, PasswordHash: "x", IsActive: true}
	for _, u := range []*model.User{&superAdmin, &assignerIT, &otherIT} {
		if err := db.Create(u).Error; err != nil {
			t.Fatalf("gagal insert user uji: %v", err)
		}
	}

	now := time.Now().UTC()
	cutoff := now.Add(-1 * time.Hour)
	tktNum := "TKT-N-" + suffix

	// 1. Notifikasi feedback saat IT Support A yang menugaskan
	notifByIT := &model.Notification{
		ID:           uuid.New(),
		Category:     model.NotificationCategoryTicket,
		EventType:    model.NotificationEventTicketFeedback,
		TargetScope:  model.NotificationScopeSuperAdmin,
		TargetUserID: &assignerIT.ID,
		Title:        "Umpan Balik " + tktNum,
		Status:       "Diproses",
		Description:  "Selesai dicek",
		TicketNumber: &tktNum,
		CreatedAt:    now,
	}
	// 2. Notifikasi feedback saat Super Admin sendiri yang menugaskan (harus tampil tepat 1x)
	notifBySA := &model.Notification{
		ID:           uuid.New(),
		Category:     model.NotificationCategoryTicket,
		EventType:    model.NotificationEventTicketFeedback,
		TargetScope:  model.NotificationScopeSuperAdmin,
		TargetUserID: &superAdmin.ID,
		Title:        "Umpan Balik SA " + tktNum,
		Status:       "Diproses",
		Description:  "Selesai dicek SA",
		TicketNumber: &tktNum,
		CreatedAt:    now,
	}
	if err := repo.Create(notifByIT); err != nil {
		t.Fatalf("gagal simpan notifByIT: %v", err)
	}
	if err := repo.Create(notifBySA); err != nil {
		t.Fatalf("gagal simpan notifBySA: %v", err)
	}

	t.Cleanup(func() {
		db.Unscoped().Where("notification_id IN ?", []uuid.UUID{notifByIT.ID, notifBySA.ID}).Delete(&model.NotificationRead{})
		db.Unscoped().Where("id IN ?", []uuid.UUID{notifByIT.ID, notifBySA.ID}).Delete(&model.Notification{})
		db.Unscoped().Where("id IN ?", []uuid.UUID{superAdmin.ID, assignerIT.ID, otherIT.ID}).Delete(&model.User{})
	})

	saScopes := []string{model.NotificationScopeAll, model.NotificationScopeAdmin, model.NotificationScopeSuperAdmin}
	itScopes := []string{model.NotificationScopeAll, model.NotificationScopeAdmin}

	// Super Admin bisa akses keduanya dan hanya muncul masing-masing 1x
	canSA, err := repo.CanUserAccessNotification(superAdmin.ID, saScopes, notifByIT.ID, cutoff)
	if err != nil || !canSA {
		t.Fatalf("Super Admin harus bisa mengakses notifByIT (%v, %v)", canSA, err)
	}
	saRows, _, err := repo.GetUserNotifications(superAdmin.ID, saScopes, model.NotificationCategoryTicket, false, cutoff, 50)
	if err != nil {
		t.Fatalf("GetUserNotifications SA gagal: %v", err)
	}
	saHits := 0
	for _, r := range saRows {
		if r.ID == notifByIT.ID || r.ID == notifBySA.ID {
			saHits++
		}
	}
	if saHits != 2 {
		t.Fatalf("Super Admin harus melihat tepat 2 notifikasi (tanpa duplikat), didapat %d", saHits)
	}

	// IT Support A (penugas) bisa akses notifByIT, tidak bisa akses notifBySA
	if ok, err := repo.CanUserAccessNotification(assignerIT.ID, itScopes, notifByIT.ID, cutoff); err != nil || !ok {
		t.Fatalf("IT Support penugas harus bisa mengakses notifByIT (%v, %v)", ok, err)
	}
	if ok, err := repo.CanUserAccessNotification(assignerIT.ID, itScopes, notifBySA.ID, cutoff); err != nil || ok {
		t.Fatalf("IT Support penugas tidak boleh mengakses notifBySA (%v, %v)", ok, err)
	}

	// IT Support B (bukan penugas) tidak boleh mengakses keduanya
	if ok, err := repo.CanUserAccessNotification(otherIT.ID, itScopes, notifByIT.ID, cutoff); err != nil || ok {
		t.Fatalf("IT Support lain tidak boleh mengakses notifByIT (%v, %v)", ok, err)
	}

	// MarkAllAsRead untuk Super Admin berhasil dan tidak menandai milik IT Support A
	if _, err := repo.MarkAllAsRead(superAdmin.ID, saScopes, model.NotificationCategoryTicket, cutoff, now); err != nil {
		t.Fatalf("MarkAllAsRead SA gagal: %v", err)
	}
	itRows, _, err := repo.GetUserNotifications(assignerIT.ID, itScopes, model.NotificationCategoryTicket, true, cutoff, 50)
	if err != nil {
		t.Fatalf("GetUserNotifications IT A gagal: %v", err)
	}
	foundUnreadForIT := false
	for _, r := range itRows {
		if r.ID == notifByIT.ID {
			foundUnreadForIT = true
		}
	}
	if !foundUnreadForIT {
		t.Fatalf("notifByIT seharusnya masih unread untuk IT Support penugas setelah SA MarkAllAsRead")
	}
}
