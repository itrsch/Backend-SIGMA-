package telegram

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"server-room-auth/internal/config"
	"server-room-auth/internal/model"
	"server-room-auth/pkg/database"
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
		var errResp map[string]interface{}
		_ = json.NewDecoder(resp.Body).Decode(&errResp)
		log.Printf("[TELEGRAM] Request gagal (status=%d)", resp.StatusCode)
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

// Format angka desimal agar ringkas (misal 30.00 -> "30", 28.20 -> "28.2")
func formatCleanFloat(val float64) string {
	if val == math.Trunc(val) {
		return fmt.Sprintf("%.0f", val)
	}
	s := fmt.Sprintf("%.1f", val)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	if s == "" {
		return "0"
	}
	return s
}

// Ambil label status dengan arah penyimpangan khusus sensor Kelembapan
func formatAlertSeverityLabel(sensorName, severity string, value, minVal, maxVal float64) string {
	if sensorName == "Kelembapan Ruang Server" || sensorName == "Kelembapan Rak Server" {
		isLow := (maxVal > 0 && maxVal <= 45) || (minVal == 0 && maxVal > 0 && maxVal < 40) || value < 40
		isHigh := minVal >= 55 || value > 60
		if severity == model.SeverityKritis {
			if isLow {
				return "Kritis (Terlalu Kering)"
			}
			if isHigh {
				return "Kritis (Terlalu Lembap)"
			}
		} else if severity == model.SeverityPeringatan {
			if isLow {
				return "Peringatan (Cenderung Kering)"
			}
			if isHigh {
				return "Peringatan (Cenderung Lembap)"
			}
		}
	}
	return severity
}

// Format tampilan nilai angka atau teks kondisi sensor
func formatSensorValueOrCondition(sensorName string, value float64, unit string) (string, string) {
	switch sensorName {
	case "Suhu Ruang Server", "Suhu Rak Server":
		u := strings.TrimSpace(unit)
		if u == "" {
			u = "°C"
		}
		return "Nilai", fmt.Sprintf("%s %s", formatCleanFloat(value), u)
	case "Kelembapan Ruang Server", "Kelembapan Rak Server":
		return "Nilai", fmt.Sprintf("%s%%", formatCleanFloat(value))
	case "Pintu Ruang Server":
		return "Kondisi", "Pintu ruang server terbuka terlalu lama"
	case "Deteksi Gerakan":
		return "Kondisi", "Terdeteksi pergerakan di ruang server"
	case "Deteksi Getaran":
		return "Kondisi", "Terdeteksi getaran di ruang server"
	case "Deteksi Asap":
		return "Kondisi", "Terdeteksi asap di ruang server"
	case "Deteksi Kebocoran Air":
		return "Kondisi", "Terdeteksi kebocoran air di ruang server"
	default:
		if unit == "" || strings.EqualFold(unit, "boolean") {
			return "Kondisi", "Terdeteksi aktif"
		}
		return "Nilai", fmt.Sprintf("%s %s", formatCleanFloat(value), unit)
	}
}

// Ambil pesan tindakan singkat di bagian bawah notifikasi
func buildAlertActionFooter(sensorName, severity string, isReminder bool) string {
	if isReminder {
		return "Tiket masih berstatus Aktif. Mohon segera ditindaklanjuti di Helpdesk."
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

	switch sensorName {
	case "Deteksi Asap":
		return "DARURAT! Segera periksa potensi kebakaran dan tindak lanjuti di Helpdesk."
	case "Deteksi Kebocoran Air":
		return "DARURAT! Segera periksa sumber kebocoran dan tindak lanjuti di Helpdesk."
	case "Deteksi Gerakan":
		return "Segera lakukan pengecekan keamanan dan tindak lanjut di Helpdesk."
	default:
		return "Segera lakukan pengecekan dan tindak lanjut di Helpdesk."
	}
}

// Format pesan notifikasi alarm (HTML)
func BuildAlertMessage(sensorName string, value float64, unit string, severity string, minVal, maxVal float64, ticketNumber string, eventTime time.Time, isReminder bool, _ ...string) string {
	loc, _ := time.LoadLocation("Asia/Jakarta")
	if loc == nil {
		loc = time.FixedZone("WIB", 7*3600)
	}
	monthNames := []string{"", "Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agt", "Sep", "Okt", "Nov", "Des"}
	tLocal := eventTime.In(loc)
	timeStr := fmt.Sprintf("%02d %s %d, %s WIB", tLocal.Day(), monthNames[int(tLocal.Month())], tLocal.Year(), tLocal.Format("15:04"))

	divider := "━━━━━━━━━━━━━━━━━━━━━━"
	statusLabel := formatAlertSeverityLabel(sensorName, severity, value, minVal, maxVal)
	fieldLabel, fieldValue := formatSensorValueOrCondition(sensorName, value, unit)
	footer := buildAlertActionFooter(sensorName, severity, isReminder)

	var sb strings.Builder

	if isReminder {
		if ticketNumber != "" {
			sb.WriteString(fmt.Sprintf("🔔 <b>PENGINGAT — Tiket #%s Belum Ditangani</b>\n", ticketNumber))
		} else {
			sb.WriteString(fmt.Sprintf("🔔 <b>PENGINGAT — %s</b>\n", sensorName))
		}
		sb.WriteString(divider + "\n")
		if fieldLabel == "Kondisi" {
			sb.WriteString(fmt.Sprintf("<code>Sensor  :</code> %s\n", sensorName))
			sb.WriteString(fmt.Sprintf("<code>Status  :</code> <b>%s</b>\n", statusLabel))
			sb.WriteString(fmt.Sprintf("<code>Kondisi :</code> <b>%s</b>\n", fieldValue))
			sb.WriteString(fmt.Sprintf("<code>Waktu   :</code> %s\n", timeStr))
		} else {
			sb.WriteString(fmt.Sprintf("<code>Sensor :</code> %s\n", sensorName))
			sb.WriteString(fmt.Sprintf("<code>Status :</code> <b>%s</b>\n", statusLabel))
			sb.WriteString(fmt.Sprintf("<code>Nilai  :</code> <b>%s</b>\n", fieldValue))
			sb.WriteString(fmt.Sprintf("<code>Waktu  :</code> %s\n", timeStr))
		}
		sb.WriteString(divider + "\n")
		sb.WriteString(footer)
		return sb.String()
	}

	switch severity {
	case model.SeverityKritis:
		sb.WriteString(fmt.Sprintf("🚨 <b>ALARM KRITIS — %s</b>\n", sensorName))
	case model.SeverityPeringatan:
		sb.WriteString(fmt.Sprintf("⚠️ <b>PERINGATAN — %s</b>\n", sensorName))
	default:
		sb.WriteString(fmt.Sprintf("📢 <b>NOTIFIKASI — %s</b>\n", sensorName))
	}

	sb.WriteString(divider + "\n")
	if fieldLabel == "Kondisi" {
		sb.WriteString(fmt.Sprintf("<code>Status  :</code> <b>%s</b>\n", statusLabel))
		sb.WriteString(fmt.Sprintf("<code>Kondisi :</code> <b>%s</b>\n", fieldValue))
		sb.WriteString(fmt.Sprintf("<code>Waktu   :</code> %s\n", timeStr))
		if ticketNumber != "" {
			sb.WriteString(fmt.Sprintf("<code>Tiket   :</code> <code>#%s</code> (Aktif)\n", ticketNumber))
		}
	} else {
		sb.WriteString(fmt.Sprintf("<code>Status :</code> <b>%s</b>\n", statusLabel))
		sb.WriteString(fmt.Sprintf("<code>Nilai  :</code> <b>%s</b>\n", fieldValue))
		sb.WriteString(fmt.Sprintf("<code>Waktu  :</code> %s\n", timeStr))
		if ticketNumber != "" {
			sb.WriteString(fmt.Sprintf("<code>Tiket  :</code> <code>#%s</code> (Aktif)\n", ticketNumber))
		}
	}
	sb.WriteString(divider + "\n")
	sb.WriteString(footer)
	return sb.String()
}

// Ambil seluruh daftar Chat ID dari user aktif yang mengaktifkan notifikasi Telegram
func getActiveRecipientChatIDs() []string {
	if database.DB == nil {
		return nil
	}

	var users []model.User
	if err := database.DB.Where("is_active = ? AND is_telegram_enabled = ? AND id_telegram != ''", true, true).Find(&users).Error; err != nil {
		return nil
	}

	seen := make(map[string]bool)
	var chatIDs []string
	for _, u := range users {
		target := strings.TrimSpace(u.IDTelegram)
		if target != "" && target != "-" && !strings.HasPrefix(target, "@") && !seen[target] {
			seen[target] = true
			chatIDs = append(chatIDs, target)
		}
	}
	return chatIDs
}

// Kirim notifikasi alert sensor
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

// Kirim pengingat tiket helpdesk OPEN
func SendReminderAlert(sensorName string, value float64, unit string, severity string, minVal, maxVal float64, ticketNumber string, triggeredAt time.Time, customTitle ...string) error {
	chatIDs := getActiveRecipientChatIDs()
	if len(chatIDs) == 0 {
		return nil
	}
	msg := BuildAlertMessage(sensorName, value, unit, severity, minVal, maxVal, ticketNumber, triggeredAt, true, customTitle...)
	var lastErr error
	for _, targetChatID := range chatIDs {
		if err := SendRawMessage(targetChatID, msg); err != nil {
			lastErr = err
		}
	}
	return lastErr
}
