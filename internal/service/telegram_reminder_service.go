package service

import (
	"log"
	"strings"
	"sync"
	"time"

	"server-room-auth/internal/config"
	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"
	"server-room-auth/pkg/telegram"
)

var GlobalReminderService *TelegramReminderService

const (
	reminderPrefixAdmin    = "admin:"
	reminderPrefixPIC      = "pic:"
	reminderPrefixFeedback = "feedback:"
	reminderRetryBackoff   = 5 * time.Minute
)

// Hitung timestamp backoff agar kegagalan kirim total tidak langsung diulang tiap 30 detik
func (s *TelegramReminderService) backoffLastSent(now time.Time) time.Time {
	if s.interval <= reminderRetryBackoff {
		return now
	}
	return now.Add(-(s.interval - reminderRetryBackoff))
}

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
		intervalMin = 15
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

// Registrasi tiket Tahap 1 (belum ditugaskan) untuk pengingat ke Super Admin & IT Support
func (s *TelegramReminderService) RegisterActiveTicket(ticketNumber, sensorName string, value float64, unit string, severity string, minVal, maxVal float64, triggeredAt time.Time) {
	if severity != "Kritis" || ticketNumber == "" {
		return
	}
	key := reminderPrefixAdmin + ticketNumber
	s.lastSentMu.Lock()
	defer s.lastSentMu.Unlock()

	s.lastSentMap[key] = time.Now()
	s.cachedDetails[key] = ReminderItemDetails{
		SensorName:  sensorName,
		Value:       value,
		Unit:        unit,
		Severity:    severity,
		MinVal:      minVal,
		MaxVal:      maxVal,
		TriggeredAt: triggeredAt,
	}
	log.Printf("[TELEGRAM] Reminder Tahap 1 (Admin) terdaftar (tiket=%s, sensor=%q, interval=%v)",
		ticketNumber, sensorName, s.interval)
}

// Pindahkan tracking tiket ke Tahap 2 (PIC) setelah Super Admin/IT Support menugaskan PIC
func (s *TelegramReminderService) RegisterAssignedTicket(ticketNumber string, assignedAt time.Time) {
	if ticketNumber == "" {
		return
	}
	if assignedAt.IsZero() {
		assignedAt = time.Now()
	}
	adminKey := reminderPrefixAdmin + ticketNumber
	picKey := reminderPrefixPIC + ticketNumber

	s.lastSentMu.Lock()
	defer s.lastSentMu.Unlock()

	delete(s.lastSentMap, adminKey)
	delete(s.cachedDetails, adminKey)
	s.lastSentMap[picKey] = assignedAt

	log.Printf("[TELEGRAM] Reminder berpindah ke Tahap 2 (PIC) (tiket=%s, interval=%v)",
		ticketNumber, s.interval)
}

// Pindahkan tracking tiket ke Tahap 3 (Umpan Balik) setelah PIC mengirim umpan balik
func (s *TelegramReminderService) RegisterFeedbackTicket(ticketNumber string, feedbackAt time.Time) {
	if ticketNumber == "" {
		return
	}
	if feedbackAt.IsZero() {
		feedbackAt = time.Now()
	}
	adminKey := reminderPrefixAdmin + ticketNumber
	picKey := reminderPrefixPIC + ticketNumber
	feedbackKey := reminderPrefixFeedback + ticketNumber

	s.lastSentMu.Lock()
	defer s.lastSentMu.Unlock()

	delete(s.lastSentMap, adminKey)
	delete(s.cachedDetails, adminKey)
	delete(s.lastSentMap, picKey)
	delete(s.cachedDetails, picKey)
	s.lastSentMap[feedbackKey] = feedbackAt

	log.Printf("[TELEGRAM] Reminder berpindah ke Tahap 3 (Umpan Balik) (tiket=%s, interval=%v)",
		ticketNumber, s.interval)
}

// Hentikan seluruh tracking reminder tiket saat PIC mulai mengerjakan atau tiket selesai
func (s *TelegramReminderService) ClearTicketReminder(ticketNumber string) {
	if ticketNumber == "" {
		return
	}
	adminKey := reminderPrefixAdmin + ticketNumber
	picKey := reminderPrefixPIC + ticketNumber
	feedbackKey := reminderPrefixFeedback + ticketNumber

	s.lastSentMu.Lock()
	defer s.lastSentMu.Unlock()

	_, hadAdmin := s.lastSentMap[adminKey]
	_, hadPIC := s.lastSentMap[picKey]
	_, hadFeedback := s.lastSentMap[feedbackKey]
	delete(s.lastSentMap, adminKey)
	delete(s.cachedDetails, adminKey)
	delete(s.lastSentMap, picKey)
	delete(s.cachedDetails, picKey)
	delete(s.lastSentMap, feedbackKey)
	delete(s.cachedDetails, feedbackKey)

	if hadAdmin || hadPIC || hadFeedback {
		log.Printf("[TELEGRAM] Reminder tiket dihentikan (tiket=%s mulai dikerjakan/selesai)", ticketNumber)
	}
}

// Menjalankan worker pengingat
func (s *TelegramReminderService) Start() {
	go func() {
		log.Printf("[TELEGRAM] Reminder worker aktif (interval=%v)", s.interval)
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
	if s.sensorRepo == nil {
		return
	}
	now := time.Now()
	s.checkUnassignedAdminReminders(now)
	s.checkAssignedPICReminders(now)
	s.checkFeedbackPendingReminders(now)
}

// Tahap 1: Pengingat tiket belum ditugaskan khusus ke Super Admin & IT Support
func (s *TelegramReminderService) checkUnassignedAdminReminders(now time.Time) {
	openTickets, err := s.sensorRepo.GetOpenHighSeverityTickets()
	if err != nil {
		log.Printf("[TELEGRAM] Gagal memuat tiket Tahap 1 (Admin): %v", err)
		return
	}

	openSet := make(map[string]bool)

	for _, t := range openTickets {
		key := reminderPrefixAdmin + t.TicketNumber
		openSet[key] = true

		s.lastSentMu.Lock()
		lastSent, exists := s.lastSentMap[key]
		if !exists {
			lastSent = t.CreatedAt
			s.lastSentMap[key] = lastSent
		}

		if now.Sub(lastSent) < s.interval {
			s.lastSentMu.Unlock()
			continue
		}

		details, hasCached := s.cachedDetails[key]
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
			unit, minVal, maxVal = inferSensorReminderDisplay(t.SensorType, severity, value)
		}

		// Pastikan tiket masih OPEN dan belum ditugaskan
		stillOpen, err := s.sensorRepo.IsTicketStillOpen(t.TicketNumber)
		if err != nil || !stillOpen {
			s.lastSentMu.Lock()
			delete(s.lastSentMap, key)
			delete(s.cachedDetails, key)
			s.lastSentMu.Unlock()
			continue
		}

		err = telegram.SendReminderAlert(sensorName, value, unit, severity, minVal, maxVal, t.TicketNumber, triggeredAt)
		if err != nil {
			s.lastSentMu.Lock()
			s.lastSentMap[key] = s.backoffLastSent(time.Now())
			s.lastSentMu.Unlock()
			log.Printf("[TELEGRAM] Gagal kirim reminder tiket Tahap 1 ke seluruh penerima (tiket=%s): %v", t.TicketNumber, err)
		} else {
			s.lastSentMu.Lock()
			s.lastSentMap[key] = time.Now()
			s.lastSentMu.Unlock()
			log.Printf("[TELEGRAM] Reminder tiket terkirim ke Super Admin/IT Support (tiket=%s, sensor=%q, severity=%s)", t.TicketNumber, sensorName, severity)
		}
	}

	// Bersihkan tracking Tahap 1 untuk tiket yang sudah ditugaskan atau selesai
	s.lastSentMu.Lock()
	for key := range s.lastSentMap {
		if strings.HasPrefix(key, reminderPrefixAdmin) && !openSet[key] {
			delete(s.lastSentMap, key)
			delete(s.cachedDetails, key)
			ticketNum := strings.TrimPrefix(key, reminderPrefixAdmin)
			log.Printf("[TELEGRAM] Reminder Tahap 1 dihentikan (tiket=%s sudah ditugaskan/selesai)", ticketNum)
		}
	}
	s.lastSentMu.Unlock()
}

// Tahap 2: Pengingat tiket sudah ditugaskan namun PIC belum menekan tombol Kerjakan
func (s *TelegramReminderService) checkAssignedPICReminders(now time.Time) {
	assignedTickets, err := s.sensorRepo.GetAssignedPendingTickets()
	if err != nil {
		log.Printf("[TELEGRAM] Gagal memuat tiket Tahap 2 (PIC): %v", err)
		return
	}

	activePICSet := make(map[string]bool)

	for _, t := range assignedTickets {
		key := reminderPrefixPIC + t.TicketNumber
		activePICSet[key] = true

		baseline := t.CreatedAt
		if t.AssignedAt != nil && !t.AssignedAt.IsZero() {
			baseline = *t.AssignedAt
		}

		s.lastSentMu.Lock()
		lastSent, exists := s.lastSentMap[key]
		if !exists {
			lastSent = baseline
			s.lastSentMap[key] = lastSent
		}

		if now.Sub(lastSent) < s.interval {
			s.lastSentMu.Unlock()
			continue
		}
		s.lastSentMu.Unlock()

		// Pastikan tiket masih menunggu PIC menekan tombol Kerjakan
		stillPending, err := s.sensorRepo.IsAssignedTicketStillPending(t.TicketNumber)
		if err != nil || !stillPending {
			s.lastSentMu.Lock()
			delete(s.lastSentMap, key)
			s.lastSentMu.Unlock()
			continue
		}

		// Lewati pengiriman dengan aman jika PIC tidak aktif atau tidak mengaktifkan Telegram
		chatID := strings.TrimSpace(t.PICTelegramID)
		if !t.PICIsActive || !t.PICTelegramActive || chatID == "" || chatID == "-" || strings.HasPrefix(chatID, "@") {
			s.lastSentMu.Lock()
			s.lastSentMap[key] = now
			s.lastSentMu.Unlock()
			continue
		}

		unit, minVal, maxVal := inferSensorReminderDisplay(t.SensorType, t.AlarmLevel, t.Value)
		payload := telegram.TicketAssignmentAlertPayload{
			TicketNumber: t.TicketNumber,
			SensorName:   t.SensorName,
			Value:        t.Value,
			Unit:         unit,
			Severity:     t.AlarmLevel,
			MinVal:       minVal,
			MaxVal:       maxVal,
			AssignedBy:   t.AssignedByName,
			Notes:        t.ResolutionNotes,
			EventTime:    baseline,
		}

		if err := telegram.SendTicketAssignmentReminder(chatID, payload); err != nil {
			s.lastSentMu.Lock()
			s.lastSentMap[key] = s.backoffLastSent(time.Now())
			s.lastSentMu.Unlock()
			log.Printf("[TELEGRAM] Gagal kirim reminder tiket Tahap 2 ke PIC (tiket=%s, pic=%q): %v", t.TicketNumber, t.PICName, err)
		} else {
			s.lastSentMu.Lock()
			s.lastSentMap[key] = time.Now()
			s.lastSentMu.Unlock()
			log.Printf("[TELEGRAM] Reminder tiket terkirim ke PIC %q (tiket=%s, sensor=%q)", t.PICName, t.TicketNumber, t.SensorName)
		}
	}

	// Bersihkan tracking Tahap 2 untuk tiket yang sudah mulai dikerjakan atau selesai
	s.lastSentMu.Lock()
	for key := range s.lastSentMap {
		if strings.HasPrefix(key, reminderPrefixPIC) && !activePICSet[key] {
			delete(s.lastSentMap, key)
			delete(s.cachedDetails, key)
			ticketNum := strings.TrimPrefix(key, reminderPrefixPIC)
			log.Printf("[TELEGRAM] Reminder Tahap 2 (PIC) dihentikan (tiket=%s sedang dikerjakan/selesai)", ticketNum)
		}
	}
	s.lastSentMu.Unlock()
}

// Tahap 3: Pengingat tiket yang sudah diberi umpan balik PIC namun belum diselesaikan
func (s *TelegramReminderService) checkFeedbackPendingReminders(now time.Time) {
	feedbackTickets, err := s.sensorRepo.GetFeedbackPendingTickets()
	if err != nil {
		log.Printf("[TELEGRAM] Gagal memuat tiket Tahap 3 (Umpan Balik): %v", err)
		return
	}

	activeFeedbackSet := make(map[string]bool)

	for _, t := range feedbackTickets {
		key := reminderPrefixFeedback + t.TicketNumber
		activeFeedbackSet[key] = true

		baseline := t.CreatedAt
		if !t.FeedbackAt.IsZero() {
			baseline = t.FeedbackAt
		}

		s.lastSentMu.Lock()
		lastSent, exists := s.lastSentMap[key]
		if !exists {
			lastSent = baseline
			s.lastSentMap[key] = lastSent
		}

		if now.Sub(lastSent) < s.interval {
			s.lastSentMu.Unlock()
			continue
		}
		s.lastSentMu.Unlock()

		// Pastikan tiket masih berstatus Proses dan belum diselesaikan
		stillPending, err := s.sensorRepo.IsFeedbackTicketStillPending(t.TicketNumber)
		if err != nil || !stillPending {
			s.lastSentMu.Lock()
			delete(s.lastSentMap, key)
			delete(s.cachedDetails, key)
			s.lastSentMu.Unlock()
			continue
		}

		assignerChatID := ""
		if t.AssignerIsActive && t.AssignerTelegramActive {
			assignerChatID = strings.TrimSpace(t.AssignerTelegramID)
		}

		sensorName := strings.TrimSpace(t.SensorName)
		if sensorName == "" {
			sensorName = ResolveSensorNameFromFilter(t.Description)
		}
		if sensorName == "" {
			sensorName = ResolveSensorNameFromFilter(t.Title)
		}

		unit := t.Unit
		inferredUnit, _, _ := inferSensorReminderDisplay(t.SensorType, t.AlarmLevel, t.Value)
		if inferredUnit != "" {
			unit = inferredUnit
		}

		payload := telegram.TicketFeedbackAlertPayload{
			TicketNumber: t.TicketNumber,
			SensorName:   sensorName,
			Value:        t.Value,
			Unit:         unit,
			Severity:     t.AlarmLevel,
			Status:       model.TicketStatusProses,
			PICName:      t.PICName,
			Feedback:     strings.TrimSpace(t.FeedbackText),
			EventTime:    baseline,
		}

		if err := telegram.SendTicketFeedbackReminder(assignerChatID, payload); err != nil {
			s.lastSentMu.Lock()
			s.lastSentMap[key] = s.backoffLastSent(time.Now())
			s.lastSentMu.Unlock()
			log.Printf("[TELEGRAM] Gagal kirim reminder umpan balik Tahap 3 ke seluruh penerima (tiket=%s): %v", t.TicketNumber, err)
		} else {
			s.lastSentMu.Lock()
			s.lastSentMap[key] = time.Now()
			s.lastSentMu.Unlock()
			log.Printf("[TELEGRAM] Reminder umpan balik terkirim ke Super Admin/penugas (tiket=%s, sensor=%q)", t.TicketNumber, sensorName)
		}
	}

	// Bersihkan tracking Tahap 3 untuk tiket yang sudah diselesaikan
	s.lastSentMu.Lock()
	for key := range s.lastSentMap {
		if strings.HasPrefix(key, reminderPrefixFeedback) && !activeFeedbackSet[key] {
			delete(s.lastSentMap, key)
			delete(s.cachedDetails, key)
			ticketNum := strings.TrimPrefix(key, reminderPrefixFeedback)
			log.Printf("[TELEGRAM] Reminder Tahap 3 (Umpan Balik) dihentikan (tiket=%s sudah selesai)", ticketNum)
		}
	}
	s.lastSentMu.Unlock()
}

// Helper penentuan satuan dan rentang default jika detail belum ada di cache memori
func inferSensorReminderDisplay(sensorType, severity string, value float64) (string, float64, float64) {
	switch sensorType {
	case "Suhu":
		if severity == "Kritis" {
			return "°C", 30.0, 100.0
		}
		return "°C", 27.0, 29.0
	case "Kelembapan":
		if value <= 29.0 {
			return "%", 0.0, 29.0
		}
		return "%", 71.0, 100.0
	default:
		return "", 0.0, 0.0
	}
}
