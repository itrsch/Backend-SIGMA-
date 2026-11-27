package telegram

import (
	"strings"
	"testing"
	"time"

	"server-room-auth/internal/model"
)

func TestBuildAlertMessage_AllSensorsAndReminder(t *testing.T) {
	loc := time.FixedZone("WIB", 7*3600)
	ts := time.Date(2026, 11, 25, 11, 20, 0, 0, loc)

	tests := []struct {
		name           string
		sensorName     string
		value          float64
		unit           string
		severity       string
		minVal         float64
		maxVal         float64
		ticketNumber   string
		isReminder     bool
		mustContain    []string
		mustNotContain []string
	}{
		{
			name:           "Suhu Ruang Server Peringatan",
			sensorName:     "Suhu Ruang Server",
			value:          28.2,
			unit:           "°C",
			severity:       model.SeverityPeringatan,
			minVal:         27,
			maxVal:         29,
			ticketNumber:   "",
			isReminder:     false,
			mustContain:    []string{"PERINGATAN — Suhu Ruang Server", "28.2 °C", "25 Nov 2026, 11:20 WIB"},
			mustNotContain: []string{"Batas:", "Ambang Batas", "Tiket", "Judul"},
		},
		{
			name:           "Suhu Rak Server Kritis",
			sensorName:     "Suhu Rak Server",
			value:          32.5,
			unit:           "°C",
			severity:       model.SeverityKritis,
			minVal:         30,
			maxVal:         100,
			ticketNumber:   "TKT-01",
			isReminder:     false,
			mustContain:    []string{"ALARM KRITIS — Suhu Rak Server", "32.5 °C", "#TKT-01"},
			mustNotContain: []string{"Batas:", "Ambang Batas", "Judul"},
		},
		{
			name:           "Kelembapan Ruang Server Peringatan Kering",
			sensorName:     "Kelembapan Ruang Server",
			value:          35,
			unit:           "%",
			severity:       model.SeverityPeringatan,
			minVal:         30,
			maxVal:         39,
			ticketNumber:   "",
			isReminder:     false,
			mustContain:    []string{"PERINGATAN — Kelembapan Ruang Server", "Peringatan (Cenderung Kering)", "35%"},
			mustNotContain: []string{"Batas:", "Tiket"},
		},
		{
			name:           "Kelembapan Rak Server Kritis Lembap",
			sensorName:     "Kelembapan Rak Server",
			value:          75,
			unit:           "%",
			severity:       model.SeverityKritis,
			minVal:         71,
			maxVal:         100,
			ticketNumber:   "TKT-02",
			isReminder:     false,
			mustContain:    []string{"ALARM KRITIS — Kelembapan Rak Server", "Kritis (Terlalu Lembap)", "75%", "#TKT-02"},
			mustNotContain: []string{"Batas:", "%RH"},
		},
		{
			name:           "Pintu Ruang Server Peringatan",
			sensorName:     "Pintu Ruang Server",
			value:          1,
			unit:           "",
			severity:       model.SeverityPeringatan,
			minVal:         5,
			maxVal:         100,
			ticketNumber:   "",
			isReminder:     false,
			mustContain:    []string{"PERINGATAN — Pintu Ruang Server", "Pintu ruang server terbuka terlalu lama"},
			mustNotContain: []string{"1.00", "Batas:", "Tiket"},
		},
		{
			name:           "Deteksi Gerakan Kritis",
			sensorName:     "Deteksi Gerakan",
			value:          1,
			unit:           "",
			severity:       model.SeverityKritis,
			minVal:         1,
			maxVal:         1,
			ticketNumber:   "TKT-03",
			isReminder:     false,
			mustContain:    []string{"ALARM KRITIS — Deteksi Gerakan", "Terdeteksi pergerakan di ruang server", "#TKT-03"},
			mustNotContain: []string{"1.00", "Batas:"},
		},
		{
			name:           "Deteksi Getaran Kritis",
			sensorName:     "Deteksi Getaran",
			value:          1,
			unit:           "",
			severity:       model.SeverityKritis,
			minVal:         5,
			maxVal:         100,
			ticketNumber:   "TKT-04",
			isReminder:     false,
			mustContain:    []string{"ALARM KRITIS — Deteksi Getaran", "Terdeteksi getaran di ruang server", "#TKT-04"},
			mustNotContain: []string{"1.00", "Batas:"},
		},
		{
			name:           "Deteksi Asap Kritis",
			sensorName:     "Deteksi Asap",
			value:          1,
			unit:           "",
			severity:       model.SeverityKritis,
			minVal:         1,
			maxVal:         1,
			ticketNumber:   "TKT-05",
			isReminder:     false,
			mustContain:    []string{"ALARM KRITIS — Deteksi Asap", "Terdeteksi asap di ruang server", "DARURAT!", "#TKT-05"},
			mustNotContain: []string{"1.00", "Batas:"},
		},
		{
			name:           "Deteksi Kebocoran Air Kritis",
			sensorName:     "Deteksi Kebocoran Air",
			value:          1,
			unit:           "",
			severity:       model.SeverityKritis,
			minVal:         1,
			maxVal:         1,
			ticketNumber:   "TKT-06",
			isReminder:     false,
			mustContain:    []string{"ALARM KRITIS — Deteksi Kebocoran Air", "Terdeteksi kebocoran air di ruang server", "DARURAT!", "#TKT-06"},
			mustNotContain: []string{"1.00", "Batas:"},
		},
		{
			name:           "Suhu Ruang Server Kritis Berlanjut 15 Menit (Tanpa Tiket Baru)",
			sensorName:     "Suhu Ruang Server",
			value:          32,
			unit:           "°C",
			severity:       model.SeverityKritis,
			minVal:         30,
			maxVal:         100,
			ticketNumber:   "",
			isReminder:     false,
			mustContain:    []string{"ALARM KRITIS — Suhu Ruang Server", "32 °C", "25 Nov 2026, 11:20 WIB"},
			mustNotContain: []string{"Batas:", "Tiket", "PENGINGAT"},
		},
		{
			name:           "Pengingat 15 Menit Tiket Kritis Belum Ditugaskan",
			sensorName:     "Suhu Ruang Server",
			value:          32.5,
			unit:           "°C",
			severity:       model.SeverityKritis,
			minVal:         30,
			maxVal:         100,
			ticketNumber:   "TKT-01",
			isReminder:     true,
			mustContain:    []string{"PENGINGAT — Tiket #TKT-01 Belum Ditugaskan", "Suhu Ruang Server", "32.5 °C", "belum ditugaskan ke PIC"},
			mustNotContain: []string{"Batas:", "Ambang Batas", "[🔔Pengingat!]"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := BuildAlertMessage(tc.sensorName, tc.value, tc.unit, tc.severity, tc.minVal, tc.maxVal, tc.ticketNumber, ts, tc.isReminder)
			for _, sub := range tc.mustContain {
				if !strings.Contains(got, sub) {
					t.Errorf("pesan diharapkan memuat %q, namun hasilnya:\n%s", sub, got)
				}
			}
			for _, sub := range tc.mustNotContain {
				if strings.Contains(got, sub) {
					t.Errorf("pesan tidak boleh memuat %q, namun hasilnya:\n%s", sub, got)
				}
			}
		})
	}
}

func TestFilterRecipientChatIDs_RoleRestriction(t *testing.T) {
	users := []model.User{
		{Nama: "Super Admin Aktif", Role: model.RoleSuperAdmin, IDTelegram: "1001", IsActive: true, IsTelegramEnabled: true},
		{Nama: "IT Support Aktif", Role: model.RoleITSupport, IDTelegram: "1002", IsActive: true, IsTelegramEnabled: true},
		{Nama: "Security Aktif", Role: model.RoleSecurity, IDTelegram: "1003", IsActive: true, IsTelegramEnabled: true},
		{Nama: "Engineering Aktif", Role: model.RoleEngineering, IDTelegram: "1004", IsActive: true, IsTelegramEnabled: true},
		{Nama: "Manajemen Aktif", Role: model.RoleManajemen, IDTelegram: "1005", IsActive: true, IsTelegramEnabled: true},
		{Nama: "IT Support Nonaktif", Role: model.RoleITSupport, IDTelegram: "1006", IsActive: false, IsTelegramEnabled: true},
		{Nama: "Super Admin Tele Off", Role: model.RoleSuperAdmin, IDTelegram: "1007", IsActive: true, IsTelegramEnabled: false},
	}

	// Alert sensor reguler: semua role aktif dengan Telegram enabled
	allSensorRecipients := filterRecipientChatIDs(users)
	if len(allSensorRecipients) != 5 {
		t.Fatalf("penerima alert sensor diharapkan 5, didapat %d (%v)", len(allSensorRecipients), allSensorRecipients)
	}

	// Reminder tiket helpdesk: HANYA Super Admin dan IT Support yang aktif
	ticketAdminRecipients := filterRecipientChatIDs(users, model.RoleSuperAdmin, model.RoleITSupport)
	if len(ticketAdminRecipients) != 2 {
		t.Fatalf("penerima reminder tiket diharapkan 2 (Super Admin & IT Support), didapat %d (%v)", len(ticketAdminRecipients), ticketAdminRecipients)
	}
	if ticketAdminRecipients[0] != "1001" || ticketAdminRecipients[1] != "1002" {
		t.Errorf("penerima reminder tiket harus [1001 1002], didapat %v", ticketAdminRecipients)
	}
}

func TestBuildTicketAssignmentMessage(t *testing.T) {
	loc := time.FixedZone("WIB", 7*3600)
	ts := time.Date(2026, 11, 27, 9, 2, 0, 0, loc)

	// 1. Notifikasi penugasan instan dengan catatan (termasuk karakter HTML khusus)
	msgWithNotes := BuildTicketAssignmentMessage(TicketAssignmentAlertPayload{
		TicketNumber: "TKT-01",
		SensorName:   "Suhu Ruang Server",
		Value:        31,
		Unit:         "°C",
		Severity:     model.SeverityKritis,
		MinVal:       30,
		MaxVal:       100,
		AssignedBy:   "Agung Sunaryo, S.Kom",
		Notes:        "Cek AC karena suhu > 30 & < 35",
		EventTime:    ts,
	}, false)

	for _, want := range []string{
		"PENUGASAN HELPDESK — Tiket #TKT-01",
		"Suhu Ruang Server",
		"31 °C",
		"Agung Sunaryo, S.Kom",
		"27 Nov 2026, 09:02 WIB",
		"Catatan",
		"Cek AC karena suhu &gt; 30 &amp; &lt; 35",
		"tekan tombol <b>Kerjakan</b>",
	} {
		if !strings.Contains(msgWithNotes, want) {
			t.Errorf("pesan penugasan diharapkan memuat %q, hasilnya:\n%s", want, msgWithNotes)
		}
	}

	// 2. Notifikasi penugasan sensor biner tanpa catatan opsional
	msgBinaryNoNotes := BuildTicketAssignmentMessage(TicketAssignmentAlertPayload{
		TicketNumber: "TKT-02",
		SensorName:   "Deteksi Gerakan",
		Value:        1,
		Unit:         "Boolean",
		Severity:     model.SeverityKritis,
		AssignedBy:   "Nabil",
		Notes:        "   ",
		EventTime:    ts,
	}, false)

	for _, want := range []string{
		"PENUGASAN HELPDESK — Tiket #TKT-02",
		"Kondisi",
		"Terdeteksi pergerakan di ruang server",
		"Nabil",
	} {
		if !strings.Contains(msgBinaryNoNotes, want) {
			t.Errorf("pesan penugasan biner diharapkan memuat %q, hasilnya:\n%s", want, msgBinaryNoNotes)
		}
	}
	for _, forbidden := range []string{"Catatan", "1.00"} {
		if strings.Contains(msgBinaryNoNotes, forbidden) {
			t.Errorf("pesan penugasan tanpa catatan tidak boleh memuat %q, hasilnya:\n%s", forbidden, msgBinaryNoNotes)
		}
	}

	// 3. Pengingat 15 menit khusus PIC yang belum menekan tombol Kerjakan
	msgReminder := BuildTicketAssignmentMessage(TicketAssignmentAlertPayload{
		TicketNumber: "TKT-01",
		SensorName:   "Suhu Ruang Server",
		Value:        31,
		Unit:         "°C",
		Severity:     model.SeverityKritis,
		AssignedBy:   "Agung Sunaryo, S.Kom",
		Notes:        "Segera cek unit AC",
		EventTime:    ts,
	}, true)

	for _, want := range []string{
		"PENGINGAT TUGAS — Tiket #TKT-01 Belum Dikerjakan",
		"masih berstatus Aktif dan belum dikerjakan",
		"Segera cek unit AC",
	} {
		if !strings.Contains(msgReminder, want) {
			t.Errorf("pesan reminder PIC diharapkan memuat %q, hasilnya:\n%s", want, msgReminder)
		}
	}
}
