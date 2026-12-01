package service

import (
	"encoding/json"
	"fmt"
	"html"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"server-room-auth/internal/config"
	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"
	"server-room-auth/pkg/telegram"
)

type updateResponse struct {
	OK     bool `json:"ok"`
	Result []struct {
		UpdateID int `json:"update_id"`
		Message  struct {
			MessageID int `json:"message_id"`
			Chat      struct {
				ID int64 `json:"id"`
			} `json:"chat"`
			Text string `json:"text"`
		} `json:"message"`
	} `json:"result"`
}

type TelegramBotService struct {
	sensorService *SensorService
	sensorRepo    *repository.SensorRepository
	userLookup    func(chatID string) (*model.User, error)
	stopChan      chan struct{}
}

func NewTelegramBotService(sensorService *SensorService, sensorRepo *repository.SensorRepository) *TelegramBotService {
	return &TelegramBotService{
		sensorService: sensorService,
		sensorRepo:    sensorRepo,
		stopChan:      make(chan struct{}),
	}
}

// Ambil profil pengguna aktif berdasarkan Chat ID untuk autentikasi & RBAC bot (fail-closed)
func (s *TelegramBotService) getAuthorizedUser(chatID string) *model.User {
	trimmed := strings.TrimSpace(chatID)
	if trimmed == "" {
		return nil
	}
	if s.userLookup != nil {
		u, err := s.userLookup(trimmed)
		if err != nil {
			return nil
		}
		return u
	}
	if s.sensorRepo == nil {
		return nil
	}
	u, err := s.sensorRepo.GetActiveUserByTelegramID(trimmed)
	if err != nil {
		log.Printf("[TELEGRAM] Gagal verifikasi chat_id=%s: %v", trimmed, err)
		return nil
	}
	return u
}

// Cek apakah role pengguna berhak mengakses perintah /helpdesk (khusus Super Admin & IT Support)
func canAccessHelpdeskCommand(role string) bool {
	r := strings.TrimSpace(role)
	return strings.EqualFold(r, model.RoleSuperAdmin) || strings.EqualFold(r, model.RoleITSupport)
}

func (s *TelegramBotService) StartBotListener() {
	token := config.AppConfig.TelegramBotToken
	if token == "" {
		log.Println("[TELEGRAM] Bot listener nonaktif (token kosong)")
		return
	}

	go func() {
		lastUpdateID := 0
		client := &http.Client{Timeout: 60 * time.Second}
		log.Println("[TELEGRAM] Bot listener aktif (mode=long-polling)")

		for {
			select {
			case <-s.stopChan:
				return
			default:
			}

			url := fmt.Sprintf("https://api.telegram.org/bot%s/getUpdates?offset=%d&timeout=30", token, lastUpdateID+1)
			resp, err := client.Get(url)
			if err != nil {
				time.Sleep(5 * time.Second)
				continue
			}

			var data updateResponse
			if err := json.NewDecoder(resp.Body).Decode(&data); err == nil && data.OK {
				for _, update := range data.Result {
					lastUpdateID = update.UpdateID
					chatID := update.Message.Chat.ID
					text := update.Message.Text

					go s.handleCommand(text, fmt.Sprintf("%d", chatID))
				}
			}
			resp.Body.Close()
			time.Sleep(1 * time.Second)
		}
	}()
}

// Hentikan listener bot dengan aman
func (s *TelegramBotService) Stop() {
	select {
	case <-s.stopChan:
	default:
		close(s.stopChan)
	}
}

// Padding nama sensor
func padRightSensorName(str string, length int) string {
	if len(str) >= length {
		return str
	}
	return str + strings.Repeat(" ", length-len(str))
}

// Urutan prioritas 10 sensor resmi
func getSensorSortOrder(name string) int {
	switch name {
	case "Suhu Ruang Server":
		return 1
	case "Suhu Rak Server":
		return 2
	case "Kelembapan Ruang Server":
		return 3
	case "Kelembapan Rak Server":
		return 4
	case "Pintu Ruang Server":
		return 5
	case "Deteksi Gerakan":
		return 6
	case "Deteksi Getaran Plafon":
		return 7
	case "Deteksi Getaran Rak":
		return 8
	case "Deteksi Asap":
		return 9
	case "Deteksi Kebocoran Air":
		return 10
	default:
		return 99
	}
}

func getStatusSortOrder(name string) int {
	return getSensorSortOrder(name)
}

func getDataSensorSortOrder(name string) int {
	return getSensorSortOrder(name)
}

// Format baris /status
func formatStatusRow(name, status string) (string, string) {
	isAnalog := name == "Suhu Ruang Server" || name == "Suhu Rak Server" ||
		name == "Kelembapan Ruang Server" || name == "Kelembapan Rak Server"

	switch status {
	case model.DeviceStatusOffline:
		return "❌", "Offline"
	case model.SeverityMaintenance:
		return "🔧", "Maintenance"
	case model.SeverityPeringatan:
		return "⚠️", "Peringatan"
	case model.SeverityKritis:
		return "🚨", "Kritis"
	default:
		if isAnalog {
			return "✅", "Normal"
		}
		return "✅", "Online"
	}
}

// Format baris /datasensor
func formatDataSensorRow(name string, valPtr *float64, status string, _ string) (string, string) {
	if status == model.SeverityMaintenance {
		return "🔧", "Maintenance"
	}
	if status == model.DeviceStatusOffline || valPtr == nil {
		return "❌", "-"
	}
	val := *valPtr

	icon := "✅"
	switch status {
	case model.SeverityPeringatan:
		icon = "⚠️"
	case model.SeverityKritis:
		icon = "🚨"
	default:
		icon = "✅"
	}

	switch name {
	case "Suhu Ruang Server", "Suhu Rak Server":
		return icon, fmt.Sprintf("%.2f °C", val)

	case "Kelembapan Ruang Server", "Kelembapan Rak Server":
		valStr := fmt.Sprintf("%.2f", val)
		valStr = strings.TrimRight(strings.TrimRight(valStr, "0"), ".")
		if valStr == "" {
			valStr = "0"
		}
		return icon, valStr + "%"

	case "Pintu Ruang Server":
		if status == model.SeverityPeringatan || status == model.SeverityKritis || val >= 1.0 {
			return "⚠️", "Terbuka"
		}
		return "✅", "Tertutup"

	case "Deteksi Getaran Plafon", "Deteksi Getaran Rak", "Deteksi Gerakan", "Deteksi Asap", "Deteksi Kebocoran Air":
		if status == model.SeverityPeringatan || status == model.SeverityKritis || val >= 1.0 {
			return icon, "Terdeteksi"
		}
		return "✅", "Tidak Terdeteksi"

	default:
		return icon, fmt.Sprintf("%.2f", val)
	}
}

// Label dan ikon status
func getStatusLabel(status string) string {
	switch status {
	case model.SeverityPeringatan:
		return "Peringatan ⚠️"
	case model.SeverityKritis:
		return "Kritis 🚨"
	case model.DeviceStatusOffline:
		return "Offline ❌"
	default:
		return "Normal ✅"
	}
}

// Ikon 10 sensor resmi
func getSensorIcon(sensorName string) string {
	switch sensorName {
	case "Suhu Ruang Server", "Suhu Rak Server":
		return "🌡️"
	case "Kelembapan Ruang Server", "Kelembapan Rak Server":
		return "💧"
	case "Deteksi Getaran Plafon", "Deteksi Getaran Rak":
		return "📳"
	case "Deteksi Gerakan":
		return "🚶"
	case "Deteksi Kebocoran Air":
		return "🌊"
	case "Deteksi Asap":
		return "💨"
	case "Pintu Ruang Server":
		return "🚪"
	default:
		return "📟"
	}
}

// Format nilai sensor
func formatSensorValue(sensorName string, val float64, unit string) string {
	switch sensorName {
	case "Deteksi Gerakan", "Deteksi Getaran Plafon", "Deteksi Getaran Rak", "Deteksi Asap", "Deteksi Kebocoran Air":
		if val == 0 {
			return "Tidak Ada"
		}
		return "Terdeteksi"
	case "Pintu Ruang Server":
		if val == 0 {
			return "Tertutup"
		}
		return "Terbuka"
	}

	valStr := fmt.Sprintf("%.2f", val)
	valStr = strings.TrimRight(strings.TrimRight(valStr, "0"), ".")
	if valStr == "" {
		valStr = "0"
	}

	if unit == "%" || unit == "%RH" {
		return valStr + "%"
	}
	return fmt.Sprintf("%s %s", valStr, unit)
}

// Format pesan /datasensor mencakup seluruh kondisi termasuk Maintenance
func buildDataSensorMessage(data []DashboardSensorResponse) string {
	sorted := make([]DashboardSensorResponse, len(data))
	copy(sorted, data)
	sort.SliceStable(sorted, func(i, j int) bool {
		return getDataSensorSortOrder(sorted[i].SensorName) < getDataSensorSortOrder(sorted[j].SensorName)
	})

	normalCount := 0
	warningCount := 0
	criticalCount := 0
	offlineCount := 0
	maintenanceCount := 0

	for _, d := range sorted {
		switch d.Status {
		case model.SeverityPeringatan:
			warningCount++
		case model.SeverityKritis:
			criticalCount++
		case model.DeviceStatusOffline:
			offlineCount++
		case model.SeverityMaintenance:
			maintenanceCount++
		default:
			normalCount++
		}
	}

	const dataDivider = "━━━━━━━━━━━━━━━━━━━━"

	var sb strings.Builder
	sb.WriteString("📈 DATA PEMBACAAN SELURUH SENSOR\n")
	sb.WriteString(dataDivider + "\n")
	sb.WriteString("Ringkasan:\n")
	sb.WriteString(fmt.Sprintf("❌ Offline: %d    | ✅ Normal: %d\n", offlineCount, normalCount))
	sb.WriteString(fmt.Sprintf("⚠️ Peringatan: %d | 🚨 Kritis: %d\n", warningCount, criticalCount))
	sb.WriteString(fmt.Sprintf("🔧 Maintenance: %d\n", maintenanceCount))
	sb.WriteString(dataDivider + "\n")

	for _, d := range sorted {
		icon, valStr := formatDataSensorRow(d.SensorName, d.CurrentValue, d.Status, d.Unit)
		sb.WriteString(fmt.Sprintf("%s %s: %s\n", icon, d.SensorName, valStr))
	}

	sb.WriteString(dataDivider)
	return sb.String()
}

// Format satu entri tiket untuk pesan /helpdesk
func formatHelpdeskTicketEntry(t model.HelpdeskTicket, loc *time.Location) string {
	monthNames := []string{
		"", "Jan", "Feb", "Mar", "Apr", "Mei", "Jun",
		"Jul", "Agt", "Sep", "Okt", "Nov", "Des",
	}
	tLocal := t.CreatedAt.In(loc)
	monthStr := monthNames[int(tLocal.Month())]
	timeFormatted := fmt.Sprintf("%02d %s %d, %s WIB", tLocal.Day(), monthStr, tLocal.Year(), tLocal.Format("15:04"))

	// Prioritaskan keterangan resmi sensor dari Alarm.Message agar seragam dengan riwayat & notifikasi
	judul := ""
	if t.Alarm != nil && strings.TrimSpace(t.Alarm.Message) != "" {
		judul = strings.TrimSpace(t.Alarm.Message)
	} else if strings.TrimSpace(t.Description) != "" {
		judul = strings.TrimSpace(t.Description)
	} else {
		rawTitle := strings.TrimSpace(t.Title)
		rawTitle = strings.TrimSuffix(rawTitle, " - Segera Lakukan Pengecekan!")
		rawTitle = strings.TrimSpace(strings.TrimPrefix(rawTitle, "[Kritis]"))
		rawTitle = strings.TrimSpace(strings.TrimPrefix(rawTitle, "[Peringatan]"))
		judul = rawTitle
	}

	statusStr := "Aktif"
	if t.Status == model.TicketStatusProses || strings.EqualFold(t.Status, "Diproses") {
		statusStr = "Diproses"
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("🎫 <b>Tiket #%s</b>\n", html.EscapeString(t.TicketNumber)))
	sb.WriteString(fmt.Sprintf("<code>Judul  :</code> %s\n", html.EscapeString(judul)))
	sb.WriteString(fmt.Sprintf("<code>Status :</code> %s\n", statusStr))
	sb.WriteString(fmt.Sprintf("<code>Waktu  :</code> %s\n", timeFormatted))
	return sb.String()
}

// Format pesan penolakan akses untuk Chat ID yang belum terdaftar / aktif
func buildUnauthorizedMessage(chatID string) string {
	const divider = "━━━━━━━━━━━━━━━━━━━━━━"
	return "⛔ <b>AKSES DITOLAK</b>\n" +
		divider + "\n" +
		"Akun Telegram Anda belum terdaftar sebagai staf aktif di sistem SIGMA RS Citra Husada.\n\n" +
		fmt.Sprintf("ID Telegram Anda: <code>%s</code>\n", html.EscapeString(chatID)) +
		"Silakan hubungi Super Admin atau IT Support untuk mendaftarkan akun Anda.\n" +
		divider
}

// Format pesan menu /start dan /help sesuai hak akses role pengguna
func buildStartMenuMessage(role string) string {
	const divider = "━━━━━━━━━━━━━━━━━━━━━━"
	var sb strings.Builder
	sb.WriteString("🤖 <b>BOT MONITORING IOT</b>\n")
	sb.WriteString(divider + "\n")
	sb.WriteString("Halo! Gunakan perintah berikut untuk memantau sistem:\n\n")
	sb.WriteString("📊 <b>/status</b> — Ringkasan kondisi & kesehatan sensor\n")
	sb.WriteString("📈 <b>/datasensor</b> — Nilai pembacaan realtime seluruh sensor\n")
	if canAccessHelpdeskCommand(role) {
		sb.WriteString("🎫 <b>/helpdesk</b> — Tiket helpdesk yang sedang terbuka\n")
	}
	sb.WriteString(divider)
	return sb.String()
}

// Format pesan penolakan akses khusus perintah /helpdesk untuk role non-admin
func buildHelpdeskForbiddenMessage() string {
	const divider = "━━━━━━━━━━━━━━━━━━━━━━"
	return "⛔ <b>AKSES TERBATAS</b>\n" +
		divider + "\n" +
		"Perintah <b>/helpdesk</b> hanya dapat diakses oleh Super Admin dan IT Support.\n" +
		divider
}

func (s *TelegramBotService) handleCommand(text, chatID string) {
	cmd := strings.TrimSpace(text)
	if !strings.HasPrefix(cmd, "/") {
		return
	}
	if idx := strings.Index(cmd, "@"); idx != -1 {
		cmd = cmd[:idx]
	}

	// Tolak perintah dari pengguna yang tidak terdaftar / tidak aktif di sistem
	user := s.getAuthorizedUser(chatID)
	if user == nil {
		_ = telegram.SendRawMessage(chatID, buildUnauthorizedMessage(chatID))
		return
	}

	const divider = "━━━━━━━━━━━━━━━━━━━━━━"

	switch cmd {
	case "/start", "/help":
		telegram.SendRawMessage(chatID, buildStartMenuMessage(user.Role))
	case "/status":
		data, err := s.sensorService.GetDashboardData()
		if err != nil {
			telegram.SendRawMessage(chatID, "Gagal mengambil data status sensor.")
			return
		}

		sort.SliceStable(data, func(i, j int) bool {
			return getStatusSortOrder(data[i].SensorName) < getStatusSortOrder(data[j].SensorName)
		})

		totalSensors := len(data)
		onlineCount := 0
		offlineCount := 0

		for _, d := range data {
			if d.Status == model.DeviceStatusOffline {
				offlineCount++
			} else {
				onlineCount++
			}
		}

		const statusDivider = "━━━━━━━━━━━━━━━━━━━━━━"

		var sb strings.Builder
		sb.WriteString("📊 STATUS SELURUH SENSOR\n")
		sb.WriteString(statusDivider + "\n")
		sb.WriteString(fmt.Sprintf("🏥 Total: %d Sensor\n", totalSensors))
		sb.WriteString(fmt.Sprintf("✅ Online: %d  |  ❌ Offline: %d\n", onlineCount, offlineCount))
		sb.WriteString(statusDivider + "\n")

		for _, d := range data {
			icon, statusText := formatStatusRow(d.SensorName, d.Status)
			sb.WriteString(fmt.Sprintf("%s %s: %s\n", icon, d.SensorName, statusText))
		}

		sb.WriteString(statusDivider)
		telegram.SendRawMessage(chatID, sb.String())
	case "/datasensor", "/suhu":
		data, err := s.sensorService.GetDashboardData()
		if err != nil {
			telegram.SendRawMessage(chatID, "Gagal mengambil data pembacaan sensor.")
			return
		}
		telegram.SendRawMessage(chatID, buildDataSensorMessage(data))
	case "/helpdesk", "/helpdeskl":
		if !canAccessHelpdeskCommand(user.Role) {
			_ = telegram.SendRawMessage(chatID, buildHelpdeskForbiddenMessage())
			return
		}

		tickets, err := s.sensorRepo.GetOpenHelpdeskTickets()
		if err != nil {
			telegram.SendRawMessage(chatID, "Gagal mengambil data tiket helpdesk.")
			return
		}

		if len(tickets) == 0 {
			msg := "🎫 <b>DAFTAR TIKET HELPDESK</b>\n" +
				divider + "\n" +
				"✅ <b>Tidak Ada Tiket Terbuka</b>\n" +
				"Seluruh sistem dalam kondisi aman dan normal.\n" +
				divider
			telegram.SendRawMessage(chatID, msg)
			return
		}

		totalTickets := len(tickets)
		limit := 5
		if totalTickets < limit {
			limit = totalTickets
		}

		var sb strings.Builder
		sb.WriteString("🎫 <b>DAFTAR TIKET HELPDESK</b>\n")
		sb.WriteString(divider + "\n")
		sb.WriteString(fmt.Sprintf("📋 Total: %d Tiket Terbuka\n", totalTickets))
		if totalTickets > limit {
			sb.WriteString(fmt.Sprintf("⏳ Menampilkan: %d Tiket Terbaru\n", limit))
		}
		sb.WriteString(divider + "\n")

		loc := time.FixedZone("WIB", 7*3600)
		for i := 0; i < limit; i++ {
			sb.WriteString(formatHelpdeskTicketEntry(tickets[i], loc))
			if i < limit-1 {
				sb.WriteString("\n")
			}
		}
		sb.WriteString(divider)
		if err := telegram.SendRawMessage(chatID, sb.String()); err != nil {
			log.Printf("[TELEGRAM] Gagal kirim respons /helpdesk: %v", err)
		}
	}
}
