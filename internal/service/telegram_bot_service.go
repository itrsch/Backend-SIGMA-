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
}

func NewTelegramBotService(sensorService *SensorService, sensorRepo *repository.SensorRepository) *TelegramBotService {
	return &TelegramBotService{
		sensorService: sensorService,
		sensorRepo:    sensorRepo,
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

// Padding nama sensor
func padRightSensorName(str string, length int) string {
	if len(str) >= length {
		return str
	}
	return str + strings.Repeat(" ", length-len(str))
}

// Urutan prioritas sensor
func getSensorSortOrder(name string) int {
	lower := strings.ToLower(name)
	switch {
	case strings.Contains(lower, "suhu") || strings.Contains(lower, "temp"):
		if strings.Contains(lower, "1") {
			return 1
		}
		return 2
	case strings.Contains(lower, "lembap") || strings.Contains(lower, "humid"):
		if strings.Contains(lower, "1") {
			return 3
		}
		return 4
	case strings.Contains(lower, "pintu") || strings.Contains(lower, "door"):
		return 5
	case strings.Contains(lower, "getar") || strings.Contains(lower, "vib"):
		return 6
	case strings.Contains(lower, "gerak") || strings.Contains(lower, "motion"):
		return 7
	case strings.Contains(lower, "asap") || strings.Contains(lower, "smoke"):
		return 8
	case strings.Contains(lower, "bocor") || strings.Contains(lower, "water"):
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
	lower := strings.ToLower(name)
	isTempOrHum := strings.Contains(lower, "suhu") || strings.Contains(lower, "temp") ||
		strings.Contains(lower, "lembap") || strings.Contains(lower, "lembab") || strings.Contains(lower, "humid")

	switch strings.ToUpper(status) {
	case "OFFLINE":
		return "❌", "Offline"
	case "WARNING":
		return "⚠️", "Warning"
	case "CRITICAL":
		return "🚨", "Critical"
	case "EMERGENCY":
		return "🔥", "Emergency"
	default:
		if isTempOrHum {
			return "✅", "Normal"
		}
		return "✅", "Online"
	}
}

// Format baris /datasensor
func formatDataSensorRow(name string, val float64, status string, _ string) (string, string) {
	lower := strings.ToLower(name)
	statUpper := strings.ToUpper(status)

	if statUpper == "OFFLINE" {
		return "❌", "-"
	}

	icon := "✅"
	switch statUpper {
	case "WARNING":
		icon = "⚠️"
	case "CRITICAL":
		icon = "🚨"
	case "EMERGENCY":
		icon = "🔥"
	default:
		icon = "✅"
	}

	// 1. Suhu
	if strings.Contains(lower, "suhu") || strings.Contains(lower, "temp") {
		return icon, fmt.Sprintf("%.2f °C", val)
	}

	// 2. Kelembapan
	if strings.Contains(lower, "lembap") || strings.Contains(lower, "lembab") || strings.Contains(lower, "humid") {
		valStr := fmt.Sprintf("%.2f", val)
		valStr = strings.TrimRight(strings.TrimRight(valStr, "0"), ".")
		if valStr == "" {
			valStr = "0"
		}
		return icon, valStr + "%"
	}

	// 3. Pintu
	if strings.Contains(lower, "pintu") || strings.Contains(lower, "door") {
		if statUpper == "WARNING" || statUpper == "CRITICAL" || val >= 1.0 {
			return "⚠️", "Terbuka"
		}
		return "✅", "Tertutup"
	}

	// 4. Sensor Event (Getaran, Gerakan, Asap, Kebocoran Air)
	if statUpper == "WARNING" || statUpper == "CRITICAL" || statUpper == "EMERGENCY" || val >= 1.0 {
		return icon, "Terdeteksi"
	}

	return "✅", "Tidak Terdeteksi"
}

// Label dan ikon status
func getStatusLabel(status string) string {
	switch strings.ToUpper(status) {
	case "WARNING":
		return "Warning ⚠️"
	case "CRITICAL":
		return "Critical 🚨"
	case "EMERGENCY":
		return "Emergency 🔥"
	case "OFFLINE":
		return "Offline ❌"
	default:
		return "Normal ✅"
	}
}

// Ikon sensor
func getSensorIcon(sensorName string) string {
	lower := strings.ToLower(sensorName)
	switch {
	case strings.Contains(lower, "suhu") || strings.Contains(lower, "temp"):
		return "🌡️"
	case strings.Contains(lower, "lembap") || strings.Contains(lower, "lembab") || strings.Contains(lower, "humid"):
		return "💧"
	case strings.Contains(lower, "getar") || strings.Contains(lower, "vib"):
		return "📳"
	case strings.Contains(lower, "gerak") || strings.Contains(lower, "motion"):
		return "🚶"
	case strings.Contains(lower, "bocor") || strings.Contains(lower, "water"):
		return "🌊"
	case strings.Contains(lower, "asap") || strings.Contains(lower, "smoke"):
		return "💨"
	case strings.Contains(lower, "pintu") || strings.Contains(lower, "door"):
		return "🚪"
	default:
		return "📟"
	}
}

// Format nilai sensor
func formatSensorValue(sensorName string, val float64, unit string) string {
	lower := strings.ToLower(sensorName)
	if strings.EqualFold(unit, "boolean") || unit == "" {
		switch {
		case strings.Contains(lower, "gerak") || strings.Contains(lower, "motion"):
			if val == 0 {
				return "Tidak Ada"
			}
			return "Terdeteksi"
		case strings.Contains(lower, "getar") || strings.Contains(lower, "vib"):
			if val == 0 {
				return "Tidak Ada"
			}
			return "Terdeteksi"
		case strings.Contains(lower, "asap") || strings.Contains(lower, "smoke"):
			if val == 0 {
				return "Tidak Ada"
			}
			return "Terdeteksi"
		case strings.Contains(lower, "bocor") || strings.Contains(lower, "water"):
			if val == 0 {
				return "Tidak Ada"
			}
			return "Terdeteksi"
		case strings.Contains(lower, "pintu") || strings.Contains(lower, "door"):
			if val == 0 {
				return "Tertutup"
			}
			return "Terbuka"
		default:
			if val == 0 {
				return "Aman"
			}
			return fmt.Sprintf("Aktif (%.0f)", val)
		}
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
			if strings.ToUpper(d.Status) == "OFFLINE" {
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
		emergencyCount := 0
		offlineCount := 0

		for _, d := range data {
			switch strings.ToUpper(d.Status) {
			case "WARNING":
				warningCount++
			case "CRITICAL":
				criticalCount++
			case "EMERGENCY":
				emergencyCount++
			case "OFFLINE":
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
		sb.WriteString(fmt.Sprintf("⚠️ Warning: %d | 🚨 Critical: %d\n", warningCount, criticalCount))
		sb.WriteString(fmt.Sprintf("🔥 Emergency: %d\n", emergencyCount))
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

			statusStr := fmt.Sprintf("⏳ %s", t.Status)
			if strings.HasPrefix(rawTitle, "[CRITICAL]") {
				statusStr = fmt.Sprintf("🚨 CRITICAL (%s)", t.Status)
				rawTitle = strings.TrimSpace(strings.TrimPrefix(rawTitle, "[CRITICAL]"))
			} else if strings.HasPrefix(rawTitle, "[EMERGENCY]") {
				statusStr = fmt.Sprintf("🔥 EMERGENCY (%s)", t.Status)
				rawTitle = strings.TrimSpace(strings.TrimPrefix(rawTitle, "[EMERGENCY]"))
			} else if strings.HasPrefix(rawTitle, "[WARNING]") {
				statusStr = fmt.Sprintf("⚠️ WARNING (%s)", t.Status)
				rawTitle = strings.TrimSpace(strings.TrimPrefix(rawTitle, "[WARNING]"))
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
