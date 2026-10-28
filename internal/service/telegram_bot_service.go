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
	stopChan      chan struct{}
}

func NewTelegramBotService(sensorService *SensorService, sensorRepo *repository.SensorRepository) *TelegramBotService {
	return &TelegramBotService{
		sensorService: sensorService,
		sensorRepo:    sensorRepo,
		stopChan:      make(chan struct{}),
	}
}

func (s *TelegramBotService) StartBotListener() {
	token := config.AppConfig.TelegramBotToken
	if token == "" {
		log.Println("[TELEGRAM BOT] Token tidak ada, bot listener dinonaktifkan.")
		return
	}

	go func() {
		lastUpdateID := 0
		client := &http.Client{Timeout: 60 * time.Second}
		log.Println("[TELEGRAM BOT] Memulai listener command bot (Long Polling)...")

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

// Urutan prioritas 9 sensor resmi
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
	case "Deteksi Getaran":
		return 7
	case "Deteksi Asap":
		return 8
	case "Deteksi Kebocoran Air":
		return 9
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

	case "Deteksi Getaran", "Deteksi Gerakan", "Deteksi Asap", "Deteksi Kebocoran Air":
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

// Ikon 9 sensor resmi
func getSensorIcon(sensorName string) string {
	switch sensorName {
	case "Suhu Ruang Server", "Suhu Rak Server":
		return "🌡️"
	case "Kelembapan Ruang Server", "Kelembapan Rak Server":
		return "💧"
	case "Deteksi Getaran":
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
	case "Deteksi Gerakan", "Deteksi Getaran", "Deteksi Asap", "Deteksi Kebocoran Air":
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

func (s *TelegramBotService) handleCommand(text, chatID string) {
	cmd := strings.TrimSpace(text)
	if idx := strings.Index(cmd, "@"); idx != -1 {
		cmd = cmd[:idx]
	}

	const divider = "━━━━━━━━━━━━━━━━━━━━━━"

	switch cmd {
	case "/start", "/help":
		msg := "🤖 <b>BOT MONITORING IOT</b>\n" +
			divider + "\n" +
			"Halo! Gunakan perintah berikut untuk memantau sistem:\n\n" +
			"📊 <b>/status</b> — Ringkasan kondisi & kesehatan sensor\n" +
			"📈 <b>/datasensor</b> — Nilai pembacaan realtime seluruh sensor\n" +
			"🎫 <b>/helpdesk</b> — Tiket helpdesk yang sedang terbuka\n" +
			divider
		telegram.SendRawMessage(chatID, msg)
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

		sort.SliceStable(data, func(i, j int) bool {
			return getDataSensorSortOrder(data[i].SensorName) < getDataSensorSortOrder(data[j].SensorName)
		})

		normalCount := 0
		warningCount := 0
		criticalCount := 0
		offlineCount := 0

		for _, d := range data {
			switch d.Status {
			case model.SeverityPeringatan:
				warningCount++
			case model.SeverityKritis:
				criticalCount++
			case model.DeviceStatusOffline:
				offlineCount++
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
		sb.WriteString(dataDivider + "\n")

		for _, d := range data {
			icon, valStr := formatDataSensorRow(d.SensorName, d.CurrentValue, d.Status, d.Unit)
			sb.WriteString(fmt.Sprintf("%s %s: %s\n", icon, d.SensorName, valStr))
		}

		sb.WriteString(dataDivider)
		telegram.SendRawMessage(chatID, sb.String())
	case "/helpdesk", "/helpdeskl":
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

		monthNames := []string{
			"", "Jan", "Feb", "Mar", "Apr", "Mei", "Jun",
			"Jul", "Agt", "Sep", "Okt", "Nov", "Des",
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
			t := tickets[i]
			tLocal := t.CreatedAt.In(loc)
			monthStr := monthNames[int(tLocal.Month())]
			timeFormatted := fmt.Sprintf("%02d %s %d, %s WIB", tLocal.Day(), monthStr, tLocal.Year(), tLocal.Format("15:04"))

			rawTitle := strings.TrimSpace(t.Title)
			rawTitle = strings.TrimSuffix(rawTitle, " - Segera Lakukan Pengecekan!")
			rawTitle = strings.TrimSpace(strings.TrimPrefix(rawTitle, "[Kritis]"))
			rawTitle = strings.TrimSpace(strings.TrimPrefix(rawTitle, "[Peringatan]"))

			// Ambil severity dari relasi Alarm atau kolom Severity
			severity := t.Severity
			if t.Alarm != nil && t.Alarm.AlarmLevel != "" {
				severity = t.Alarm.AlarmLevel
			}

			statusStr := fmt.Sprintf("⏳ %s", t.Status)
			if severity == model.SeverityKritis {
				statusStr = fmt.Sprintf("🚨 Kritis (%s)", t.Status)
			} else if severity == model.SeverityPeringatan {
				statusStr = fmt.Sprintf("⚠️ Peringatan (%s)", t.Status)
			}

			safeTitle := html.EscapeString(rawTitle)

			sb.WriteString(fmt.Sprintf("🎫 <b>Tiket #%s</b>\n", t.TicketNumber))
			sb.WriteString(fmt.Sprintf("<code>Judul  :</code> %s\n", safeTitle))
			sb.WriteString(fmt.Sprintf("<code>Status :</code> %s\n", statusStr))
			sb.WriteString(fmt.Sprintf("<code>Waktu  :</code> %s\n", timeFormatted))
			if i < limit-1 {
				sb.WriteString("\n")
			}
		}
		sb.WriteString(divider)
		if err := telegram.SendRawMessage(chatID, sb.String()); err != nil {
			log.Printf("[TELEGRAM BOT] Gagal mengirim pesan /helpdesk: %v", err)
		}
	}
}
