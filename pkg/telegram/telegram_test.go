package telegram

import (
	"errors"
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
			value:          28.25,
			unit:           "°C",
			severity:       model.SeverityPeringatan,
			minVal:         27,
			maxVal:         29,
			ticketNumber:   "",
			isReminder:     false,
			mustContain:    []string{"⚠️ <b>PERINGATAN</b>", "<code>Sensor  :</code> Suhu Ruang Server", "<code>Status  :</code> <b>Peringatan</b>", "<code>Kondisi :</code> <b>Suhu pada ruang server mencapai 28.25 °C</b>", "25 Nov 2026, 11:20 WIB"},
			mustNotContain: []string{"Batas:", "Ambang Batas", "Tiket", "Judul", "Nilai"},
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
			mustContain:    []string{"🚨 <b>ALARM KRITIS</b>", "<code>Sensor  :</code> Suhu Rak Server", "<code>Status  :</code> <b>Kritis</b>", "<code>Kondisi :</code> <b>Suhu pada rak server mencapai 32.50 °C</b>", "#TKT-01", "Segera lakukan pengecekan dan tindak lanjut di Helpdesk."},
			mustNotContain: []string{"Batas:", "Ambang Batas", "Judul", "Nilai"},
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
			mustContain:    []string{"⚠️ <b>PERINGATAN</b>", "<code>Sensor  :</code> Kelembapan Ruang Server", "<code>Status  :</code> <b>Peringatan</b>", "<code>Kondisi :</code> <b>Kelembapan pada ruang server mencapai 35.00 %</b>"},
			mustNotContain: []string{"Batas:", "Tiket", "Cenderung Kering", "Nilai"},
		},
		{
			name:           "Kelembapan Rak Server Kritis Lembap",
			sensorName:     "Kelembapan Rak Server",
			value:          75.75,
			unit:           "%",
			severity:       model.SeverityKritis,
			minVal:         71,
			maxVal:         100,
			ticketNumber:   "TKT-02",
			isReminder:     false,
			mustContain:    []string{"🚨 <b>ALARM KRITIS</b>", "<code>Sensor  :</code> Kelembapan Rak Server", "<code>Status  :</code> <b>Kritis</b>", "<code>Kondisi :</code> <b>Kelembapan pada rak server mencapai 75.75 %</b>", "#TKT-02", "Segera lakukan pengecekan dan tindak lanjut di Helpdesk."},
			mustNotContain: []string{"Batas:", "%RH", "Terlalu Lembap", "Nilai"},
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
			mustContain:    []string{"⚠️ <b>PERINGATAN</b>", "<code>Sensor  :</code> Pintu Ruang Server", "<code>Status  :</code> <b>Peringatan</b>", "<code>Kondisi :</code> <b>Pintu pada ruang server terbuka</b>"},
			mustNotContain: []string{"1.00", "Batas:", "Tiket", "terlalu lama"},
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
			mustContain:    []string{"🚨 <b>ALARM KRITIS</b>", "<code>Sensor  :</code> Deteksi Gerakan", "<code>Status  :</code> <b>Kritis</b>", "<code>Kondisi :</code> <b>Terdeteksi gerakan pada ruang server</b>", "#TKT-03", "Segera lakukan pengecekan dan tindak lanjut di Helpdesk."},
			mustNotContain: []string{"1.00", "Batas:", "pergerakan di", "keamanan"},
		},
		{
			name:           "Deteksi Getaran Plafon Kritis",
			sensorName:     "Deteksi Getaran Plafon",
			value:          1,
			unit:           "",
			severity:       model.SeverityKritis,
			minVal:         5,
			maxVal:         100,
			ticketNumber:   "TKT-04",
			isReminder:     false,
			mustContain:    []string{"🚨 <b>ALARM KRITIS</b>", "<code>Sensor  :</code> Deteksi Getaran Plafon", "<code>Status  :</code> <b>Kritis</b>", "<code>Kondisi :</code> <b>Terdeteksi getaran pada plafon ruang server</b>", "#TKT-04"},
			mustNotContain: []string{"1.00", "Batas:"},
		},
		{
			name:           "Deteksi Getaran Rak Kritis",
			sensorName:     "Deteksi Getaran Rak",
			value:          1,
			unit:           "",
			severity:       model.SeverityKritis,
			minVal:         5,
			maxVal:         100,
			ticketNumber:   "TKT-04B",
			isReminder:     false,
			mustContain:    []string{"🚨 <b>ALARM KRITIS</b>", "<code>Sensor  :</code> Deteksi Getaran Rak", "<code>Status  :</code> <b>Kritis</b>", "<code>Kondisi :</code> <b>Terdeteksi getaran pada rak server</b>", "#TKT-04B"},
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
			mustContain:    []string{"🚨 <b>ALARM KRITIS</b>", "<code>Sensor  :</code> Deteksi Asap", "<code>Status  :</code> <b>Kritis</b>", "<code>Kondisi :</code> <b>Terdeteksi asap pada ruang server</b>", "Segera lakukan pengecekan dan tindak lanjut di Helpdesk.", "#TKT-05"},
			mustNotContain: []string{"1.00", "Batas:", "DARURAT!"},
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
			mustContain:    []string{"🚨 <b>ALARM KRITIS</b>", "<code>Sensor  :</code> Deteksi Kebocoran Air", "<code>Status  :</code> <b>Kritis</b>", "<code>Kondisi :</code> <b>Terdeteksi kebocoran air pada ruang server</b>", "Segera lakukan pengecekan dan tindak lanjut di Helpdesk.", "#TKT-06"},
			mustNotContain: []string{"1.00", "Batas:", "DARURAT!"},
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
			mustContain:    []string{"🚨 <b>ALARM KRITIS</b>", "<code>Sensor  :</code> Suhu Ruang Server", "<code>Status  :</code> <b>Kritis</b>", "<code>Kondisi :</code> <b>Suhu pada ruang server mencapai 32.00 °C</b>", "25 Nov 2026, 11:20 WIB"},
			mustNotContain: []string{"Batas:", "Tiket", "PENGINGAT", "Nilai"},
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
			mustContain:    []string{"PENGINGAT — Tiket #TKT-01 Belum Ditugaskan", "<code>Sensor  :</code> Suhu Ruang Server", "<code>Status  :</code> <b>Kritis</b>", "<code>Kondisi :</code> <b>Suhu pada ruang server mencapai 32.50 °C</b>", "belum ditugaskan ke PIC"},
			mustNotContain: []string{"Batas:", "Ambang Batas", "[🔔Pengingat!]", "Nilai"},
		},
		{
			name:           "Pemulihan Normal Suhu Ruang Server Minimalis",
			sensorName:     "Suhu Ruang Server",
			value:          23.54,
			unit:           "°C",
			severity:       model.SeverityNormal,
			minVal:         0,
			maxVal:         26,
			ticketNumber:   "",
			isReminder:     false,
			mustContain:    []string{"✅ <b>KONDISI PULIH NORMAL</b>", "<code>Sensor  :</code> Suhu Ruang Server", "<code>Status  :</code> <b>Normal</b>", "<code>Kondisi :</code> <b>Suhu pada ruang server normal (23.54 °C)</b>", "25 Nov 2026, 11:20 WIB"},
			mustNotContain: []string{"Tiket", "Kondisi fisik", "verifikasi", "Helpdesk", "ALARM", "PERINGATAN", "Nilai"},
		},
		{
			name:           "Pemulihan Normal Kelembapan Ruang Server Minimalis",
			sensorName:     "Kelembapan Ruang Server",
			value:          50,
			unit:           "%",
			severity:       model.SeverityNormal,
			minVal:         0,
			maxVal:         0,
			ticketNumber:   "",
			isReminder:     false,
			mustContain:    []string{"✅ <b>KONDISI PULIH NORMAL</b>", "<code>Sensor  :</code> Kelembapan Ruang Server", "<code>Status  :</code> <b>Normal</b>", "<code>Kondisi :</code> <b>Kelembapan pada ruang server normal (50.00 %)</b>", "25 Nov 2026, 11:20 WIB"},
			mustNotContain: []string{"Tiket", "Helpdesk", "Nilai"},
		},
		{
			name:           "Pemulihan Normal Pintu Ruang Server Minimalis",
			sensorName:     "Pintu Ruang Server",
			value:          0,
			unit:           "Boolean",
			severity:       model.SeverityNormal,
			minVal:         0,
			maxVal:         4,
			ticketNumber:   "",
			isReminder:     false,
			mustContain:    []string{"✅ <b>KONDISI PULIH NORMAL</b>", "<code>Sensor  :</code> Pintu Ruang Server", "<code>Status  :</code> <b>Normal</b>", "<code>Kondisi :</code> <b>Pintu pada ruang server tertutup</b>", "25 Nov 2026, 11:20 WIB"},
			mustNotContain: []string{"Tiket", "0.00", "Kondisi fisik", "Helpdesk", "rapat"},
		},
		{
			name:           "Pemulihan Normal Deteksi Asap Minimalis",
			sensorName:     "Deteksi Asap",
			value:          0,
			unit:           "Boolean",
			severity:       model.SeverityNormal,
			minVal:         0,
			maxVal:         0,
			ticketNumber:   "",
			isReminder:     false,
			mustContain:    []string{"✅ <b>KONDISI PULIH NORMAL</b>", "<code>Sensor  :</code> Deteksi Asap", "<code>Status  :</code> <b>Normal</b>", "<code>Kondisi :</code> <b>Tidak terdeteksi asap pada ruang server</b>"},
			mustNotContain: []string{"Tiket", "0.00", "Helpdesk"},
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
		"<code>Sensor     :</code> Suhu Ruang Server",
		"<code>Status     :</code> <b>Kritis</b>",
		"<code>Kondisi    :</code> <b>Suhu pada ruang server mencapai 31.00 °C</b>",
		"Agung Sunaryo, S.Kom",
		"27 Nov 2026, 09:02 WIB",
		"Catatan",
		"Cek AC karena suhu &gt; 30 &amp; &lt; 35",
		"website SIGMA",
		"tekan tombol <b>Kerjakan</b>",
	} {
		if !strings.Contains(msgWithNotes, want) {
			t.Errorf("pesan penugasan diharapkan memuat %q, hasilnya:\n%s", want, msgWithNotes)
		}
	}
	if strings.Contains(msgWithNotes, "aplikasi SIGMA") {
		t.Errorf("pesan penugasan tidak boleh menyebut aplikasi SIGMA, hasilnya:\n%s", msgWithNotes)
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
		"<code>Sensor     :</code> Deteksi Gerakan",
		"<code>Status     :</code> <b>Kritis</b>",
		"<code>Kondisi    :</code> <b>Terdeteksi gerakan pada ruang server</b>",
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

func TestBuildTicketFeedbackMessage(t *testing.T) {
	loc := time.FixedZone("WIB", 7*3600)
	ts := time.Date(2026, 11, 30, 15, 25, 0, 0, loc)
	wantFooter := "Petugas PIC telah mengirimkan umpan balik. Mohon segera buka website SIGMA untuk meninjau dan menyelesaikan tiket ini."

	payload := TicketFeedbackAlertPayload{
		TicketNumber: "TKT-06",
		SensorName:   "Deteksi Gerakan",
		Value:        1,
		Unit:         "Boolean",
		Severity:     model.SeverityKritis,
		Status:       model.TicketStatusProses,
		PICName:      "Suhartono",
		Feedback:     "Pengecekan fisik selesai & pintu <terkunci> rapat.",
		EventTime:    ts,
	}

	// 1. Notifikasi instan saat PIC mengirim umpan balik
	msg := BuildTicketFeedbackMessage(payload, false)
	for _, want := range []string{
		"💬 <b>UMPAN BALIK HELPDESK — Tiket #TKT-06</b>",
		"<code>Sensor      :</code> Deteksi Gerakan",
		"<code>Status      :</code> <b>Diproses</b>",
		"<code>Kondisi     :</code> <b>Terdeteksi gerakan pada ruang server</b>",
		"<code>Petugas PIC :</code> Suhartono",
		"<code>Waktu       :</code> 30 Nov 2026, 15:25 WIB",
		"<code>Umpan Balik :</code> Pengecekan fisik selesai &amp; pintu &lt;terkunci&gt; rapat.",
		wantFooter,
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("pesan umpan balik instan diharapkan memuat %q, hasilnya:\n%s", want, msg)
		}
	}

	// 2. Pengingat berkala 15 menit selama tiket belum diselesaikan
	msgReminder := BuildTicketFeedbackMessage(payload, true)
	for _, want := range []string{
		"🔔 <b>PENGINGAT — Tiket #TKT-06 Belum Diselesaikan</b>",
		"<code>Sensor      :</code> Deteksi Gerakan",
		"<code>Status      :</code> <b>Diproses</b>",
		"<code>Petugas PIC :</code> Suhartono",
		"<code>Waktu       :</code> 30 Nov 2026, 15:25 WIB",
		"<code>Umpan Balik :</code> Pengecekan fisik selesai &amp; pintu &lt;terkunci&gt; rapat.",
		wantFooter,
	} {
		if !strings.Contains(msgReminder, want) {
			t.Errorf("pesan reminder umpan balik diharapkan memuat %q, hasilnya:\n%s", want, msgReminder)
		}
	}

	// 3. Status kosong otomatis menjadi Diproses
	msgEmptyStatus := BuildTicketFeedbackMessage(TicketFeedbackAlertPayload{
		TicketNumber: "TKT-07",
		SensorName:   "Suhu Ruang Server",
		Value:        31,
		Unit:         "°C",
		Severity:     model.SeverityKritis,
		Status:       "",
		PICName:      "Suhartono",
		EventTime:    ts,
	}, false)
	if !strings.Contains(msgEmptyStatus, "<code>Status      :</code> <b>Diproses</b>") {
		t.Errorf("status umpan balik default diharapkan Diproses, hasilnya:\n%s", msgEmptyStatus)
	}
}

func TestMergeUniqueChatIDs_DeduplicatesSuperAdminAndAssigner(t *testing.T) {
	// Penugas IT Support + Super Admin -> keduanya masuk tanpa duplikat
	gotIT := mergeUniqueChatIDs([]string{"1001", "1002"}, []string{"2001"})
	if strings.Join(gotIT, ",") != "1001,1002,2001" {
		t.Fatalf("diharapkan [1001 1002 2001], didapat %v", gotIT)
	}

	// Penugas adalah Super Admin sendiri -> tidak boleh terkirim ganda
	gotSame := mergeUniqueChatIDs([]string{"1001"}, []string{" 1001 "})
	if strings.Join(gotSame, ",") != "1001" {
		t.Fatalf("diharapkan [1001], didapat %v", gotSame)
	}

	// Penugas kosong atau format tidak valid -> Super Admin tetap masuk
	gotInvalid := mergeUniqueChatIDs([]string{"1001", "-", "@admin"}, []string{"", "  ", "@it", "-"})
	if strings.Join(gotInvalid, ",") != "1001" {
		t.Fatalf("diharapkan [1001], didapat %v", gotInvalid)
	}

	// Semua kosong -> nil/slice kosong
	gotEmpty := mergeUniqueChatIDs(nil, []string{""})
	if len(gotEmpty) != 0 {
		t.Fatalf("diharapkan kosong, didapat %v", gotEmpty)
	}
}

func TestSendSensorRecoveryAlert_ResetsWarningAndCriticalCooldown(t *testing.T) {
	sensorName := "Suhu Ruang Server Test Cooldown"
	warnKey := sensorName + ":" + model.SeverityPeringatan
	critKey := sensorName + ":" + model.SeverityKritis

	now := time.Now()
	cooldownMu.Lock()
	lastSentMap[warnKey] = now
	lastSentMap[critKey] = now
	cooldownMu.Unlock()
	defer func() {
		cooldownMu.Lock()
		delete(lastSentMap, warnKey)
		delete(lastSentMap, critKey)
		cooldownMu.Unlock()
	}()

	SendSensorRecoveryAlert(sensorName, 25.5, "°C")

	cooldownMu.Lock()
	_, warnExists := lastSentMap[warnKey]
	_, critExists := lastSentMap[critKey]
	cooldownMu.Unlock()

	if warnExists {
		t.Errorf("cooldown Peringatan seharusnya di-reset setelah pemulihan sah terkonfirmasi")
	}
	if critExists {
		t.Errorf("cooldown Kritis seharusnya di-reset setelah pemulihan sah terkonfirmasi")
	}
}

func TestDeliverReminderToChatIDs_PartialSuccessAdvancesSchedule(t *testing.T) {
	// Kasus 1: 1 penerima sukses, 1 penerima gagal -> harus tetap dianggap sukses agar jadwal 15 menit maju
	sent, err := deliverReminderToChatIDs(
		[]string{"5398922591", "9999999999"},
		"TKT-21",
		"test reminder",
		func(chatID, text string) error {
			if chatID == "9999999999" {
				return errors.New("HTTP 400: Bad Request: chat not found")
			}
			return nil
		},
	)
	if err != nil {
		t.Fatalf("pengiriman parsial seharusnya tidak mengembalikan error, didapat: %v", err)
	}
	if sent != 1 {
		t.Fatalf("jumlah penerima sukses diharapkan 1, didapat %d", sent)
	}

	// Kasus 2: Seluruh penerima gagal -> harus mengembalikan error agar service memicu retry backoff
	sentAllFail, errAllFail := deliverReminderToChatIDs(
		[]string{"1111111111", "2222222222"},
		"TKT-21",
		"test reminder",
		func(chatID, text string) error {
			return errors.New("HTTP 400: Bad Request: chat not found")
		},
	)
	if errAllFail == nil {
		t.Fatalf("kegagalan ke seluruh penerima seharusnya mengembalikan error")
	}
	if sentAllFail != 0 {
		t.Fatalf("jumlah penerima sukses diharapkan 0, didapat %d", sentAllFail)
	}
}
