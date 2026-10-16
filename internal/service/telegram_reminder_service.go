package service

import (
	"log"
	"sync"
	"time"

	"server-room-auth/internal/config"
	"server-room-auth/internal/repository"
	"server-room-auth/pkg/telegram"
)

var GlobalReminderService *TelegramReminderService

type ReminderItemDetails struct {
	SensorName  string
	Value       float64
	Unit        string
	Severity    string
	MinVal      float64
	MaxVal      float64
	TriggeredAt time.Time
}

type TelegramReminderService struct {
	sensorRepo    *repository.SensorRepository
	sensorService *SensorService
	lastSentMu    sync.Mutex
	lastSentMap   map[string]time.Time
	cachedDetails map[string]ReminderItemDetails
	interval      time.Duration
	stopChan      chan struct{}
}

func NewTelegramReminderService(sensorRepo *repository.SensorRepository, sensorService *SensorService) *TelegramReminderService {
	intervalMin := config.AppConfig.TelegramReminderIntervalMinutes
	if intervalMin <= 0 {
		intervalMin = 5
	}
	interval := time.Duration(intervalMin) * time.Minute

	s := &TelegramReminderService{
		sensorRepo:    sensorRepo,
		sensorService: sensorService,
		lastSentMap:   make(map[string]time.Time),
		cachedDetails: make(map[string]ReminderItemDetails),
		interval:      interval,
		stopChan:      make(chan struct{}),
	}
	GlobalReminderService = s
	return s
}

// Registrasi tiket untuk pengingat berkala
func (s *TelegramReminderService) RegisterActiveTicket(ticketNumber, sensorName string, value float64, unit string, severity string, minVal, maxVal float64, triggeredAt time.Time) {
	if severity != "CRITICAL" && severity != "EMERGENCY" || ticketNumber == "" {
		return
	}
	s.lastSentMu.Lock()
	defer s.lastSentMu.Unlock()

	s.lastSentMap[ticketNumber] = time.Now()
	s.cachedDetails[ticketNumber] = ReminderItemDetails{
		SensorName:  sensorName,
		Value:       value,
		Unit:        unit,
		Severity:    severity,
		MinVal:      minVal,
		MaxVal:      maxVal,
		TriggeredAt: triggeredAt,
	}
	log.Printf("[TELEGRAM REMINDER] Mendaftarkan tiket #%s (%s - %s) untuk pengingat berkala tiap %v",
		ticketNumber, sensorName, severity, s.interval)
}

// Menjalankan worker pengingat
func (s *TelegramReminderService) Start() {
	go func() {
		log.Printf("[TELEGRAM REMINDER] Memulai worker pengingat berkala tiket OPEN (Interval: %v)...", s.interval)
		// Cek berkala tiap 30 detik
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				s.checkAndSendReminders()
			case <-s.stopChan:
				return
			}
		}
	}()
}

// Menghentikan worker pengingat
func (s *TelegramReminderService) Stop() {
	close(s.stopChan)
}

func (s *TelegramReminderService) checkAndSendReminders() {
	openTickets, err := s.sensorRepo.GetOpenHighSeverityTickets()
	if err != nil {
		log.Printf("[TELEGRAM REMINDER] Gagal mengambil tiket aktif dari DB: %v", err)
		return
	}

	openSet := make(map[string]bool)
	now := time.Now()

	for _, t := range openTickets {
		openSet[t.TicketNumber] = true

		s.lastSentMu.Lock()
		lastSent, exists := s.lastSentMap[t.TicketNumber]
		if !exists {
			lastSent = t.CreatedAt
			s.lastSentMap[t.TicketNumber] = lastSent
		}

		timeSinceLast := now.Sub(lastSent)
		if timeSinceLast < s.interval {
			s.lastSentMu.Unlock()
			continue
		}

		details, hasCached := s.cachedDetails[t.TicketNumber]
		s.lastSentMu.Unlock()

		sensorName := t.SensorName
		severity := t.AlarmLevel
		value := t.Value
		unit := t.Unit
		minVal := 0.0
		maxVal := 0.0
		triggeredAt := t.TriggeredAt

		if hasCached {
			sensorName = details.SensorName
			severity = details.Severity
			value = details.Value
			unit = details.Unit
			minVal = details.MinVal
			maxVal = details.MaxVal
			triggeredAt = details.TriggeredAt
		} else {
			switch t.SensorType {
			case "TEMPERATURE":
				unit = "°C"
				if severity == "CRITICAL" {
					minVal = 30.0
					maxVal = 100.0
				} else {
					minVal = 27.0
					maxVal = 29.0
				}
			case "HUMIDITY":
				unit = "%RH"
				if value <= 29.0 {
					minVal = 0.0
					maxVal = 29.0
				} else {
					minVal = 71.0
					maxVal = 100.0
				}
			default:
				unit = ""
				minVal = 0.0
				maxVal = 0.0
			}
		}

		// Pastikan tiket masih OPEN
		stillOpen, err := s.sensorRepo.IsTicketStillOpen(t.TicketNumber)
		if err != nil || !stillOpen {
			s.lastSentMu.Lock()
			delete(s.lastSentMap, t.TicketNumber)
			delete(s.cachedDetails, t.TicketNumber)
			s.lastSentMu.Unlock()
			continue
		}

		log.Printf("🔔 [TELEGRAM REMINDER] Mengirim pengingat untuk tiket #%s (%s - %s)...", t.TicketNumber, sensorName, severity)
		err = telegram.SendReminderAlert(sensorName, value, unit, severity, minVal, maxVal, t.TicketNumber, triggeredAt)
		if err != nil {
			log.Printf("[TELEGRAM REMINDER] Gagal mengirim pengingat ke Telegram: %v", err)
		} else {
			s.lastSentMu.Lock()
			s.lastSentMap[t.TicketNumber] = time.Now()
			s.lastSentMu.Unlock()
			log.Printf("✅ [TELEGRAM REMINDER] Berhasil mengirim pengingat ke Telegram untuk tiket #%s", t.TicketNumber)
		}
	}

	// Hapus tiket yang sudah tidak OPEN dari tracking
	s.lastSentMu.Lock()
	for ticketNum := range s.lastSentMap {
		if !openSet[ticketNum] {
			delete(s.lastSentMap, ticketNum)
			delete(s.cachedDetails, ticketNum)
			log.Printf("ℹ️ [TELEGRAM REMINDER] Tiket #%s sudah ditutup/tidak OPEN lagi. Pengingat dihentikan.", ticketNum)
		}
	}
	s.lastSentMu.Unlock()
}
