package service

import (
	"testing"
	"time"

	"server-room-auth/internal/model"

	"github.com/google/uuid"
)

func TestBuildTicketFeedbackNotification(t *testing.T) {
	assignerID, picID, ticketID := uuid.New(), uuid.New(), uuid.New()
	feedbackTime := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	ticket := &model.HelpdeskTicket{
		ID: ticketID, TicketNumber: "TKT-05", AssignedBy: &assignerID, AssignedTo: &picID,
	}
	history := &model.HelpdeskTicketHistory{Description: "Sensor sudah diperiksa.", CreatedAt: feedbackTime}

	notif := buildTicketFeedbackNotification(ticket, history)
	if notif == nil || notif.TargetScope != model.NotificationScopeUser ||
		notif.TargetUserID == nil || *notif.TargetUserID != assignerID {
		t.Fatalf("notifikasi harus ditujukan khusus ke pemberi tugas: %+v", notif)
	}
	if notif.Category != model.NotificationCategoryTicket || notif.EventType != model.NotificationEventTicketFeedback ||
		notif.ReferenceID == nil || *notif.ReferenceID != ticketID ||
		notif.TicketNumber == nil || *notif.TicketNumber != ticket.TicketNumber ||
		notif.Title != "Umpan Balik Tiket Helpdesk TKT-05" ||
		notif.Status != "Diproses" || notif.Description != history.Description || !notif.CreatedAt.Equal(feedbackTime) {
		t.Fatalf("isi notifikasi umpan balik tidak sesuai: %+v", notif)
	}

	ticket.AssignedBy = nil
	if got := buildTicketFeedbackNotification(ticket, history); got != nil {
		t.Fatalf("tiket tanpa pemberi tugas tidak boleh memicu notifikasi: %+v", got)
	}
}

func TestNotification_RBACAndCategoryValidation(t *testing.T) {
	// Hanya Super Admin dan IT Support yang masuk kategori admin notifikasi tiket global
	for _, role := range []string{model.RoleSuperAdmin, model.RoleITSupport} {
		if !IsNotificationAdminRole(role) {
			t.Errorf("role %q seharusnya berhak melihat notifikasi tiket admin", role)
		}
	}
	for _, role := range []string{model.RoleEngineering, model.RoleSecurity, model.RoleManajemen, model.RoleGuest, ""} {
		if IsNotificationAdminRole(role) {
			t.Errorf("role %q tidak boleh melihat notifikasi tiket admin global", role)
		}
	}

	// Validasi normalisasi kategori
	validCases := map[string]string{
		"":          model.NotificationCategoryAll,
		"all":       model.NotificationCategoryAll,
		"ALL":       model.NotificationCategoryAll,
		"ticket":    model.NotificationCategoryTicket,
		" general ": model.NotificationCategoryGeneral,
	}
	for raw, want := range validCases {
		got, err := NormalizeNotificationCategory(raw)
		if err != nil {
			t.Errorf("kategori %q seharusnya valid, didapat error: %v", raw, err)
		}
		if got != want {
			t.Errorf("kategori %q diharapkan %q, didapat %q", raw, want, got)
		}
	}

	for _, invalid := range []string{"tiket", "umum", "sensor", "unknown"} {
		if _, err := NormalizeNotificationCategory(invalid); err == nil {
			t.Errorf("kategori tidak valid %q seharusnya mengembalikan error", invalid)
		}
	}
}

func TestNotification_Rolling28DayCutoff(t *testing.T) {
	loc := time.FixedZone("WIB", 7*3600)
	now := time.Date(2026, 11, 29, 15, 0, 0, 0, loc)
	cutoff := GetNotificationRetentionCutoff(now)

	want := time.Date(2026, 11, 1, 15, 0, 0, 0, loc)
	if !cutoff.Equal(want) {
		t.Errorf("cutoff 28 hari dari 29 Nov diharapkan %v, didapat %v", want, cutoff)
	}
	if model.NotificationRetentionDays != 28 {
		t.Errorf("NotificationRetentionDays harus 28, didapat %d", model.NotificationRetentionDays)
	}
}

func TestNotification_BuildPayloadsMatchMockup(t *testing.T) {
	now := time.Date(2026, 11, 28, 15, 10, 0, 0, time.FixedZone("WIB", 7*3600))
	sensorID := uuid.New()
	sensor := &model.Sensor{
		ID:         sensorID,
		SensorName: "Suhu Ruang Server",
		SensorType: "Suhu",
		Unit:       "°C",
	}

	// 1. Notifikasi Umum / Sensor (Normal, Peringatan, Kritis)
	nNormal := BuildSensorNotification(sensor, model.SeverityNormal, "Suhu pada ruang server normal", now)
	if nNormal == nil {
		t.Fatal("notifikasi sensor normal tidak boleh nil")
	}
	if nNormal.Category != model.NotificationCategoryGeneral {
		t.Errorf("category diharapkan general, didapat %q", nNormal.Category)
	}
	if nNormal.TargetScope != model.NotificationScopeAll {
		t.Errorf("target_scope sensor diharapkan all, didapat %q", nNormal.TargetScope)
	}
	if nNormal.Title != "Suhu Ruang Server" || nNormal.Status != "Normal" || nNormal.Description != "Suhu pada ruang server normal" {
		t.Errorf("isi notifikasi normal tidak sesuai mockup: %+v", nNormal)
	}
	if nNormal.SensorCode == nil || *nNormal.SensorCode != "SHU-01" {
		t.Errorf("sensor_code diharapkan SHU-01, didapat %v", nNormal.SensorCode)
	}
	if nNormal.ReferenceID == nil || *nNormal.ReferenceID != sensorID {
		t.Errorf("reference_id diharapkan UUID sensor")
	}

	// 2. Notifikasi Tiket Helpdesk (Dibuat / Diproses / Selesai)
	ticketID := uuid.New()
	events := []struct {
		action        string
		displayStatus string
		wantTitle     string
	}{
		{"Dibuat", model.TicketStatusAktif, "Tiket Helpdesk TKT-05 Dibuat"},
		{"Diproses", "Diproses", "Tiket Helpdesk TKT-05 Diproses"},
		{"Selesai", model.TicketStatusSelesai, "Tiket Helpdesk TKT-05 Selesai"},
	}

	for _, ev := range events {
		nTicket := BuildTicketNotification(&ticketID, "TKT-05", ev.action, ev.displayStatus, "Suhu Ruang Server", "Suhu pada ruang server mencapai 30 °C", now)
		if nTicket == nil {
			t.Fatalf("notifikasi tiket %q tidak boleh nil", ev.action)
		}
		if nTicket.Category != model.NotificationCategoryTicket {
			t.Errorf("category diharapkan ticket, didapat %q", nTicket.Category)
		}
		if nTicket.TargetScope != model.NotificationScopeAdmin {
			t.Errorf("target_scope tiket global diharapkan admin, didapat %q", nTicket.TargetScope)
		}
		if nTicket.Title != ev.wantTitle {
			t.Errorf("title diharapkan %q, didapat %q", ev.wantTitle, nTicket.Title)
		}
		if nTicket.Status != ev.displayStatus {
			t.Errorf("status diharapkan %q, didapat %q", ev.displayStatus, nTicket.Status)
		}
		if nTicket.Description != "Suhu pada ruang server mencapai 30 °C" {
			t.Errorf("description tidak sesuai: %q", nTicket.Description)
		}
		if nTicket.TicketNumber == nil || *nTicket.TicketNumber != "TKT-05" {
			t.Errorf("ticket_number diharapkan TKT-05")
		}
		if nTicket.SensorCode == nil || *nTicket.SensorCode != "SHU-01" {
			t.Errorf("sensor_code tiket diharapkan SHU-01")
		}
		if nTicket.ReferenceID == nil || *nTicket.ReferenceID != ticketID {
			t.Errorf("reference_id tiket diharapkan UUID tiket")
		}
	}
}

func TestNotification_LimitNormalization(t *testing.T) {
	// Verifikasi batas jumlah item: 0/negatif -> tampil semua (scroll 28 hari), 6 -> popover, >500 -> cap 500
	cases := []struct {
		in   int
		want int
	}{
		{-5, 0},
		{0, 0},
		{6, 6},
		{500, 500},
		{999, 500},
	}
	for _, tc := range cases {
		if got := NormalizeNotificationLimit(tc.in); got != tc.want {
			t.Errorf("NormalizeNotificationLimit(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestNotification_PICTicketAssignmentPayload(t *testing.T) {
	now := time.Date(2026, 11, 28, 15, 3, 0, 0, time.FixedZone("WIB", 7*3600))
	ticketID := uuid.New()
	picID := uuid.New()
	ticketNumber := "TKT-01"
	sensorName := "Deteksi Asap"
	description := "Terdeteksi asap pada ruang server"

	notif := BuildPICTicketAssignmentNotification(&ticketID, ticketNumber, picID, sensorName, description, now)
	if notif == nil {
		t.Fatal("notifikasi penugasan PIC tidak boleh nil")
	}

	if notif.Category != model.NotificationCategoryTicket {
		t.Errorf("category diharapkan %q, didapat %q", model.NotificationCategoryTicket, notif.Category)
	}
	if notif.TargetScope != model.NotificationScopeUser {
		t.Errorf("target_scope diharapkan %q, didapat %q", model.NotificationScopeUser, notif.TargetScope)
	}
	if notif.TargetUserID == nil || *notif.TargetUserID != picID {
		t.Errorf("target_user_id diharapkan %v, didapat %v", picID, notif.TargetUserID)
	}
	wantTitle := "Tiket Helpdesk TKT-01 Ditugaskan Kepada Anda"
	if notif.Title != wantTitle {
		t.Errorf("title diharapkan %q, didapat %q", wantTitle, notif.Title)
	}
	if notif.Status != model.TicketStatusAktif {
		t.Errorf("status diharapkan %q, didapat %q", model.TicketStatusAktif, notif.Status)
	}
	if notif.Description != description {
		t.Errorf("description diharapkan %q, didapat %q", description, notif.Description)
	}
	if notif.SensorCode == nil || *notif.SensorCode != "SMK-01" {
		t.Errorf("sensor_code diharapkan SMK-01, didapat %v", notif.SensorCode)
	}
	if notif.TicketNumber == nil || *notif.TicketNumber != ticketNumber {
		t.Errorf("ticket_number diharapkan %q, didapat %v", ticketNumber, notif.TicketNumber)
	}
	if notif.ReferenceID == nil || *notif.ReferenceID != ticketID {
		t.Errorf("reference_id diharapkan %v, didapat %v", ticketID, notif.ReferenceID)
	}
}

func TestNotification_CleanTelemetryDescription(t *testing.T) {
	testCases := []struct {
		input string
		want  string
	}{
		{
			input: "Terdeteksi kebocoran air pada ruang server. Harap segera ditindaklanjuti.",
			want:  "Terdeteksi kebocoran air pada ruang server",
		},
		{
			input: "Terdeteksi asap pada ruang server Harap segera ditindaklanjuti.",
			want:  "Terdeteksi asap pada ruang server",
		},
		{
			input: "Suhu pada ruang server mencapai 30 °C",
			want:  "Suhu pada ruang server mencapai 30 °C",
		},
		{
			input: "  Pintu ruang server terbuka selama 5 menit. Harap segera ditindaklanjuti.  ",
			want:  "Pintu ruang server terbuka selama 5 menit",
		},
	}

	for _, tc := range testCases {
		got := cleanTelemetryDescription(tc.input)
		if got != tc.want {
			t.Errorf("cleanTelemetryDescription(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestNotification_PersonalActivityPayloads(t *testing.T) {
	now := time.Date(2026, 11, 28, 15, 5, 0, 0, time.FixedZone("WIB", 7*3600))
	actorID := uuid.New()
	refID := uuid.New()
	shuCode := "SHU-01"

	// 1. actorID kosong (uuid.Nil) wajib mengembalikan nil (anti orphan personal notification)
	if nNil := BuildPersonalActivityNotification(uuid.Nil, model.NotificationEventRestoreExported, "Export Berhasil", "Data Restore berhasil diexport.", nil, nil, now); nNil != nil {
		t.Fatalf("actorID uuid.Nil harus mengembalikan nil, didapat %+v", nNil)
	}

	// 2. Verifikasi seluruh pola pesan aktivitas personal sesuai mockup
	cases := []struct {
		eventType string
		title     string
		desc      string
		code      *string
		ref       *uuid.UUID
	}{
		{model.NotificationEventUserCreated, "Pengguna Baru Ditambahkan", "Akun “Angga Prahanian Syah” berhasil ditambahkan ke sistem.", nil, &refID},
		{model.NotificationEventUserUpdated, "Pengguna Berhasil Diubah", "Akun “Angga Prahanian Syah” berhasil diubah.", nil, &refID},
		{model.NotificationEventUserDeleted, "Pengguna Berhasil Dihapus", "Akun “Angga Prahanian Syah” berhasil dihapus dari sistem.", nil, &refID},
		{model.NotificationEventThresholdUpdated, "Threshold Berhasil Diubah", "Threshold sensor suhu ruang server berhasil diubah.", &shuCode, &refID},
		{model.NotificationEventSensorExported, "Export Berhasil", "Data Riwayat Sensor berhasil diexport.", nil, nil},
		{model.NotificationEventReportExported, "Export Berhasil", "Data Report berhasil diexport.", nil, nil},
		{model.NotificationEventHelpdeskExported, "Export Berhasil", "Data Helpdesk berhasil diexport.", nil, nil},
		{model.NotificationEventServerAccessExport, "Export Berhasil", "Data Server Access berhasil diexport.", nil, nil},
		{model.NotificationEventRestoreExported, "Export Berhasil", "Data Restore berhasil diexport.", nil, nil},
		{model.NotificationEventRestoreImported, "Import Berhasil", "Data Restore berhasil diimport.", nil, nil},
	}

	for _, tc := range cases {
		n := BuildPersonalActivityNotification(actorID, tc.eventType, tc.title, tc.desc, tc.code, tc.ref, now)
		if n == nil {
			t.Fatalf("notifikasi aktivitas %q tidak boleh nil", tc.eventType)
		}
		if n.Category != model.NotificationCategoryGeneral {
			t.Errorf("[%s] category diharapkan general, didapat %q", tc.eventType, n.Category)
		}
		if n.EventType != tc.eventType {
			t.Errorf("[%s] event_type diharapkan %q, didapat %q", tc.eventType, tc.eventType, n.EventType)
		}
		if n.TargetScope != model.NotificationScopeUser {
			t.Errorf("[%s] target_scope diharapkan user, didapat %q", tc.eventType, n.TargetScope)
		}
		if n.TargetUserID == nil || *n.TargetUserID != actorID {
			t.Errorf("[%s] target_user_id diharapkan %v, didapat %v", tc.eventType, actorID, n.TargetUserID)
		}
		if n.Status != "" {
			t.Errorf("[%s] status aktivitas personal wajib kosong, didapat %q", tc.eventType, n.Status)
		}
		if n.Title != tc.title || n.Description != tc.desc {
			t.Errorf("[%s] title/description tidak cocok: %q | %q", tc.eventType, n.Title, n.Description)
		}
	}
}
