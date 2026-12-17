package telegram

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"server-room-auth/internal/config"
	"server-room-auth/internal/model"
	"server-room-auth/pkg/database"
	"server-room-auth/pkg/utils"
)

var (
	cooldownMu  sync.Mutex
	lastSentMap = make(map[string]time.Time)
	// Cooldown notifikasi per sensor dan severity
	AlertCooldown = 5 * time.Minute

	// Shared HTTP client dengan connection reuse & timeout aman
	httpClient = &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			MaxIdleConns:        50,
			MaxIdleConnsPerHost: 20,
			IdleConnTimeout:     90 * time.Second,
			TLSHandshakeTimeout: 10 * time.Second,
		},
	}
)

type TelegramMessageRequest struct {
	ChatID    string `json:"chat_id"`
	Text      string `json:"text"`
	ParseMode string `json:"parse_mode"` // "HTML" atau "Markdown"
}

// Kirim pesan langsung ke chat ID
func SendRawMessage(chatID, text string) error {
	token := config.AppConfig.TelegramBotToken
	if token == "" {
		return fmt.Errorf("TELEGRAM_BOT_TOKEN belum disetel")
	}

	url := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", token)
	payload := TelegramMessageRequest{
		ChatID:    chatID,
		Text:      text,
		ParseMode: "HTML",
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	resp, err := httpClient.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		return sanitizeTelegramError(err, token)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var errResp struct {
			Description string `json:"description"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&errResp)
		desc := strings.TrimSpace(errResp.Description)
		if desc != "" {
			log.Printf("[TELEGRAM] Request gagal (status=%d, chat_id=%s): %s", resp.StatusCode, chatID, desc)
			return fmt.Errorf("HTTP %d: %s", resp.StatusCode, desc)
		}
		log.Printf("[TELEGRAM] Request gagal (status=%d, chat_id=%s)", resp.StatusCode, chatID)
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	return nil
}

// sanitizeTelegramError menyembunyikan token bot dan meringkas pesan error jaringan agar bersih di terminal
func sanitizeTelegramError(err error, token string) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if token != "" {
		msg = strings.ReplaceAll(msg, token, "***")
	}
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "tls handshake timeout") || strings.Contains(lower, "client.timeout") || strings.Contains(lower, "i/o timeout"):
		return fmt.Errorf("koneksi timeout ke api.telegram.org")
	case strings.Contains(lower, "forcibly closed") || strings.Contains(lower, "connection reset") || strings.Contains(lower, "eof"):
		return fmt.Errorf("koneksi terputus oleh remote host (api.telegram.org)")
	case strings.Contains(lower, "no such host"):
		return fmt.Errorf("gagal resolusi DNS api.telegram.org")
	default:
		if idx := strings.LastIndex(msg, ": "); idx != -1 && idx+2 < len(msg) {
			return fmt.Errorf("%s", msg[idx+2:])
		}
		return fmt.Errorf("%s", msg)
	}
}

// Format angka sensor lingkungan ke 2 angka di belakang koma (misal 23.50, 50.00)
func formatSensorDecimal(val float64) string {
	return fmt.Sprintf("%.2f", val)
}

// Ambil kalimat kondisi sensor dari sumber tunggal (telemetry_message.go)
func formatSensorCondition(sensorName, severity string, value float64, unit string) string {
	if severity == model.SeverityNormal {
		baseMsg := utils.GetNormalTelemetryMessage(sensorName, true)
		switch sensorName {
		case "Suhu Ruang Server", "Suhu Rak Server":
			u := strings.TrimSpace(unit)
			if u == "" {
				u = "°C"
			}
			return fmt.Sprintf("%s (%s %s)", baseMsg, formatSensorDecimal(value), u)
		case "Kelembapan Ruang Server", "Kelembapan Rak Server":
			return fmt.Sprintf("%s (%s %%)", baseMsg, formatSensorDecimal(value))
		default:
			return baseMsg
		}
	}
	return utils.GenerateTelemetryMessage(sensorName, "", value, 0)
}

// Ambil pesan tindakan singkat di bagian bawah notifikasi
func buildAlertActionFooter(sensorName, severity string, isReminder bool) string {
	if isReminder {
		return "Tiket masih berstatus Aktif dan belum ditugaskan ke PIC. Mohon segera lakukan penugasan di Helpdesk."
	}

	if severity == model.SeverityNormal {
		return ""
	}

	if severity == model.SeverityPeringatan {
		switch sensorName {
		case "Suhu Ruang Server":
			return "Mohon pantau kondisi suhu ruang server."
		case "Suhu Rak Server":
			return "Mohon pantau kondisi suhu rak server."
		case "Kelembapan Ruang Server":
			return "Mohon pantau kondisi kelembapan ruang server."
		case "Kelembapan Rak Server":
			return "Mohon pantau kondisi kelembapan rak server."
		case "Pintu Ruang Server":
			return "Mohon periksa dan pastikan pintu ruang server tertutup rapat."
		default:
			return "Mohon pantau kondisi ruang server."
		}
	}

	return "Segera lakukan pengecekan dan tindak lanjut di Helpdesk."
}

const telegramDividerLine = "━━━━━━━━━━━━━━━━━━━━━━\n"

// Format pesan notifikasi alarm (HTML)
func BuildAlertMessage(sensorName string, value float64, unit string, severity string, minVal, maxVal float64, ticketNumber string, eventTime time.Time, isReminder bool, _ ...string) string {
	loc, _ := time.LoadLocation("Asia/Jakarta")
	if loc == nil {
		loc = time.FixedZone("WIB", 7*3600)
	}
	monthNames := []string{"", "Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agt", "Sep", "Okt", "Nov", "Des"}
	tLocal := eventTime.In(loc)
	timeStr := fmt.Sprintf("%02d %s %d, %s WIB", tLocal.Day(), monthNames[int(tLocal.Month())], tLocal.Year(), tLocal.Format("15:04"))

	conditionText := formatSensorCondition(sensorName, severity, value, unit)
	footer := buildAlertActionFooter(sensorName, severity, isReminder)

	var sb strings.Builder

	if isReminder {
		if ticketNumber != "" {
			sb.WriteString(fmt.Sprintf("🔔 <b>PENGINGAT — Tiket #%s Belum Ditugaskan</b>\n", html.EscapeString(ticketNumber)))
		} else {
			sb.WriteString("🔔 <b>PENGINGAT</b>\n")
		}
		sb.WriteString(telegramDividerLine)
		sb.WriteString(fmt.Sprintf("<code>Sensor  :</code> %s\n", html.EscapeString(sensorName)))
		sb.WriteString(fmt.Sprintf("<code>Status  :</code> <b>%s</b>\n", html.EscapeString(severity)))
		sb.WriteString(fmt.Sprintf("<code>Kondisi :</code> <b>%s</b>\n", html.EscapeString(conditionText)))
		sb.WriteString(fmt.Sprintf("<code>Waktu   :</code> %s\n", timeStr))
		sb.WriteString(telegramDividerLine)
		sb.WriteString(footer)
		return sb.String()
	}

	switch severity {
	case model.SeverityKritis:
		sb.WriteString("🚨 <b>ALARM KRITIS</b>\n")
	case model.SeverityPeringatan:
		sb.WriteString("⚠️ <b>PERINGATAN</b>\n")
	case model.SeverityNormal:
		sb.WriteString("✅ <b>KONDISI PULIH NORMAL</b>\n")
	default:
		sb.WriteString("📢 <b>NOTIFIKASI</b>\n")
	}

	sb.WriteString(telegramDividerLine)
	sb.WriteString(fmt.Sprintf("<code>Sensor  :</code> %s\n", html.EscapeString(sensorName)))
	sb.WriteString(fmt.Sprintf("<code>Status  :</code> <b>%s</b>\n", html.EscapeString(severity)))
	sb.WriteString(fmt.Sprintf("<code>Kondisi :</code> <b>%s</b>\n", html.EscapeString(conditionText)))
	sb.WriteString(fmt.Sprintf("<code>Waktu   :</code> %s\n", timeStr))
	if ticketNumber != "" && severity != model.SeverityNormal {
		sb.WriteString(fmt.Sprintf("<code>Tiket   :</code> <code>#%s</code> (Aktif)\n", html.EscapeString(ticketNumber)))
	}
	sb.WriteString(telegramDividerLine)
	if severity != model.SeverityNormal && footer != "" {
		sb.WriteString(footer)
	}
	return sb.String()
}

// Saring dan ambil daftar Chat ID unik berdasarkan status aktif, toggle Telegram, dan filter role opsional
func filterRecipientChatIDs(users []model.User, allowedRoles ...string) []string {
	roleSet := make(map[string]bool, len(allowedRoles))
	for _, r := range allowedRoles {
		roleSet[strings.ToLower(strings.TrimSpace(r))] = true
	}

	seen := make(map[string]bool)
	var chatIDs []string
	for _, u := range users {
		if !u.IsActive || !u.IsTelegramEnabled {
			continue
		}
		if len(roleSet) > 0 && !roleSet[strings.ToLower(strings.TrimSpace(u.Role))] {
			continue
		}
		target := strings.TrimSpace(u.IDTelegram)
		if target != "" && target != "-" && !strings.HasPrefix(target, "@") && !seen[target] {
			seen[target] = true
			chatIDs = append(chatIDs, target)
		}
	}
	return chatIDs
}

// Ambil daftar Chat ID user aktif yang mengaktifkan Telegram (opsional filter role)
func getActiveRecipientChatIDs(allowedRoles ...string) []string {
	if database.DB == nil {
		return nil
	}

	query := database.DB.Where("is_active = ? AND is_telegram_enabled = ? AND id_telegram != ''", true, true)
	if len(allowedRoles) > 0 {
		query = query.Where("role IN ?", allowedRoles)
	}

	var users []model.User
	if err := query.Find(&users).Error; err != nil {
		return nil
	}

	return filterRecipientChatIDs(users, allowedRoles...)
}

// Kirim notifikasi alert sensor awal (dilindungi cooldown untuk mencegah spam flapping)
func SendSensorAlert(sensorName string, value float64, unit string, severity string, minVal, maxVal float64, ticketNumber string, customTitle ...string) {
	if severity == "Normal" || severity == "" {
		return
	}

	cooldownKey := fmt.Sprintf("%s:%s", sensorName, severity)
	cooldownMu.Lock()
	lastSent, exists := lastSentMap[cooldownKey]
	now := time.Now()
	if exists && now.Sub(lastSent) < AlertCooldown {
		cooldownMu.Unlock()
		return
	}
	lastSentMap[cooldownKey] = now
	cooldownMu.Unlock()

	chatIDs := getActiveRecipientChatIDs()
	if len(chatIDs) == 0 {
		return
	}
	msg := BuildAlertMessage(sensorName, value, unit, severity, minVal, maxVal, ticketNumber, now, false, customTitle...)

	for _, targetChatID := range chatIDs {
		cid := targetChatID
		go func() {
			err := SendRawMessage(cid, msg)
			if err != nil {
				log.Printf("[TELEGRAM] Gagal kirim alert (chat_id=%s): %v", cid, err)
			}
		}()
	}
}

// Kirim notifikasi pemulihan normal sensor murni (format minimalis 3 baris diapit divider)
func SendSensorRecoveryAlert(sensorName string, value float64, unit string) {
	now := time.Now()

	// Reset cooldown bahaya sebelumnya agar anomali baru setelah pulih benar-benar stabil langsung terkirim
	cooldownMu.Lock()
	delete(lastSentMap, fmt.Sprintf("%s:%s", sensorName, model.SeverityKritis))
	delete(lastSentMap, fmt.Sprintf("%s:%s", sensorName, model.SeverityPeringatan))
	cooldownMu.Unlock()

	chatIDs := getActiveRecipientChatIDs()
	if len(chatIDs) == 0 {
		return
	}
	msg := BuildAlertMessage(sensorName, value, unit, model.SeverityNormal, 0, 0, "", now, false)

	for _, targetChatID := range chatIDs {
		cid := targetChatID
		go func() {
			err := SendRawMessage(cid, msg)
			if err != nil {
				log.Printf("[TELEGRAM] Gagal kirim recovery alert (chat_id=%s): %v", cid, err)
			}
		}()
	}
}

// Kirim reminder ke daftar Chat ID dan tetap menganggap siklus terkirim bila minimal 1 penerima sukses
func deliverReminderToChatIDs(chatIDs []string, ticketNumber, msg string, sender func(chatID, text string) error) (int, error) {
	sentCount := 0
	var lastErr error
	for _, targetChatID := range chatIDs {
		if err := sender(targetChatID, msg); err != nil {
			log.Printf("[TELEGRAM] Gagal kirim reminder tiket %s ke chat_id=%s: %v", ticketNumber, targetChatID, err)
			lastErr = err
			continue
		}
		sentCount++
	}
	if sentCount > 0 {
		return sentCount, nil
	}
	return 0, lastErr
}

// Kirim pengingat tiket helpdesk OPEN khusus ke Super Admin dan IT Support
func SendReminderAlert(sensorName string, value float64, unit string, severity string, minVal, maxVal float64, ticketNumber string, triggeredAt time.Time, customTitle ...string) error {
	chatIDs := getActiveRecipientChatIDs(model.RoleSuperAdmin, model.RoleITSupport)
	if len(chatIDs) == 0 {
		return nil
	}
	msg := BuildAlertMessage(sensorName, value, unit, severity, minVal, maxVal, ticketNumber, triggeredAt, true, customTitle...)
	_, err := deliverReminderToChatIDs(chatIDs, ticketNumber, msg, SendRawMessage)
	return err
}

// Payload notifikasi penugasan dan pengingat tiket khusus PIC terpilih
type TicketAssignmentAlertPayload struct {
	TicketNumber string
	SensorName   string
	Value        float64
	Unit         string
	Severity     string
	MinVal       float64
	MaxVal       float64
	AssignedBy   string
	Notes        string
	EventTime    time.Time
}

// Validasi format Chat ID Telegram agar aman sebelum dikirim
func isValidTelegramChatID(chatID string) bool {
	target := strings.TrimSpace(chatID)
	return target != "" && target != "-" && !strings.HasPrefix(target, "@")
}

// Gabungkan daftar Chat ID yang valid tanpa duplikasi dengan mempertahankan urutan
func mergeUniqueChatIDs(groups ...[]string) []string {
	seen := make(map[string]bool)
	var result []string
	for _, group := range groups {
		for _, raw := range group {
			cid := strings.TrimSpace(raw)
			if isValidTelegramChatID(cid) && !seen[cid] {
				seen[cid] = true
				result = append(result, cid)
			}
		}
	}
	return result
}

// Gabungkan Chat ID seluruh Super Admin aktif dengan petugas penugas tanpa duplikasi
func ResolveFeedbackRecipientChatIDs(assignerChatID string) []string {
	superAdmins := getActiveRecipientChatIDs(model.RoleSuperAdmin)
	return mergeUniqueChatIDs(superAdmins, []string{assignerChatID})
}

// Format pesan penugasan tiket dan pengingat 15 menit khusus PIC terpilih (HTML)
func BuildTicketAssignmentMessage(payload TicketAssignmentAlertPayload, isReminder bool) string {
	loc, _ := time.LoadLocation("Asia/Jakarta")
	if loc == nil {
		loc = time.FixedZone("WIB", 7*3600)
	}
	eventTime := payload.EventTime
	if eventTime.IsZero() {
		eventTime = time.Now()
	}
	monthNames := []string{"", "Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agt", "Sep", "Okt", "Nov", "Des"}
	tLocal := eventTime.In(loc)
	timeStr := fmt.Sprintf("%02d %s %d, %s WIB", tLocal.Day(), monthNames[int(tLocal.Month())], tLocal.Year(), tLocal.Format("15:04"))

	sensorName := strings.TrimSpace(payload.SensorName)
	if sensorName == "" {
		sensorName = "Sensor Ruang Server"
	}
	severity := strings.TrimSpace(payload.Severity)
	if severity == "" {
		severity = model.SeverityKritis
	}
	assignedBy := strings.TrimSpace(payload.AssignedBy)
	if assignedBy == "" {
		assignedBy = "IT Support"
	}
	notes := strings.TrimSpace(payload.Notes)

	conditionText := formatSensorCondition(sensorName, severity, payload.Value, payload.Unit)

	var sb strings.Builder
	if isReminder {
		sb.WriteString(fmt.Sprintf("🔔 <b>PENGINGAT TUGAS — Tiket #%s Belum Dikerjakan</b>\n", html.EscapeString(payload.TicketNumber)))
	} else {
		sb.WriteString(fmt.Sprintf("📋 <b>PENUGASAN HELPDESK — Tiket #%s</b>\n", html.EscapeString(payload.TicketNumber)))
	}

	sb.WriteString(telegramDividerLine)
	sb.WriteString(fmt.Sprintf("<code>Sensor     :</code> %s\n", html.EscapeString(sensorName)))
	sb.WriteString(fmt.Sprintf("<code>Status     :</code> <b>%s</b>\n", html.EscapeString(severity)))
	sb.WriteString(fmt.Sprintf("<code>Kondisi    :</code> <b>%s</b>\n", html.EscapeString(conditionText)))
	sb.WriteString(fmt.Sprintf("<code>Ditugaskan :</code> %s\n", html.EscapeString(assignedBy)))
	sb.WriteString(fmt.Sprintf("<code>Waktu      :</code> %s\n", timeStr))
	if notes != "" {
		sb.WriteString(fmt.Sprintf("<code>Catatan    :</code> %s\n", html.EscapeString(notes)))
	}
	sb.WriteString(telegramDividerLine)

	if isReminder {
		sb.WriteString("Tiket penugasan Anda masih berstatus Aktif dan belum dikerjakan. Mohon segera buka website SIGMA dan tekan tombol <b>Kerjakan</b>.")
	} else {
		sb.WriteString("Anda ditugaskan menangani insiden ini. Mohon segera buka website SIGMA dan tekan tombol <b>Kerjakan</b>.")
	}

	return sb.String()
}

// Kirim notifikasi penugasan tiket langsung ke Chat ID PIC yang ditugaskan
func SendTicketAssignmentAlert(chatID string, payload TicketAssignmentAlertPayload) error {
	target := strings.TrimSpace(chatID)
	if !isValidTelegramChatID(target) {
		return nil
	}
	msg := BuildTicketAssignmentMessage(payload, false)
	if err := SendRawMessage(target, msg); err != nil {
		log.Printf("[TELEGRAM] Gagal kirim notifikasi penugasan ke PIC (tiket=%s, chat_id=%s): %v", payload.TicketNumber, target, err)
		return err
	}
	return nil
}

// Kirim pengingat 15 menit tiket belum dikerjakan ke Chat ID PIC yang ditugaskan
func SendTicketAssignmentReminder(chatID string, payload TicketAssignmentAlertPayload) error {
	target := strings.TrimSpace(chatID)
	if !isValidTelegramChatID(target) {
		return nil
	}
	msg := BuildTicketAssignmentMessage(payload, true)
	return SendRawMessage(target, msg)
}

// Payload notifikasi umpan balik tiket dari PIC ke Super Admin dan petugas penugas
type TicketFeedbackAlertPayload struct {
	TicketNumber string
	SensorName   string
	Value        float64
	Unit         string
	Severity     string
	Status       string
	PICName      string
	Feedback     string
	EventTime    time.Time
}

// Format pesan umpan balik instan dan pengingat 15 menit tiket yang belum diselesaikan (HTML)
func BuildTicketFeedbackMessage(payload TicketFeedbackAlertPayload, isReminder bool) string {
	loc, _ := time.LoadLocation("Asia/Jakarta")
	if loc == nil {
		loc = time.FixedZone("WIB", 7*3600)
	}
	eventTime := payload.EventTime
	if eventTime.IsZero() {
		eventTime = time.Now()
	}
	monthNames := []string{"", "Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agt", "Sep", "Okt", "Nov", "Des"}
	tLocal := eventTime.In(loc)
	timeStr := fmt.Sprintf("%02d %s %d, %s WIB", tLocal.Day(), monthNames[int(tLocal.Month())], tLocal.Year(), tLocal.Format("15:04"))

	sensorName := strings.TrimSpace(payload.SensorName)
	if sensorName == "" {
		sensorName = "Sensor Ruang Server"
	}
	severity := strings.TrimSpace(payload.Severity)
	if severity == "" {
		severity = model.SeverityKritis
	}
	status := strings.TrimSpace(payload.Status)
	if status == "" || status == model.TicketStatusProses || strings.EqualFold(status, "Diproses") {
		status = "Diproses"
	}
	picName := strings.TrimSpace(payload.PICName)
	if picName == "" {
		picName = "Petugas PIC"
	}
	feedback := strings.TrimSpace(payload.Feedback)

	conditionText := formatSensorCondition(sensorName, severity, payload.Value, payload.Unit)

	var sb strings.Builder
	if isReminder {
		sb.WriteString(fmt.Sprintf("🔔 <b>PENGINGAT — Tiket #%s Belum Diselesaikan</b>\n", html.EscapeString(payload.TicketNumber)))
	} else {
		sb.WriteString(fmt.Sprintf("💬 <b>UMPAN BALIK HELPDESK — Tiket #%s</b>\n", html.EscapeString(payload.TicketNumber)))
	}
	sb.WriteString(telegramDividerLine)
	sb.WriteString(fmt.Sprintf("<code>Sensor      :</code> %s\n", html.EscapeString(sensorName)))
	sb.WriteString(fmt.Sprintf("<code>Status      :</code> <b>%s</b>\n", html.EscapeString(status)))
	sb.WriteString(fmt.Sprintf("<code>Kondisi     :</code> <b>%s</b>\n", html.EscapeString(conditionText)))
	sb.WriteString(fmt.Sprintf("<code>Petugas PIC :</code> %s\n", html.EscapeString(picName)))
	sb.WriteString(fmt.Sprintf("<code>Waktu       :</code> %s\n", timeStr))
	if feedback != "" {
		sb.WriteString(fmt.Sprintf("<code>Umpan Balik :</code> %s\n", html.EscapeString(feedback)))
	}
	sb.WriteString(telegramDividerLine)
	sb.WriteString("Petugas PIC telah mengirimkan umpan balik. Mohon segera buka website SIGMA untuk meninjau dan menyelesaikan tiket ini.")

	return sb.String()
}

// Kirim notifikasi umpan balik tiket instan ke Super Admin aktif dan petugas penugas (tanpa duplikasi)
func SendTicketFeedbackAlert(assignerChatID string, payload TicketFeedbackAlertPayload) error {
	chatIDs := ResolveFeedbackRecipientChatIDs(assignerChatID)
	if len(chatIDs) == 0 {
		return nil
	}
	msg := BuildTicketFeedbackMessage(payload, false)
	for _, targetChatID := range chatIDs {
		cid := targetChatID
		go func() {
			if err := SendRawMessage(cid, msg); err != nil {
				log.Printf("[TELEGRAM] Gagal kirim notifikasi umpan balik (tiket=%s, chat_id=%s): %v", payload.TicketNumber, cid, err)
			}
		}()
	}
	return nil
}

// Kirim pengingat berkala tiket yang sudah diberi umpan balik ke Super Admin aktif dan petugas penugas
func SendTicketFeedbackReminder(assignerChatID string, payload TicketFeedbackAlertPayload) error {
	chatIDs := ResolveFeedbackRecipientChatIDs(assignerChatID)
	if len(chatIDs) == 0 {
		return nil
	}
	msg := BuildTicketFeedbackMessage(payload, true)
	_, err := deliverReminderToChatIDs(chatIDs, payload.TicketNumber, msg, SendRawMessage)
	return err
}
