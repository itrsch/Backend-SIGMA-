package telegram

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"server-room-auth/internal/config"
)

var (
	cooldownMu  sync.Mutex
	lastSentMap = make(map[string]time.Time)
	// Cooldown notifikasi per sensor dan severity
	AlertCooldown = 5 * time.Minute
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

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		return fmt.Errorf("gagal request ke Telegram API: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var errResp map[string]interface{}
		_ = json.NewDecoder(resp.Body).Decode(&errResp)
		log.Printf("[TELEGRAM ERROR] Request gagal (HTTP %d): %v", resp.StatusCode, errResp)
		return fmt.Errorf("telegram API error (status %d): %v", resp.StatusCode, errResp)
	}

	return nil
}

// Format pesan notifikasi alarm (HTML)
func BuildAlertMessage(sensorName string, value float64, unit string, severity string, minVal, maxVal float64, ticketNumber string, eventTime time.Time, isReminder bool, customTitle ...string) string {
	var bannerTitle string
	switch severity {
	case "Darurat":
		bannerTitle = "🔥 <b>NOTIFIKASI ALARM DARURAT</b>"
	case "Kritis":
		bannerTitle = "🚨 <b>NOTIFIKASI ALARM KRITIS</b>"
	case "Peringatan":
		bannerTitle = "⚠️ <b>NOTIFIKASI PERINGATAN SISTEM</b>"
	default:
		bannerTitle = "📢 <b>NOTIFIKASI SISTEM IOT</b>"
	}

	var defaultTitle string
	switch sensorName {
	case "Suhu Ruang Server", "Suhu Rak Server":
		defaultTitle = "Peringatan Suhu Melebihi Batas Normal"
	case "Kelembapan Ruang Server", "Kelembapan Rak Server":
		defaultTitle = "Peringatan Kelembapan di Luar Ambang Normal"
	case "Deteksi Gerakan":
		defaultTitle = "Deteksi Pergerakan di Ruang Server"
	case "Deteksi Asap":
		defaultTitle = "Deteksi Indikasi Asap Kebakaran"
	case "Deteksi Kebocoran Air":
		defaultTitle = "Deteksi Kebocoran Air di Ruang Server"
	case "Deteksi Getaran":
		defaultTitle = "Deteksi Getaran di Ruang Server"
	case "Pintu Ruang Server":
		defaultTitle = "Peringatan Status Pintu Ruang Server"
	default:
		defaultTitle = fmt.Sprintf("Peringatan Bahaya %s", sensorName)
	}

	alertTitle := defaultTitle
	if len(customTitle) > 0 && customTitle[0] != "" {
		alertTitle = customTitle[0]
	}

	loc, _ := time.LoadLocation("Asia/Jakarta")
	if loc == nil {
		loc = time.FixedZone("WIB", 7*3600)
	}
	timeStr := eventTime.In(loc).Format("02 Jan 2006, 15:04:05 WIB")

	divider := "━━━━━━━━━━━━━━━━━━━━━━"

	prefix := ""
	if isReminder {
		prefix = "[🔔Pengingat!]\n\n"
	}

	msg := fmt.Sprintf("%s%s\n"+
		"%s\n"+
		"<code>Judul          :</code> %s\n"+
		"<code>Perangkat      :</code> %s\n"+
		"<code>Tingkat Bahaya :</code> <code>%s</code>\n",
		prefix, bannerTitle, divider, alertTitle, sensorName, severity)

	if minVal == 0 && maxVal == 0 && (unit == "" || strings.EqualFold(unit, "boolean")) {
		msg += "<code>Status Deteksi :</code> <b>TERDETEKSI AKTIF</b>\n"
	} else {
		msg += fmt.Sprintf("<code>Nilai Sensor   :</code> <b>%.2f %s</b>\n"+
			"<code>Ambang Batas   :</code> %.2f – %.2f %s\n",
			value, unit, minVal, maxVal, unit)
	}

	msg += fmt.Sprintf("<code>Waktu Kejadian :</code> %s\n", timeStr)

	if ticketNumber != "" {
		msg += fmt.Sprintf("%s\n"+
			"🎫 <code>Tiket Helpdesk :</code> <code>#%s</code>\n", divider, ticketNumber)
	}

	msg += divider
	return msg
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

	targetChatID := config.AppConfig.TelegramDevChatID
	msg := BuildAlertMessage(sensorName, value, unit, severity, minVal, maxVal, ticketNumber, now, false, customTitle...)

	go func() {
		err := SendRawMessage(targetChatID, msg)
		if err != nil {
			log.Printf("[TELEGRAM ERROR] Gagal mengirim alert ke %s: %v", targetChatID, err)
		}
	}()
}

// Kirim pengingat tiket helpdesk OPEN
func SendReminderAlert(sensorName string, value float64, unit string, severity string, minVal, maxVal float64, ticketNumber string, triggeredAt time.Time, customTitle ...string) error {
	targetChatID := config.AppConfig.TelegramDevChatID
	msg := BuildAlertMessage(sensorName, value, unit, severity, minVal, maxVal, ticketNumber, triggeredAt, true, customTitle...)
	return SendRawMessage(targetChatID, msg)
}
