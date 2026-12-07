package service

import (
	"errors"
	"strings"
	"testing"
	"time"

	"server-room-auth/internal/model"
)

func TestTelegramBotService_Authorization(t *testing.T) {
	// Fail-closed jika repository nil
	botNilRepo := NewTelegramBotService(nil, nil)
	if botNilRepo.getAuthorizedUser("123456") != nil {
		t.Fatal("bot dengan repository nil wajib menolak akses (fail-closed)")
	}

	// Cek user terdaftar, tidak terdaftar, dan error database
	bot := NewTelegramBotService(nil, nil)
	bot.userLookup = func(chatID string) (*model.User, error) {
		switch chatID {
		case "1001":
			return &model.User{Nama: "Super Admin", Role: model.RoleSuperAdmin, IsActive: true}, nil
		case "1002":
			return &model.User{Nama: "Security", Role: model.RoleSecurity, IsActive: true}, nil
		case "9999":
			return nil, errors.New("db timeout")
		default:
			return nil, nil
		}
	}

	if u := bot.getAuthorizedUser("1001"); u == nil || u.Role != model.RoleSuperAdmin {
		t.Error("chat_id terdaftar aktif seharusnya diizinkan dengan profil lengkap")
	}
	if u := bot.getAuthorizedUser("1002"); u == nil || u.Role != model.RoleSecurity {
		t.Error("chat_id Security aktif seharusnya diizinkan untuk perintah umum")
	}
	if bot.getAuthorizedUser("8888") != nil {
		t.Error("chat_id orang asing seharusnya ditolak")
	}
	if bot.getAuthorizedUser("9999") != nil {
		t.Error("error database seharusnya ditolak (fail-closed)")
	}
	if bot.getAuthorizedUser("   ") != nil {
		t.Error("chat_id kosong seharusnya ditolak")
	}

	// Verifikasi format pesan penolakan akses
	rejectMsg := buildUnauthorizedMessage("8888")
	for _, want := range []string{
		"⛔ <b>AKSES DITOLAK</b>",
		"belum terdaftar sebagai staf aktif",
		"ID Telegram Anda: <code>8888</code>",
		"hubungi Super Admin atau IT Support",
	} {
		if !strings.Contains(rejectMsg, want) {
			t.Errorf("pesan penolakan diharapkan memuat %q, hasilnya:\n%s", want, rejectMsg)
		}
	}
}

func TestTelegramBotService_HelpdeskRBACAndMenu(t *testing.T) {
	// Hanya Super Admin dan IT Support yang berhak mengakses /helpdesk
	for _, role := range []string{model.RoleSuperAdmin, model.RoleITSupport} {
		if !canAccessHelpdeskCommand(role) {
			t.Errorf("role %q seharusnya berhak mengakses /helpdesk", role)
		}
		menu := buildStartMenuMessage(role)
		if !strings.Contains(menu, "/helpdesk") {
			t.Errorf("menu /start untuk role %q seharusnya menampilkan /helpdesk", role)
		}
	}

	for _, role := range []string{model.RoleSecurity, model.RoleEngineering, model.RoleManajemen, model.RoleGuest} {
		if canAccessHelpdeskCommand(role) {
			t.Errorf("role %q tidak boleh mengakses /helpdesk", role)
		}
		menu := buildStartMenuMessage(role)
		if strings.Contains(menu, "/helpdesk") {
			t.Errorf("menu /start untuk role %q tidak boleh menampilkan /helpdesk", role)
		}
		if !strings.Contains(menu, "/status") || !strings.Contains(menu, "/datasensor") {
			t.Errorf("menu /start untuk role %q harus tetap menampilkan /status dan /datasensor", role)
		}
		if !strings.Contains(menu, "Ringkasan kondisi sensor") || strings.Contains(menu, "kesehatan sensor") {
			t.Errorf("menu /start /status diharapkan bertuliskan 'Ringkasan kondisi sensor', hasilnya:\n%s", menu)
		}
	}

	forbidden := buildHelpdeskForbiddenMessage()
	for _, want := range []string{"⛔ <b>AKSES TERBATAS</b>", "/helpdesk", "Super Admin dan IT Support"} {
		if !strings.Contains(forbidden, want) {
			t.Errorf("pesan akses terbatas diharapkan memuat %q, hasilnya:\n%s", want, forbidden)
		}
	}
}

func TestTelegramBotService_DataSensorIncludesMaintenance(t *testing.T) {
	v31 := 31.0
	v24 := 24.0
	v50 := 50.0
	v62 := 62.5
	v0 := 0.0

	data := []DashboardSensorResponse{
		{SensorName: "Suhu Ruang Server", CurrentValue: &v31, Status: model.SeverityKritis, Unit: "°C"},
		{SensorName: "Suhu Rak Server", CurrentValue: &v24, Status: model.SeverityNormal, Unit: "°C"},
		{SensorName: "Kelembapan Ruang Server", CurrentValue: &v50, Status: model.SeverityNormal, Unit: "%"},
		{SensorName: "Kelembapan Rak Server", CurrentValue: &v62, Status: model.SeverityPeringatan, Unit: "%"},
		{SensorName: "Deteksi Gerakan", CurrentValue: &v0, Status: model.SeverityMaintenance, Unit: "Boolean"},
		{SensorName: "Deteksi Getaran Plafon", CurrentValue: nil, Status: model.SeverityMaintenance, Unit: "Boolean"},
		{SensorName: "Deteksi Getaran Rak", CurrentValue: nil, Status: model.SeverityMaintenance, Unit: "Boolean"},
		{SensorName: "Deteksi Asap", CurrentValue: nil, Status: model.DeviceStatusOffline, Unit: "Boolean"},
	}

	msg := buildDataSensorMessage(data)
	for _, want := range []string{
		"📈 <b>DATA PEMBACAAN SELURUH SENSOR</b>",
		"❌ Offline: 1    | ✅ Normal: 2",
		"⚠️ Peringatan: 1 | 🚨 Kritis: 1",
		"🔧 Maintenance: 3",
		"🚨 Suhu Ruang Server: 31.00 °C",
		"✅ Kelembapan Ruang Server: 50.00%",
		"⚠️ Kelembapan Rak Server: 62.50%",
		"🔧 Deteksi Gerakan: Maintenance",
		"🔧 Deteksi Getaran Plafon: Maintenance",
		"🔧 Deteksi Getaran Rak: Maintenance",
		"❌ Deteksi Asap: -",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("pesan /datasensor diharapkan memuat %q, hasilnya:\n%s", want, msg)
		}
	}

	// Pastikan /status juga memakai judul bold dan mengenali Maintenance
	statusMsg := buildStatusMessage(data)
	for _, want := range []string{
		"📊 <b>STATUS SELURUH SENSOR</b>",
		"🔧 Deteksi Gerakan: Maintenance",
	} {
		if !strings.Contains(statusMsg, want) {
			t.Errorf("pesan /status diharapkan memuat %q, hasilnya:\n%s", want, statusMsg)
		}
	}

	icon, label := formatStatusRow("Deteksi Gerakan", model.SeverityMaintenance)
	if icon != "🔧" || label != "Maintenance" {
		t.Errorf("formatStatusRow Maintenance diharapkan (🔧, Maintenance), didapat (%s, %s)", icon, label)
	}
}

func TestTelegramBotService_HelpdeskTicketFormatting(t *testing.T) {
	loc := time.FixedZone("WIB", 7*3600)
	ts := time.Date(2026, 11, 27, 9, 5, 0, 0, loc)

	ticketAktif := model.HelpdeskTicket{
		TicketNumber: "TKT-01",
		Title:        "Suhu Ruang Server Kritis",
		Status:       model.TicketStatusAktif,
		CreatedAt:    ts,
		Alarm: &model.Alarm{
			AlarmLevel: model.SeverityKritis,
			Message:    "Suhu pada ruang server mencapai 31 °C",
		},
	}

	outAktif := formatHelpdeskTicketEntry(ticketAktif, loc)
	for _, want := range []string{
		"🎫 <b>Tiket #TKT-01</b>",
		"<code>Judul  :</code> Suhu pada ruang server mencapai 31 °C",
		"<code>Status :</code> Aktif",
		"<code>Waktu  :</code> 27 Nov 2026, 09:05 WIB",
	} {
		if !strings.Contains(outAktif, want) {
			t.Errorf("format tiket aktif diharapkan memuat %q, hasilnya:\n%s", want, outAktif)
		}
	}
	if strings.Contains(outAktif, "🚨 Kritis") {
		t.Errorf("status tiket /helpdesk tidak boleh memuat emoji/severity Kritis, hasilnya:\n%s", outAktif)
	}

	ticketProses := model.HelpdeskTicket{
		TicketNumber: "TKT-02",
		Title:        "Deteksi Gerakan Kritis",
		Status:       model.TicketStatusProses,
		CreatedAt:    ts,
		Alarm: &model.Alarm{
			AlarmLevel: model.SeverityKritis,
			Message:    "Terdeteksi gerakan pada ruang server",
		},
	}

	outProses := formatHelpdeskTicketEntry(ticketProses, loc)
	for _, want := range []string{
		"🎫 <b>Tiket #TKT-02</b>",
		"<code>Judul  :</code> Terdeteksi gerakan pada ruang server",
		"<code>Status :</code> Diproses",
	} {
		if !strings.Contains(outProses, want) {
			t.Errorf("format tiket diproses diharapkan memuat %q, hasilnya:\n%s", want, outProses)
		}
	}
}

func TestTelegramBotService_CommandRoutingAndUnknownFallback(t *testing.T) {
	bot := NewTelegramBotService(nil, nil)
	bot.userLookup = func(chatID string) (*model.User, error) {
		switch chatID {
		case "1001":
			return &model.User{Nama: "Admin", Role: model.RoleSuperAdmin, IsActive: true}, nil
		case "1002":
			return &model.User{Nama: "Security", Role: model.RoleSecurity, IsActive: true}, nil
		default:
			return nil, nil
		}
	}

	var sentMessages []string
	bot.sendMessage = func(_, text string) error {
		sentMessages = append(sentMessages, text)
		return nil
	}

	// Pesan biasa tanpa prefix '/' diabaikan
	bot.handleCommand("halo min", "1001")
	if len(sentMessages) != 0 {
		t.Fatalf("pesan non-perintah seharusnya diabaikan, namun terkirim %d pesan", len(sentMessages))
	}

	// Perintah salah ketik dan bekas alias (/suhu, /helpdeskl) diarahkan ke /help
	for _, unknownCmd := range []string{"/statuss", "/suhu", "/helpdeskl", "/ngawur@sigma_bot"} {
		sentMessages = nil
		bot.handleCommand(unknownCmd, "1001")
		if len(sentMessages) != 1 || !strings.Contains(sentMessages[0], "/help") || !strings.Contains(sentMessages[0], "Perintah tidak dikenali") {
			t.Errorf("perintah %q seharusnya membalas arahan ke /help, didapat: %v", unknownCmd, sentMessages)
		}
	}

	// Perintah /HELP@bot (huruf besar + mention) tetap dikenali sebagai /help
	sentMessages = nil
	bot.handleCommand("/HELP@sigma_bot", "1001")
	if len(sentMessages) != 1 || !strings.Contains(sentMessages[0], "Ringkasan kondisi sensor") {
		t.Errorf("/HELP@sigma_bot seharusnya menampilkan menu start, didapat: %v", sentMessages)
	}

	// Non-admin memanggil /helpdesk ditolak dengan pesan akses terbatas
	sentMessages = nil
	bot.handleCommand("/helpdesk", "1002")
	if len(sentMessages) != 1 || !strings.Contains(sentMessages[0], "AKSES TERBATAS") {
		t.Errorf("non-admin /helpdesk seharusnya mendapat AKSES TERBATAS, didapat: %v", sentMessages)
	}

	// User tidak terdaftar mendapat AKSES DITOLAK
	sentMessages = nil
	bot.handleCommand("/start", "9999")
	if len(sentMessages) != 1 || !strings.Contains(sentMessages[0], "AKSES DITOLAK") {
		t.Errorf("user tak terdaftar seharusnya mendapat AKSES DITOLAK, didapat: %v", sentMessages)
	}
}
