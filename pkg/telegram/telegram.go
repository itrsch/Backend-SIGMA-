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
	// Cooldown 5 menit per sensor + severity agar tidak spam notifikasi berulang-ulang
	AlertCooldown = 5 * time.Minute
)

type TelegramMessageRequest struct {
	ChatID    string `json:"chat_id"`
	Text      string `json:"text"`
	ParseMode string `json:"parse_mode"` // "HTML" atau "Markdown"
}

// SendRawMessage mengirim pesan langsung ke chat ID tertentu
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
		return fmt.Errorf("telegram API error (status %d): %v", resp.StatusCode, errResp)
	}

	return nil
}

// SendSensorAlert mengirim notifikasi anomali sensor (WARNING, CRITICAL, EMERGENCY)
func SendSensorAlert(sensorName string, value float64, unit string, severity string, minVal, maxVal float64, ticketNumber string, customTitle ...string) {
	// Jangan kirim notifikasi jika status NORMAL
	if severity == "NORMAL" || severity == "" {
		return
	}

	// 1. Anti-Spam / Cooldown Check (5 menit per sensor + severity)
	cooldownKey := fmt.Sprintf("%s:%s", sensorName, severity)
	cooldownMu.Lock()
	lastSent, exists := lastSentMap[cooldownKey]
	now := time.Now()
	if exists && now.Sub(lastSent) < AlertCooldown {
		cooldownMu.Unlock()
		log.Printf("[TELEGRAM COOLDOWN] Menahan notifikasi %s (%s) karena baru dikirim %.0f detik lalu",
			sensorName, severity, now.Sub(lastSent).Seconds())
		return
	}
	lastSentMap[cooldownKey] = now
	cooldownMu.Unlock()

	// 2. Tentukan Penerima
	targetChatID := config.AppConfig.TelegramDevChatID

	// 3. Tentukan Banner Header sesuai severity
	var bannerTitle string
	switch severity {
	case "EMERGENCY":
		bannerTitle = "🔥 <b>NOTIFIKASI ALARM DARURAT</b>"
	case "CRITICAL":
		bannerTitle = "🚨 <b>NOTIFIKASI ALARM KRITIS</b>"
	case "WARNING":
		bannerTitle = "⚠️ <b>NOTIFIKASI PERINGATAN SISTEM</b>"
	default:
		bannerTitle = "📢 <b>NOTIFIKASI SISTEM IOT</b>"
	}

	// 4. Tentukan Judul (Title) Notifikasi Tanpa Duplikasi Tingkat/Level
	var defaultTitle string
	lowerName := strings.ToLower(sensorName)
	if strings.Contains(lowerName, "suhu") || strings.Contains(lowerName, "temp") {
		defaultTitle = "Peringatan Suhu Melebihi Batas Normal"
	} else if strings.Contains(lowerName, "lembab") || strings.Contains(lowerName, "humid") {
		defaultTitle = "Peringatan Kelembapan di Luar Ambang Normal"
	} else if strings.Contains(lowerName, "gerak") || strings.Contains(lowerName, "motion") {
		defaultTitle = "Deteksi Pergerakan di Ruang Server"
	} else if strings.Contains(lowerName, "asap") || strings.Contains(lowerName, "smoke") {
		defaultTitle = "Deteksi Indikasi Asap Kebakaran"
	} else if strings.Contains(lowerName, "getar") || strings.Contains(lowerName, "vib") {
		defaultTitle = "Deteksi Getaran Anomali Perangkat"
	} else {
		defaultTitle = fmt.Sprintf("Peringatan Anomali %s", sensorName)
	}

	alertTitle := defaultTitle
	if len(customTitle) > 0 && customTitle[0] != "" {
		alertTitle = customTitle[0]
	}

	loc, _ := time.LoadLocation("Asia/Jakarta")
	timeStr := now.In(loc).Format("02 Jan 2006, 15:04:05 WIB")

	divider := "━━━━━━━━━━━━━━━━━━━━━━━━━━"

	// 5. Susun Format Pesan Rapi, Sejajar, dan Estetik
	msg := fmt.Sprintf("%s\n"+
		"🏥 <b>RS CITRA HUSADA • RUANG SERVER</b>\n"+
		"%s\n"+
		"📋 <b>Judul          :</b> %s\n"+
		"📟 <b>Perangkat      :</b> %s\n"+
		"⚡ <b>Tingkat Bahaya :</b> <code>%s</code>\n",
		bannerTitle, divider, alertTitle, sensorName, severity)

	if minVal == 0 && maxVal == 0 && unit == "" {
		msg += "📊 <b>Status Deteksi :</b> <b>TERDETEKSI AKTIF</b>\n"
	} else {
		msg += fmt.Sprintf("📊 <b>Nilai Sensor   :</b> <b>%.2f %s</b>\n"+
			"🎯 <b>Ambang Batas   :</b> %.2f – %.2f %s\n",
			value, unit, minVal, maxVal, unit)
	}

	msg += fmt.Sprintf("🕒 <b>Waktu Kejadian :</b> %s\n", timeStr)

	// Info tiket Helpdesk (Hanya nomor tiket jika tersedia)
	if ticketNumber != "" {
		msg += fmt.Sprintf("%s\n"+
			"🎫 <b>Tiket Helpdesk :</b> <code>#%s</code>\n", divider, ticketNumber)
	}

	msg += divider

	// Kirim secara asynchronous agar tidak memblokir MQTT Subscriber
	go func() {
		err := SendRawMessage(targetChatID, msg)
		if err != nil {
			log.Printf("[TELEGRAM ERROR] Gagal mengirim alert ke %s: %v", targetChatID, err)
		} else {
			log.Printf("[TELEGRAM SUKSES] Notifikasi alert %s (%s) terkirim ke %s", sensorName, severity, targetChatID)
		}
	}()
}
