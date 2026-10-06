package service

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"server-room-auth/internal/config"
	"server-room-auth/internal/repository"
	"server-room-auth/pkg/telegram"
)

// Minimal struct for telegram updates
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

func (s *TelegramBotService) handleCommand(text, chatID string) {
	if text == "/start" || text == "/help" {
		msg := "🤖 <b>Halo! Saya Bot IoT RS Citra Husada</b>\n\n" +
			"Gunakan perintah berikut:\n" +
			"📊 /status - Lihat status seluruh sensor\n" +
			"🌡 /suhu - Lihat ringkasan suhu ruangan\n" +
			"🎫 /helpdesk - Lihat tiket helpdesk yang masih terbuka\n"
		telegram.SendRawMessage(chatID, msg)
	} else if text == "/status" {
		data, err := s.sensorService.GetDashboardData()
		if err != nil {
			telegram.SendRawMessage(chatID, "Gagal mengambil data status.")
			return
		}
		
		msg := "📊 <b>STATUS SELURUH SENSOR</b>\n━━━━━━━━━━━━━━━━━━━━\n"
		for _, d := range data {
			icon := "✅"
			if d.Status == "CRITICAL" || d.Status == "EMERGENCY" {
				icon = "🚨"
			} else if d.Status == "WARNING" {
				icon = "⚠️"
			} else if d.Status == "OFFLINE" {
				icon = "🔌"
			}
			msg += fmt.Sprintf("%s <b>%s</b>: %s (%.2f %s)\n", icon, d.SensorName, d.Status, d.CurrentValue, d.Unit)
		}
		msg += "━━━━━━━━━━━━━━━━━━━━"
		telegram.SendRawMessage(chatID, msg)
	} else if text == "/suhu" {
		data, err := s.sensorService.GetDashboardData()
		if err != nil {
			telegram.SendRawMessage(chatID, "Gagal mengambil data suhu.")
			return
		}
		
		msg := "🌡 <b>RINGKASAN SUHU RUANGAN</b>\n━━━━━━━━━━━━━━━━━━━━\n"
		for _, d := range data {
			if d.Unit == "°C" || d.Unit == "%RH" {
				icon := "✅"
				if d.Status == "CRITICAL" {
					icon = "🚨"
				} else if d.Status == "WARNING" {
					icon = "⚠️"
				}
				msg += fmt.Sprintf("%s <b>%s</b>: %.2f %s\n", icon, d.SensorName, d.CurrentValue, d.Unit)
			}
		}
		msg += "━━━━━━━━━━━━━━━━━━━━"
		telegram.SendRawMessage(chatID, msg)
	} else if text == "/helpdesk" {
		tickets, err := s.sensorRepo.GetOpenHelpdeskTickets()
		if err != nil {
			telegram.SendRawMessage(chatID, "Gagal mengambil data tiket helpdesk.")
			return
		}
		
		if len(tickets) == 0 {
			telegram.SendRawMessage(chatID, "✅ Tidak ada tiket helpdesk (OPEN) saat ini. Semua sistem aman.")
			return
		}
		
		msg := fmt.Sprintf("🎫 <b>TIKET HELPDESK TERBUKA (%d)</b>\n━━━━━━━━━━━━━━━━━━━━\n", len(tickets))
		for _, t := range tickets {
			msg += fmt.Sprintf("<b>#%s</b>\n%s\n<i>Dibuat: %s</i>\n\n", t.TicketNumber, t.Title, t.CreatedAt.Format("02-01-2006 15:04"))
		}
		msg += "━━━━━━━━━━━━━━━━━━━━"
		telegram.SendRawMessage(chatID, msg)
	}
}
