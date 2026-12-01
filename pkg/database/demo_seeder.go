package database

import (
	"fmt"
	"log"
	"math"
	"os"
	"sort"
	"strings"
	"time"

	"server-room-auth/internal/model"
	"server-room-auth/pkg/utils"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// DemoDataset menyimpan seluruh entitas operasional hasil simulasi kronologis yang saling tertaut.
type DemoDataset struct {
	Telemetries     []model.SensorTelemetry
	TrendSummaries  []model.SensorTrendSummary
	Alarms          []model.Alarm
	Tickets         []model.HelpdeskTicket
	TicketHistories []model.HelpdeskTicketHistory
	Notifications   []model.Notification
	ServerAccesses  []model.ServerAccess
}

var demoSensorCodeMap = map[string]string{
	"Suhu Ruang Server":       "SHU-01",
	"Suhu Rak Server":         "SHU-02",
	"Kelembapan Ruang Server": "HUM-01",
	"Kelembapan Rak Server":   "HUM-02",
	"Pintu Ruang Server":      "DOOR-01",
	"Deteksi Gerakan":         "MOV-01",
	"Deteksi Getaran Plafon":  "VBR-01",
	"Deteksi Getaran Rak":     "VBR-02",
	"Deteksi Asap":            "SMK-01",
	"Deteksi Kebocoran Air":   "LEAK-01",
}

// SeedDemoOperationalData menyuntikkan dataset demo terpadu lintas modul apabila SEED_DEMO_DATA=true
// dan tabel operasional masih kosong.
func SeedDemoOperationalData() {
	if !strings.EqualFold(strings.TrimSpace(os.Getenv("SEED_DEMO_DATA")), "true") {
		return
	}
	if DB == nil {
		return
	}

	var telemetryCount, ticketCount, notifCount int64
	if err := DB.Model(&model.SensorTelemetry{}).Count(&telemetryCount).Error; err != nil {
		log.Printf("[SEEDER] Gagal memeriksa jumlah telemetri: %v", err)
		return
	}
	_ = DB.Model(&model.HelpdeskTicket{}).Count(&ticketCount).Error
	_ = DB.Model(&model.Notification{}).Count(&notifCount).Error
	if telemetryCount > 0 || ticketCount > 0 || notifCount > 0 {
		return
	}

	var sensors []model.Sensor
	if err := DB.Find(&sensors).Error; err != nil || len(sensors) == 0 {
		log.Printf("[SEEDER] Master sensor belum tersedia, melewati demo seeder")
		return
	}

	var users []model.User
	if err := DB.Find(&users).Error; err != nil || len(users) == 0 {
		log.Printf("[SEEDER] Master user belum tersedia, melewati demo seeder")
		return
	}

	dataset, err := buildCohesiveDemoDataset(time.Now(), sensors, users)
	if err != nil {
		log.Printf("[SEEDER] Gagal menyusun dataset demo terpadu: %v", err)
		return
	}

	err = DB.Transaction(func(tx *gorm.DB) error {
		if len(dataset.Telemetries) > 0 {
			if err := tx.CreateInBatches(&dataset.Telemetries, 100).Error; err != nil {
				return fmt.Errorf("gagal insert sensor_telemetries: %w", err)
			}
		}
		if len(dataset.TrendSummaries) > 0 {
			if err := tx.CreateInBatches(&dataset.TrendSummaries, 100).Error; err != nil {
				return fmt.Errorf("gagal insert sensor_trend_summaries: %w", err)
			}
		}
		if len(dataset.Alarms) > 0 {
			if err := tx.CreateInBatches(&dataset.Alarms, 100).Error; err != nil {
				return fmt.Errorf("gagal insert alarms: %w", err)
			}
		}
		if len(dataset.Tickets) > 0 {
			if err := tx.CreateInBatches(&dataset.Tickets, 100).Error; err != nil {
				return fmt.Errorf("gagal insert helpdesk_tickets: %w", err)
			}
		}
		if len(dataset.TicketHistories) > 0 {
			if err := tx.CreateInBatches(&dataset.TicketHistories, 100).Error; err != nil {
				return fmt.Errorf("gagal insert helpdesk_ticket_histories: %w", err)
			}
		}
		if len(dataset.Notifications) > 0 {
			if err := tx.CreateInBatches(&dataset.Notifications, 100).Error; err != nil {
				return fmt.Errorf("gagal insert notifications: %w", err)
			}
		}
		if len(dataset.ServerAccesses) > 0 {
			if err := tx.CreateInBatches(&dataset.ServerAccesses, 100).Error; err != nil {
				return fmt.Errorf("gagal insert server_accesses: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		log.Printf("[SEEDER] Transaksi demo seeder gagal: %v", err)
		return
	}

	log.Printf("[SEEDER] Data demo terpadu 30 hari berhasil diinisialisasi (telemetries=%d, trend_summaries=%d, alarms=%d, tickets=%d, histories=%d, notifications=%d, server_accesses=%d)",
		len(dataset.Telemetries),
		len(dataset.TrendSummaries),
		len(dataset.Alarms),
		len(dataset.Tickets),
		len(dataset.TicketHistories),
		len(dataset.Notifications),
		len(dataset.ServerAccesses),
	)
}

type simSensorEvent struct {
	SensorName string
	At         time.Time
	Value      float64
	Level      string // Normal, Peringatan, Kritis
	Duration   int    // durasi opsional untuk pesan telemetri
}

type simState struct {
	sensors     map[string]model.Sensor
	lastSaved   map[uuid.UUID]time.Time
	status      map[uuid.UUID]string
	openTicket  map[uuid.UUID]*model.HelpdeskTicket
	alarmByID   map[uuid.UUID]int // index ke dataset.Alarms
	ticketByNum map[string]int    // index ke dataset.Tickets
	ticketSeq   int
	dataset     *DemoDataset
}

func newSimState(sensors []model.Sensor) *simState {
	sMap := make(map[string]model.Sensor, len(sensors))
	for _, s := range sensors {
		sMap[s.SensorName] = s
	}
	return &simState{
		sensors:     sMap,
		lastSaved:   make(map[uuid.UUID]time.Time),
		status:      make(map[uuid.UUID]string),
		openTicket:  make(map[uuid.UUID]*model.HelpdeskTicket),
		alarmByID:   make(map[uuid.UUID]int),
		ticketByNum: make(map[string]int),
		dataset:     &DemoDataset{},
	}
}

func sensorNormalBaselineValueAt(sensorName string, at time.Time) float64 {
	// Variasi harian, jam, dan menit halus yang tetap ketat di rentang Normal (21.0–24.4 °C & 48.0–55.0 %)
	fracHour := float64(at.Hour()) + float64(at.Minute())/60.0
	hourAngle := (fracHour - 4.0) * math.Pi / 12.0
	dayWave := math.Sin(float64(at.YearDay())*0.6) * 0.4
	diurnal := math.Sin(hourAngle) * 0.5
	microRipple := math.Sin(float64(at.Hour()*60+at.Minute())*0.17) * 0.15
	val := func(base float64) float64 {
		return math.Round((base+diurnal+dayWave+microRipple)*10) / 10
	}

	switch sensorName {
	case "Suhu Ruang Server":
		return val(22.1)
	case "Suhu Rak Server":
		return val(23.3)
	case "Kelembapan Ruang Server":
		return math.Round((52.2-diurnal*2.2+dayWave*3.0+microRipple*2.0)*10) / 10
	case "Kelembapan Rak Server":
		return math.Round((50.4-diurnal*2.0+dayWave*2.6+microRipple*1.8)*10) / 10
	default:
		return 0.0
	}
}

func sensorCodePtr(sensorName string) *string {
	if code, ok := demoSensorCodeMap[sensorName]; ok && code != "" {
		c := code
		return &c
	}
	return nil
}

func cleanTelemetryDescription(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimSuffix(s, ". Harap segera ditindaklanjuti.")
	s = strings.TrimSuffix(s, " Harap segera ditindaklanjuti.")
	s = strings.TrimSuffix(s, "Harap segera ditindaklanjuti.")
	return strings.TrimSpace(s)
}

// recordInitialNormal mencatat titik awal normal harian (Aturan 4 - tanpa alarm & tanpa notifikasi).
func (st *simState) recordInitialNormal(sensorName string, at time.Time) {
	sensor, ok := st.sensors[sensorName]
	if !ok {
		return
	}
	tel := model.SensorTelemetry{
		ID:          uuid.New(),
		SensorID:    sensor.ID,
		SensorValue: sensorNormalBaselineValueAt(sensorName, at),
		RecordedAt:  at,
	}
	st.dataset.Telemetries = append(st.dataset.Telemetries, tel)
	st.lastSaved[sensor.ID] = at
	st.status[sensor.ID] = model.SeverityNormal
}

// advanceRoutineNormalUntil mengisi snapshot rutin Normal per 4 jam sekali (Aturan 4)
// secara independen per sensor sampai batas waktu until.
func (st *simState) advanceRoutineNormalUntil(sensorName string, until time.Time) {
	sensor, ok := st.sensors[sensorName]
	if !ok {
		return
	}
	if st.status[sensor.ID] != model.SeverityNormal {
		return
	}
	last, hasLast := st.lastSaved[sensor.ID]
	if !hasLast {
		return
	}
	for {
		next := last.Add(4 * time.Hour)
		if next.After(until) {
			break
		}
		tel := model.SensorTelemetry{
			ID:          uuid.New(),
			SensorID:    sensor.ID,
			SensorValue: sensorNormalBaselineValueAt(sensorName, next),
			RecordedAt:  next,
		}
		st.dataset.Telemetries = append(st.dataset.Telemetries, tel)
		st.lastSaved[sensor.ID] = next
		last = next
	}
}

// applyReading memproses pembacaan sensor mengikuti persis Aturan 1, 2, 3, dan 4 pada mqtt_subscriber.go.
func (st *simState) applyReading(ev simSensorEvent) (*model.HelpdeskTicket, error) {
	sensor, ok := st.sensors[ev.SensorName]
	if !ok {
		return nil, fmt.Errorf("sensor %q tidak ditemukan pada master data", ev.SensorName)
	}

	// Isi snapshot rutin Normal 4 jam yang terlewat sebelum event ini (hanya jika sebelumnya Normal)
	st.advanceRoutineNormalUntil(ev.SensorName, ev.At.Add(-time.Second))

	prevStatus := st.status[sensor.ID]
	if prevStatus == "" {
		prevStatus = model.SeverityNormal
	}
	lastSaved, hasSaved := st.lastSaved[sensor.ID]

	// Aturan 1: Anomali baru atau pergantian tingkat keparahan
	if ev.Level != model.SeverityNormal && ev.Level != prevStatus {
		tel := model.SensorTelemetry{
			ID:          uuid.New(),
			SensorID:    sensor.ID,
			SensorValue: ev.Value,
			RecordedAt:  ev.At,
		}
		st.dataset.Telemetries = append(st.dataset.Telemetries, tel)

		msg := utils.GenerateTelemetryMessage(sensor.SensorName, sensor.SensorType, ev.Value, ev.Duration)
		alarm := model.Alarm{
			ID:                uuid.New(),
			SensorID:          sensor.ID,
			SensorTelemetryID: tel.ID,
			AlarmLevel:        ev.Level,
			Message:           msg,
			Status:            model.AlarmStatusAktif,
			TriggeredAt:       ev.At,
		}
		st.alarmByID[alarm.ID] = len(st.dataset.Alarms)
		st.dataset.Alarms = append(st.dataset.Alarms, alarm)

		// Anti-spam: transisi Kritis -> Peringatan (membaik) tidak mengirim notifikasi web
		if !(prevStatus == model.SeverityKritis && ev.Level == model.SeverityPeringatan) {
			sID := sensor.ID
			st.dataset.Notifications = append(st.dataset.Notifications, model.Notification{
				ID:          uuid.New(),
				Category:    model.NotificationCategoryGeneral,
				EventType:   model.NotificationEventSensorStatus,
				TargetScope: model.NotificationScopeAll,
				Title:       sensor.SensorName,
				Status:      ev.Level,
				Description: cleanTelemetryDescription(msg),
				SensorCode:  sensorCodePtr(sensor.SensorName),
				ReferenceID: &sID,
				CreatedAt:   ev.At,
			})
		}

		// Auto-create tiket Helpdesk khusus Kritis dengan deduplikasi 1 tiket terbuka per sensor
		var createdTicket *model.HelpdeskTicket
		if ev.Level == model.SeverityKritis {
			if existing, hasOpen := st.openTicket[sensor.ID]; !hasOpen || existing == nil {
				st.ticketSeq++
				tNum := fmt.Sprintf("TKT-%02d", st.ticketSeq)
				tNumCopy := tNum
				ticketAt := ev.At.Add(time.Second)
				desc := fmt.Sprintf("%s. Harap segera ditindaklanjuti.", msg)

				ticket := model.HelpdeskTicket{
					ID:           uuid.New(),
					TicketNumber: tNum,
					AlarmID:      alarm.ID,
					Severity:     model.SeverityKritis,
					Title:        desc,
					Description:  desc,
					Status:       model.TicketStatusAktif,
					CreatedAt:    ticketAt,
				}
				idx := len(st.dataset.Tickets)
				st.dataset.Tickets = append(st.dataset.Tickets, ticket)
				st.ticketByNum[tNum] = idx
				st.openTicket[sensor.ID] = &st.dataset.Tickets[idx]
				createdTicket = &st.dataset.Tickets[idx]

				st.dataset.TicketHistories = append(st.dataset.TicketHistories, model.HelpdeskTicketHistory{
					ID:          uuid.New(),
					TicketID:    ticket.ID,
					Action:      "Tiket dibuat",
					Description: "Tiket insiden dibuat dengan status " + ticket.Status,
					Status:      ticket.Status,
					ActorName:   "Sistem",
					CreatedAt:   ticketAt,
				})

				tID := ticket.ID
				st.dataset.Notifications = append(st.dataset.Notifications, model.Notification{
					ID:           uuid.New(),
					Category:     model.NotificationCategoryTicket,
					EventType:    model.NotificationEventTicketCreated,
					TargetScope:  model.NotificationScopeAdmin,
					Title:        fmt.Sprintf("Tiket Helpdesk %s Dibuat", tNum),
					Status:       model.TicketStatusAktif,
					Description:  cleanTelemetryDescription(msg),
					SensorCode:   sensorCodePtr(sensor.SensorName),
					TicketNumber: &tNumCopy,
					ReferenceID:  &tID,
					CreatedAt:    ticketAt,
				})
			}
		}

		st.status[sensor.ID] = ev.Level
		st.lastSaved[sensor.ID] = ev.At
		return createdTicket, nil
	}

	// Aturan 2: Anomali berkelanjutan pada level yang sama (wajib selisih >= 15 menit, tanpa alarm & tanpa tiket baru)
	if ev.Level != model.SeverityNormal && ev.Level == prevStatus {
		if hasSaved && ev.At.Sub(lastSaved) < 15*time.Minute {
			return nil, fmt.Errorf("pelanggaran aturan 15 menit untuk anomali berlanjut %s: selisih %v", ev.SensorName, ev.At.Sub(lastSaved))
		}
		tel := model.SensorTelemetry{
			ID:          uuid.New(),
			SensorID:    sensor.ID,
			SensorValue: ev.Value,
			RecordedAt:  ev.At,
		}
		st.dataset.Telemetries = append(st.dataset.Telemetries, tel)

		msg := utils.GenerateTelemetryMessage(sensor.SensorName, sensor.SensorType, ev.Value, ev.Duration)
		sID := sensor.ID
		st.dataset.Notifications = append(st.dataset.Notifications, model.Notification{
			ID:          uuid.New(),
			Category:    model.NotificationCategoryGeneral,
			EventType:   model.NotificationEventSensorStatus,
			TargetScope: model.NotificationScopeAll,
			Title:       sensor.SensorName,
			Status:      ev.Level,
			Description: cleanTelemetryDescription(msg),
			SensorCode:  sensorCodePtr(sensor.SensorName),
			ReferenceID: &sID,
			CreatedAt:   ev.At,
		})

		st.lastSaved[sensor.ID] = ev.At
		return nil, nil
	}

	// Aturan 3: Pemulihan kembali ke kondisi Normal
	if ev.Level == model.SeverityNormal && prevStatus != model.SeverityNormal {
		tel := model.SensorTelemetry{
			ID:          uuid.New(),
			SensorID:    sensor.ID,
			SensorValue: ev.Value,
			RecordedAt:  ev.At,
		}
		st.dataset.Telemetries = append(st.dataset.Telemetries, tel)

		// Tandai alarm Peringatan non-tiket yang masih aktif untuk sensor ini sebagai Selesai
		for i := range st.dataset.Alarms {
			if st.dataset.Alarms[i].SensorID == sensor.ID &&
				st.dataset.Alarms[i].AlarmLevel == model.SeverityPeringatan &&
				st.dataset.Alarms[i].Status == model.AlarmStatusAktif {
				rt := ev.At
				st.dataset.Alarms[i].Status = model.AlarmStatusSelesai
				st.dataset.Alarms[i].ResolvedAt = &rt
			}
		}

		recMsg := utils.GetNormalTelemetryMessage(sensor.SensorName, true)
		rt := ev.At
		recAlarm := model.Alarm{
			ID:                uuid.New(),
			SensorID:          sensor.ID,
			SensorTelemetryID: tel.ID,
			AlarmLevel:        model.SeverityNormal,
			Message:           recMsg,
			Status:            model.AlarmStatusSelesai,
			TriggeredAt:       ev.At,
			ResolvedAt:        &rt,
		}
		st.alarmByID[recAlarm.ID] = len(st.dataset.Alarms)
		st.dataset.Alarms = append(st.dataset.Alarms, recAlarm)

		sID := sensor.ID
		st.dataset.Notifications = append(st.dataset.Notifications, model.Notification{
			ID:          uuid.New(),
			Category:    model.NotificationCategoryGeneral,
			EventType:   model.NotificationEventSensorStatus,
			TargetScope: model.NotificationScopeAll,
			Title:       sensor.SensorName,
			Status:      model.SeverityNormal,
			Description: cleanTelemetryDescription(recMsg),
			SensorCode:  sensorCodePtr(sensor.SensorName),
			ReferenceID: &sID,
			CreatedAt:   ev.At,
		})

		st.status[sensor.ID] = model.SeverityNormal
		st.lastSaved[sensor.ID] = ev.At
		return nil, nil
	}

	return nil, nil
}

func (st *simState) assignTicket(ticketNumber string, assigner, pic model.User, notes string, at time.Time) error {
	idx, ok := st.ticketByNum[ticketNumber]
	if !ok {
		return fmt.Errorf("tiket %s tidak ditemukan", ticketNumber)
	}
	if pic.Role != model.RoleSecurity && pic.Role != model.RoleEngineering {
		return fmt.Errorf("PIC %s tidak memiliki role Security/Engineering", pic.Nama)
	}

	t := &st.dataset.Tickets[idx]
	assignerID := assigner.ID
	picID := pic.ID
	atCopy := at

	t.AssignedBy = &assignerID
	t.AssignedTo = &picID
	t.AssignedAt = &atCopy
	if strings.TrimSpace(notes) != "" {
		t.ResolutionNotes = notes
	}

	if aIdx, ok := st.alarmByID[t.AlarmID]; ok {
		if st.dataset.Alarms[aIdx].Status == model.AlarmStatusAktif {
			st.dataset.Alarms[aIdx].Status = model.AlarmStatusDiakui
		}
	}

	st.dataset.TicketHistories = append(st.dataset.TicketHistories, model.HelpdeskTicketHistory{
		ID:          uuid.New(),
		TicketID:    t.ID,
		Action:      "Penugasan",
		Description: fmt.Sprintf("Ditugaskan kepada %s", pic.Nama),
		Status:      t.Status,
		ActorID:     &assignerID,
		ActorName:   assigner.Nama,
		PICID:       &picID,
		PICName:     pic.Nama,
		Notes:       notes,
		CreatedAt:   at,
	})

	tID := t.ID
	tNum := t.TicketNumber
	var sensorCode *string
	alarmMsg := cleanTelemetryDescription(t.Description)
	if aIdx, ok := st.alarmByID[t.AlarmID]; ok {
		sID := st.dataset.Alarms[aIdx].SensorID
		for _, sObj := range st.sensors {
			if sObj.ID == sID {
				sensorCode = sensorCodePtr(sObj.SensorName)
				break
			}
		}
		if st.dataset.Alarms[aIdx].Message != "" {
			alarmMsg = cleanTelemetryDescription(st.dataset.Alarms[aIdx].Message)
		}
	}

	st.dataset.Notifications = append(st.dataset.Notifications, model.Notification{
		ID:           uuid.New(),
		Category:     model.NotificationCategoryTicket,
		EventType:    model.NotificationEventTicketAssigned,
		TargetScope:  model.NotificationScopeUser,
		TargetUserID: &picID,
		Title:        fmt.Sprintf("Tiket Helpdesk %s Ditugaskan Kepada Anda", tNum),
		Status:       model.TicketStatusAktif,
		Description:  alarmMsg,
		SensorCode:   sensorCode,
		TicketNumber: &tNum,
		ReferenceID:  &tID,
		CreatedAt:    at,
	})
	return nil
}

func (st *simState) startWorkingTicket(ticketNumber string, pic model.User, sensorName string, at time.Time) error {
	idx, ok := st.ticketByNum[ticketNumber]
	if !ok {
		return fmt.Errorf("tiket %s tidak ditemukan", ticketNumber)
	}
	t := &st.dataset.Tickets[idx]
	picID := pic.ID
	atCopy := at

	t.Status = model.TicketStatusProses
	t.HandledAt = &atCopy

	alarmMsg := cleanTelemetryDescription(t.Description)
	if aIdx, ok := st.alarmByID[t.AlarmID]; ok {
		st.dataset.Alarms[aIdx].Status = model.AlarmStatusDiakui
		if st.dataset.Alarms[aIdx].Message != "" {
			alarmMsg = cleanTelemetryDescription(st.dataset.Alarms[aIdx].Message)
		}
	}

	st.dataset.TicketHistories = append(st.dataset.TicketHistories, model.HelpdeskTicketHistory{
		ID:          uuid.New(),
		TicketID:    t.ID,
		Action:      "Sedang dikerjakan",
		Description: "Insiden sedang ditangani",
		Status:      model.TicketStatusProses,
		ActorID:     &picID,
		ActorName:   pic.Nama,
		PICID:       &picID,
		PICName:     pic.Nama,
		CreatedAt:   at,
	})

	tID := t.ID
	tNum := t.TicketNumber
	st.dataset.Notifications = append(st.dataset.Notifications, model.Notification{
		ID:           uuid.New(),
		Category:     model.NotificationCategoryTicket,
		EventType:    model.NotificationEventTicketInProgress,
		TargetScope:  model.NotificationScopeAdmin,
		Title:        fmt.Sprintf("Tiket Helpdesk %s Diproses", tNum),
		Status:       "Diproses",
		Description:  alarmMsg,
		SensorCode:   sensorCodePtr(sensorName),
		TicketNumber: &tNum,
		ReferenceID:  &tID,
		CreatedAt:    at,
	})
	return nil
}

func (st *simState) addTicketFeedback(ticketNumber string, pic model.User, feedback string, at time.Time) error {
	idx, ok := st.ticketByNum[ticketNumber]
	if !ok {
		return fmt.Errorf("tiket %s tidak ditemukan", ticketNumber)
	}
	t := &st.dataset.Tickets[idx]
	picID := pic.ID

	t.ResolutionNotes = feedback
	st.dataset.TicketHistories = append(st.dataset.TicketHistories, model.HelpdeskTicketHistory{
		ID:          uuid.New(),
		TicketID:    t.ID,
		Action:      "Umpan balik",
		Description: feedback,
		Status:      model.TicketStatusProses,
		ActorID:     &picID,
		ActorName:   pic.Nama,
		PICID:       &picID,
		PICName:     pic.Nama,
		Notes:       feedback,
		CreatedAt:   at,
	})

	if t.AssignedBy != nil && *t.AssignedBy != uuid.Nil {
		assignerID := *t.AssignedBy
		tID := t.ID
		tNum := t.TicketNumber
		st.dataset.Notifications = append(st.dataset.Notifications, model.Notification{
			ID:           uuid.New(),
			Category:     model.NotificationCategoryTicket,
			EventType:    model.NotificationEventTicketFeedback,
			TargetScope:  model.NotificationScopeUser,
			TargetUserID: &assignerID,
			Title:        fmt.Sprintf("Umpan Balik Tiket Helpdesk %s", tNum),
			Status:       "Diproses",
			Description:  feedback,
			TicketNumber: &tNum,
			ReferenceID:  &tID,
			CreatedAt:    at,
		})
	}
	return nil
}

func (st *simState) resolveTicket(ticketNumber string, resolver, pic model.User, sensorName string, at time.Time) error {
	idx, ok := st.ticketByNum[ticketNumber]
	if !ok {
		return fmt.Errorf("tiket %s tidak ditemukan", ticketNumber)
	}
	t := &st.dataset.Tickets[idx]
	if t.AssignedBy != nil && *t.AssignedBy != resolver.ID {
		return fmt.Errorf("penyelesai tiket %s wajib sama dengan petugas yang menugaskan", ticketNumber)
	}

	resolverID := resolver.ID
	picID := pic.ID
	atCopy := at

	t.Status = model.TicketStatusSelesai
	t.ClosedAt = &atCopy
	t.ClosedBy = &resolverID

	alarmMsg := cleanTelemetryDescription(t.Description)
	if aIdx, ok := st.alarmByID[t.AlarmID]; ok {
		st.dataset.Alarms[aIdx].Status = model.AlarmStatusSelesai
		st.dataset.Alarms[aIdx].ResolvedAt = &atCopy
		if st.dataset.Alarms[aIdx].Message != "" {
			alarmMsg = cleanTelemetryDescription(st.dataset.Alarms[aIdx].Message)
		}
		delete(st.openTicket, st.dataset.Alarms[aIdx].SensorID)
	}

	st.dataset.TicketHistories = append(st.dataset.TicketHistories, model.HelpdeskTicketHistory{
		ID:          uuid.New(),
		TicketID:    t.ID,
		Action:      "Selesai",
		Description: "Tiket telah selesai ditangani",
		Status:      model.TicketStatusSelesai,
		ActorID:     &resolverID,
		ActorName:   resolver.Nama,
		PICID:       &picID,
		PICName:     pic.Nama,
		CreatedAt:   at,
	})

	tID := t.ID
	tNum := t.TicketNumber
	st.dataset.Notifications = append(st.dataset.Notifications, model.Notification{
		ID:           uuid.New(),
		Category:     model.NotificationCategoryTicket,
		EventType:    model.NotificationEventTicketResolved,
		TargetScope:  model.NotificationScopeAdmin,
		Title:        fmt.Sprintf("Tiket Helpdesk %s Selesai", tNum),
		Status:       model.TicketStatusSelesai,
		Description:  alarmMsg,
		SensorCode:   sensorCodePtr(sensorName),
		TicketNumber: &tNum,
		ReferenceID:  &tID,
		CreatedAt:    at,
	})
	return nil
}

func (st *simState) recordServerAccess(u model.User, purpose string, entryAt, exitAt time.Time) {
	p := purpose
	ex := exitAt
	st.dataset.ServerAccesses = append(st.dataset.ServerAccesses, model.ServerAccess{
		ID:               uuid.New(),
		UserID:           u.ID,
		NIK:              u.NIK,
		Purpose:          &p,
		EntryTime:        entryAt,
		ExitTime:         &ex,
		VerificationMode: "HIKVision",
		Status:           model.ServerAccessStatusCompleted,
		CreatedAt:        entryAt,
		UpdatedAt:        exitAt,
	})
}

// buildCohesiveDemoDataset menyusun dataset 2 hari (Kemarin & Hari Ini WIB) yang 100% koheren lintas modul.
func buildCohesiveDemoDataset(now time.Time, sensors []model.Sensor, users []model.User) (*DemoDataset, error) {
	loc := time.FixedZone("WIB", 7*3600)
	nowWIB := now.In(loc).Truncate(time.Second)

	// Cari aktor resmi dari master users
	findUserByNIKOrRole := func(nik, fallbackRole string) (model.User, error) {
		for _, u := range users {
			if u.NIK == nik {
				return u, nil
			}
		}
		for _, u := range users {
			if u.Role == fallbackRole {
				return u, nil
			}
		}
		return model.User{}, fmt.Errorf("user dengan NIK %s / role %s tidak ditemukan", nik, fallbackRole)
	}

	userNabil, err := findUserByNIKOrRole("0432.00000", model.RoleSuperAdmin)
	if err != nil {
		return nil, err
	}
	userAgung, err := findUserByNIKOrRole("0715.02124", model.RoleSuperAdmin)
	if err != nil {
		return nil, err
	}
	userRani, err := findUserByNIKOrRole("0518.02163", model.RoleITSupport)
	if err != nil {
		return nil, err
	}
	userAli, err := findUserByNIKOrRole("0416.02134", model.RoleEngineering)
	if err != nil {
		return nil, err
	}
	userImron, err := findUserByNIKOrRole("0220.02199", model.RoleEngineering)
	if err != nil {
		return nil, err
	}
	userSuhartono, err := findUserByNIKOrRole("0220.02202", model.RoleSecurity)
	if err != nil {
		return nil, err
	}
	userAngga, err := findUserByNIKOrRole("0120.02213", model.RoleEngineering)
	if err != nil {
		return nil, err
	}

	st := newSimState(sensors)

	todayStart := time.Date(nowWIB.Year(), nowWIB.Month(), nowWIB.Day(), 0, 0, 0, 0, loc)
	dayOffsetAt := func(daysAgo, h, m, s int) time.Time {
		return todayStart.AddDate(0, 0, -daysAgo).Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute + time.Duration(s)*time.Second)
	}
	day1At := func(h, m, s int) time.Time {
		return dayOffsetAt(1, h, m, s)
	}

	canonicalSensors := []string{
		"Suhu Ruang Server",
		"Suhu Rak Server",
		"Kelembapan Ruang Server",
		"Kelembapan Rak Server",
		"Pintu Ruang Server",
		"Deteksi Gerakan",
		"Deteksi Getaran Plafon",
		"Deteksi Getaran Rak",
		"Deteksi Asap",
		"Deteksi Kebocoran Air",
	}

	// 1. Titik awal 30 hari penuh (H-29 00:01:00 WIB) untuk seluruh 10 sensor (Normal)
	for _, sName := range canonicalSensors {
		st.recordInitialNormal(sName, dayOffsetAt(29, 0, 1, 0))
	}

	// =========================================================================
	// HISTORIS 30 HARI (H-24 s/d H-3, DALAM RETENSI NOTIFIKASI 28 HARI): 5 INSIDEN
	// =========================================================================

	// Insiden H-24 (10:15 - 10:42): SHU-01 Kritis -> TKT-01 Selesai + ServerAccess Ali Ridho Arifi
	if _, err := st.applyReading(simSensorEvent{
		SensorName: "Suhu Ruang Server", At: dayOffsetAt(24, 10, 15, 0), Value: 30.4, Level: model.SeverityKritis,
	}); err != nil {
		return nil, err
	}
	if err := st.assignTicket("TKT-01", userNabil, userAli, "Suhu ruang server mencapai 30.4 °C, mohon cek unit AC cadangan.", dayOffsetAt(24, 10, 18, 0)); err != nil {
		return nil, err
	}
	if err := st.startWorkingTicket("TKT-01", userAli, "Suhu Ruang Server", dayOffsetAt(24, 10, 20, 0)); err != nil {
		return nil, err
	}
	if _, err := st.applyReading(simSensorEvent{
		SensorName: "Suhu Ruang Server", At: dayOffsetAt(24, 10, 35, 0), Value: 30.1, Level: model.SeverityKritis,
	}); err != nil {
		return nil, err
	}
	if _, err := st.applyReading(simSensorEvent{
		SensorName: "Suhu Ruang Server", At: dayOffsetAt(24, 10, 38, 0), Value: 22.3, Level: model.SeverityNormal,
	}); err != nil {
		return nil, err
	}
	if err := st.addTicketFeedback("TKT-01", userAli, "Unit AC cadangan diaktifkan dan thermostat AC utama dikalibrasi ulang.", dayOffsetAt(24, 10, 40, 0)); err != nil {
		return nil, err
	}
	st.recordServerAccess(userAli, model.PurposeMaintenanceServer, dayOffsetAt(24, 10, 20, 0), dayOffsetAt(24, 10, 41, 0))
	if err := st.resolveTicket("TKT-01", userNabil, userAli, "Suhu Ruang Server", dayOffsetAt(24, 10, 42, 0)); err != nil {
		return nil, err
	}

	// Insiden H-18 (14:10 - 14:32): HUM-01 Peringatan berlanjut +15 menit -> Pulih Normal (tanpa tiket)
	for _, ev := range []simSensorEvent{
		{SensorName: "Kelembapan Ruang Server", At: dayOffsetAt(18, 14, 10, 0), Value: 66.0, Level: model.SeverityPeringatan},
		{SensorName: "Kelembapan Ruang Server", At: dayOffsetAt(18, 14, 25, 0), Value: 67.2, Level: model.SeverityPeringatan},
		{SensorName: "Kelembapan Ruang Server", At: dayOffsetAt(18, 14, 32, 0), Value: 52.0, Level: model.SeverityNormal},
	} {
		if _, err := st.applyReading(ev); err != nil {
			return nil, err
		}
	}

	// Insiden H-12 (09:20 - 09:48): HUM-02 Kritis -> TKT-02 Selesai + ServerAccess M. Imron
	if _, err := st.applyReading(simSensorEvent{
		SensorName: "Kelembapan Rak Server", At: dayOffsetAt(12, 9, 20, 0), Value: 73.5, Level: model.SeverityKritis,
	}); err != nil {
		return nil, err
	}
	if err := st.assignTicket("TKT-02", userRani, userImron, "Kelembapan rak server tinggi (73.5%), mohon periksa dehumidifier rak.", dayOffsetAt(12, 9, 23, 0)); err != nil {
		return nil, err
	}
	if err := st.startWorkingTicket("TKT-02", userImron, "Kelembapan Rak Server", dayOffsetAt(12, 9, 25, 0)); err != nil {
		return nil, err
	}
	if _, err := st.applyReading(simSensorEvent{
		SensorName: "Kelembapan Rak Server", At: dayOffsetAt(12, 9, 40, 0), Value: 72.8, Level: model.SeverityKritis,
	}); err != nil {
		return nil, err
	}
	if _, err := st.applyReading(simSensorEvent{
		SensorName: "Kelembapan Rak Server", At: dayOffsetAt(12, 9, 43, 0), Value: 50.2, Level: model.SeverityNormal,
	}); err != nil {
		return nil, err
	}
	if err := st.addTicketFeedback("TKT-02", userImron, "Tangki penampung dehumidifier dikosongkan dan ventilasi rak dibuka normal.", dayOffsetAt(12, 9, 45, 0)); err != nil {
		return nil, err
	}
	st.recordServerAccess(userImron, model.PurposeTroubleshooting, dayOffsetAt(12, 9, 25, 0), dayOffsetAt(12, 9, 46, 0))
	if err := st.resolveTicket("TKT-02", userRani, userImron, "Kelembapan Rak Server", dayOffsetAt(12, 9, 48, 0)); err != nil {
		return nil, err
	}

	// Insiden H-6 (13:10 - 13:35): SHU-02 Kritis -> TKT-03 Selesai + ServerAccess Ali Ridho Arifi
	if _, err := st.applyReading(simSensorEvent{
		SensorName: "Suhu Rak Server", At: dayOffsetAt(6, 13, 10, 0), Value: 30.8, Level: model.SeverityKritis,
	}); err != nil {
		return nil, err
	}
	if err := st.assignTicket("TKT-03", userAgung, userAli, "Suhu rak server melonjak ke 30.8 °C, mohon cek kipas exhaust rak.", dayOffsetAt(6, 13, 13, 0)); err != nil {
		return nil, err
	}
	if err := st.startWorkingTicket("TKT-03", userAli, "Suhu Rak Server", dayOffsetAt(6, 13, 15, 0)); err != nil {
		return nil, err
	}
	if _, err := st.applyReading(simSensorEvent{
		SensorName: "Suhu Rak Server", At: dayOffsetAt(6, 13, 30, 0), Value: 30.3, Level: model.SeverityKritis,
	}); err != nil {
		return nil, err
	}
	if _, err := st.applyReading(simSensorEvent{
		SensorName: "Suhu Rak Server", At: dayOffsetAt(6, 13, 32, 0), Value: 23.2, Level: model.SeverityNormal,
	}); err != nil {
		return nil, err
	}
	if err := st.addTicketFeedback("TKT-03", userAli, "Kipas exhaust rak server atas diganti baru dan aliran udara rak kembali optimal.", dayOffsetAt(6, 13, 33, 0)); err != nil {
		return nil, err
	}
	st.recordServerAccess(userAli, model.PurposeMaintenanceServer, dayOffsetAt(6, 13, 15, 0), dayOffsetAt(6, 13, 34, 0))
	if err := st.resolveTicket("TKT-03", userAgung, userAli, "Suhu Rak Server", dayOffsetAt(6, 13, 35, 0)); err != nil {
		return nil, err
	}

	// Insiden H-3 (16:05 - 16:12): DOOR-01 Peringatan singkat -> Pulih Normal (tanpa tiket)
	for _, ev := range []simSensorEvent{
		{SensorName: "Pintu Ruang Server", At: dayOffsetAt(3, 16, 5, 0), Value: 1.0, Level: model.SeverityPeringatan},
		{SensorName: "Pintu Ruang Server", At: dayOffsetAt(3, 16, 12, 0), Value: 0.0, Level: model.SeverityNormal},
	} {
		if _, err := st.applyReading(ev); err != nil {
			return nil, err
		}
	}

	// =========================================================================
	// HARI KEMARIN (H-1): 4 INSIDEN TERKENDALI + SNAPSHOT RUTIN PER 4 JAM
	// =========================================================================

	// Insiden Kemarin 1 (07:15 - 07:35): SHU-01 Peringatan berlanjut +15 menit -> Pulih Normal (tanpa tiket)
	for _, ev := range []simSensorEvent{
		{SensorName: "Suhu Ruang Server", At: day1At(7, 15, 0), Value: 27.8, Level: model.SeverityPeringatan},
		{SensorName: "Suhu Ruang Server", At: day1At(7, 30, 0), Value: 27.9, Level: model.SeverityPeringatan},
		{SensorName: "Suhu Ruang Server", At: day1At(7, 35, 0), Value: 22.5, Level: model.SeverityNormal},
	} {
		if _, err := st.applyReading(ev); err != nil {
			return nil, err
		}
	}

	// Insiden Kemarin 2 (09:05 - 09:28): LEAK-01 Kritis -> TKT-04 Selesai + ServerAccess Ali Ridho Arifi
	if _, err := st.applyReading(simSensorEvent{
		SensorName: "Deteksi Kebocoran Air", At: day1At(9, 5, 0), Value: 1.0, Level: model.SeverityKritis,
	}); err != nil {
		return nil, err
	}
	if err := st.assignTicket("TKT-04", userNabil, userAli, "Segera cek area saluran pembuangan AC di ruang server.", day1At(9, 8, 0)); err != nil {
		return nil, err
	}
	if err := st.startWorkingTicket("TKT-04", userAli, "Deteksi Kebocoran Air", day1At(9, 10, 0)); err != nil {
		return nil, err
	}
	if _, err := st.applyReading(simSensorEvent{
		SensorName: "Deteksi Kebocoran Air", At: day1At(9, 20, 0), Value: 1.0, Level: model.SeverityKritis,
	}); err != nil {
		return nil, err
	}
	if _, err := st.applyReading(simSensorEvent{
		SensorName: "Deteksi Kebocoran Air", At: day1At(9, 23, 30), Value: 0.0, Level: model.SeverityNormal,
	}); err != nil {
		return nil, err
	}
	if err := st.addTicketFeedback("TKT-04", userAli, "Kondensasi pipa pembuangan AC sudah dibersihkan dan selang drainase dikencangkan.", day1At(9, 25, 0)); err != nil {
		return nil, err
	}
	st.recordServerAccess(userAli, model.PurposeTroubleshooting, day1At(9, 10, 0), day1At(9, 26, 0))
	if err := st.resolveTicket("TKT-04", userNabil, userAli, "Deteksi Kebocoran Air", day1At(9, 28, 0)); err != nil {
		return nil, err
	}

	// Insiden Kemarin 3 (13:40 - 13:44): DOOR-01 Peringatan singkat < 15 menit -> Pulih Normal (tanpa tiket)
	for _, ev := range []simSensorEvent{
		{SensorName: "Pintu Ruang Server", At: day1At(13, 40, 0), Value: 1.0, Level: model.SeverityPeringatan, Duration: 5},
		{SensorName: "Pintu Ruang Server", At: day1At(13, 44, 15), Value: 0.0, Level: model.SeverityNormal},
	} {
		if _, err := st.applyReading(ev); err != nil {
			return nil, err
		}
	}

	// Insiden Kemarin 4 (15:00 - 15:24): SMK-01 Kritis -> TKT-05 Selesai + ServerAccess M. Imron
	if _, err := st.applyReading(simSensorEvent{
		SensorName: "Deteksi Asap", At: day1At(15, 0, 0), Value: 1.0, Level: model.SeverityKritis,
	}); err != nil {
		return nil, err
	}
	if err := st.assignTicket("TKT-05", userAgung, userImron, "Cek panel listrik dan unit UPS segera, sensor asap aktif.", day1At(15, 3, 0)); err != nil {
		return nil, err
	}
	if err := st.startWorkingTicket("TKT-05", userImron, "Deteksi Asap", day1At(15, 5, 0)); err != nil {
		return nil, err
	}
	if _, err := st.applyReading(simSensorEvent{
		SensorName: "Deteksi Asap", At: day1At(15, 15, 0), Value: 1.0, Level: model.SeverityKritis,
	}); err != nil {
		return nil, err
	}
	if _, err := st.applyReading(simSensorEvent{
		SensorName: "Deteksi Asap", At: day1At(15, 18, 45), Value: 0.0, Level: model.SeverityNormal,
	}); err != nil {
		return nil, err
	}
	if err := st.addTicketFeedback("TKT-05", userImron, "Debu tebal pada kipas UPS sudah dibersihkan dan sirkulasi ruang server kembali normal.", day1At(15, 20, 0)); err != nil {
		return nil, err
	}
	st.recordServerAccess(userImron, model.PurposeTroubleshooting, day1At(15, 5, 0), day1At(15, 22, 0))
	if err := st.resolveTicket("TKT-05", userAgung, userImron, "Deteksi Asap", day1At(15, 24, 0)); err != nil {
		return nil, err
	}

	// =========================================================================
	// HARI INI (H-0 - RELATIF TERHADAP time.Now() WIB): 4 INSIDEN TERBARU
	// =========================================================================

	// Insiden Hari Ini 1 (now-95m .. now-90m): HUM-01 Peringatan singkat -> Pulih Normal
	for _, ev := range []simSensorEvent{
		{SensorName: "Kelembapan Ruang Server", At: nowWIB.Add(-95 * time.Minute), Value: 65.5, Level: model.SeverityPeringatan},
		{SensorName: "Kelembapan Ruang Server", At: nowWIB.Add(-90 * time.Minute), Value: 53.0, Level: model.SeverityNormal},
	} {
		if _, err := st.applyReading(ev); err != nil {
			return nil, err
		}
	}

	// Insiden Hari Ini 2 (now-55m .. now-37m): MOV-01 Kritis (ruangan kosong!) -> TKT-06 Proses + Feedback PIC + ServerAccess Suhartono
	if _, err := st.applyReading(simSensorEvent{
		SensorName: "Deteksi Gerakan", At: nowWIB.Add(-55 * time.Minute), Value: 1.0, Level: model.SeverityKritis,
	}); err != nil {
		return nil, err
	}
	if err := st.assignTicket("TKT-06", userRani, userSuhartono, "Terdeteksi gerakan saat tidak ada jadwal akses ruang server, mohon cek lokasi.", nowWIB.Add(-52*time.Minute)); err != nil {
		return nil, err
	}
	if err := st.startWorkingTicket("TKT-06", userSuhartono, "Deteksi Gerakan", nowWIB.Add(-48*time.Minute)); err != nil {
		return nil, err
	}
	if _, err := st.applyReading(simSensorEvent{
		SensorName: "Deteksi Gerakan", At: nowWIB.Add(-40 * time.Minute), Value: 0.0, Level: model.SeverityNormal,
	}); err != nil {
		return nil, err
	}
	if err := st.addTicketFeedback("TKT-06", userSuhartono, "Pengecekan fisik ruang server selesai, tidak ditemukan aktivitas mencurigakan dan pintu terkunci rapat.", nowWIB.Add(-38*time.Minute)); err != nil {
		return nil, err
	}
	st.recordServerAccess(userSuhartono, model.PurposePengelolaanKeamanan, nowWIB.Add(-48*time.Minute), nowWIB.Add(-37*time.Minute))

	// Insiden Hari Ini 3 (now-25m .. now-10m): SHU-02 Kritis berlanjut +15m -> TKT-07 Aktif (belum ditugaskan, siap uji Assign PIC)
	if _, err := st.applyReading(simSensorEvent{
		SensorName: "Suhu Rak Server", At: nowWIB.Add(-25 * time.Minute), Value: 30.5, Level: model.SeverityKritis,
	}); err != nil {
		return nil, err
	}
	if _, err := st.applyReading(simSensorEvent{
		SensorName: "Suhu Rak Server", At: nowWIB.Add(-10 * time.Minute), Value: 30.8, Level: model.SeverityKritis,
	}); err != nil {
		return nil, err
	}

	// Insiden Hari Ini 4 (now-15m .. now-2m): SHU-01 Kritis -> Degradasi Peringatan (anti-spam) -> Normal -> TKT-08 Selesai
	if _, err := st.applyReading(simSensorEvent{
		SensorName: "Suhu Ruang Server", At: nowWIB.Add(-15*time.Minute - time.Second), Value: 30.0, Level: model.SeverityKritis,
	}); err != nil {
		return nil, err
	}
	if err := st.assignTicket("TKT-08", userNabil, userAli, "Suhu ruang server naik ke 30 °C, mohon cek unit AC utama.", nowWIB.Add(-13*time.Minute)); err != nil {
		return nil, err
	}
	if err := st.startWorkingTicket("TKT-08", userAli, "Suhu Ruang Server", nowWIB.Add(-11*time.Minute)); err != nil {
		return nil, err
	}
	if _, err := st.applyReading(simSensorEvent{
		SensorName: "Suhu Ruang Server", At: nowWIB.Add(-8 * time.Minute), Value: 28.0, Level: model.SeverityPeringatan,
	}); err != nil {
		return nil, err
	}
	if _, err := st.applyReading(simSensorEvent{
		SensorName: "Suhu Ruang Server", At: nowWIB.Add(-5 * time.Minute), Value: 22.5, Level: model.SeverityNormal,
	}); err != nil {
		return nil, err
	}
	if err := st.addTicketFeedback("TKT-08", userAli, "Filter AC ruang server dibersihkan dan setpoint pendingin diturunkan ke 20 °C.", nowWIB.Add(-4*time.Minute)); err != nil {
		return nil, err
	}
	st.recordServerAccess(userAli, model.PurposeMaintenanceServer, nowWIB.Add(-11*time.Minute), nowWIB.Add(-3*time.Minute))
	if err := st.resolveTicket("TKT-08", userNabil, userAli, "Suhu Ruang Server", nowWIB.Add(-2*time.Minute)); err != nil {
		return nil, err
	}

	// Lengkapi snapshot rutin Normal per 4 jam hingga nowWIB - 1 menit untuk seluruh sensor yang saat ini Normal
	cutoffEnd := nowWIB.Add(-1 * time.Minute)
	for _, sName := range canonicalSensors {
		st.advanceRoutineNormalUntil(sName, cutoffEnd)
	}

	// Contoh notifikasi aktivitas personal yang tertaut ke entitas riil (hanya tampil di akun pelaku)
	nabilID := userNabil.ID
	raniID := userRani.ID
	anggaID := userAngga.ID
	if shuSensor, ok := st.sensors["Suhu Ruang Server"]; ok {
		sID := shuSensor.ID
		st.dataset.Notifications = append(st.dataset.Notifications, model.Notification{
			ID:           uuid.New(),
			Category:     model.NotificationCategoryGeneral,
			EventType:    model.NotificationEventThresholdUpdated,
			TargetScope:  model.NotificationScopeUser,
			TargetUserID: &nabilID,
			Title:        "Threshold Berhasil Diubah",
			Status:       "",
			Description:  "Threshold sensor suhu ruang server berhasil diubah.",
			SensorCode:   sensorCodePtr(shuSensor.SensorName),
			ReferenceID:  &sID,
			CreatedAt:    nowWIB.Add(-20 * time.Minute),
		})
	}
	st.dataset.Notifications = append(st.dataset.Notifications,
		// Notifikasi aktivitas User Management oleh Nabil (Super Admin)
		model.Notification{
			ID:           uuid.New(),
			Category:     model.NotificationCategoryGeneral,
			EventType:    model.NotificationEventUserCreated,
			TargetScope:  model.NotificationScopeUser,
			TargetUserID: &nabilID,
			Title:        "Pengguna Baru Ditambahkan",
			Status:       "",
			Description:  fmt.Sprintf("Akun “%s” berhasil ditambahkan ke sistem.", userAngga.Nama),
			ReferenceID:  &anggaID,
			CreatedAt:    nowWIB.Add(-22 * time.Minute),
		},
		model.Notification{
			ID:           uuid.New(),
			Category:     model.NotificationCategoryGeneral,
			EventType:    model.NotificationEventUserUpdated,
			TargetScope:  model.NotificationScopeUser,
			TargetUserID: &nabilID,
			Title:        "Pengguna Berhasil Diubah",
			Status:       "",
			Description:  fmt.Sprintf("Akun “%s” berhasil diubah.", userAngga.Nama),
			ReferenceID:  &anggaID,
			CreatedAt:    nowWIB.Add(-18 * time.Minute),
		},
		// Notifikasi aktivitas Restore (Export & Import) oleh Nabil (Super Admin)
		model.Notification{
			ID:           uuid.New(),
			Category:     model.NotificationCategoryGeneral,
			EventType:    model.NotificationEventRestoreImported,
			TargetScope:  model.NotificationScopeUser,
			TargetUserID: &nabilID,
			Title:        "Import Berhasil",
			Status:       "",
			Description:  "Data Restore berhasil diimpor.",
			CreatedAt:    nowWIB.Add(-8 * time.Minute),
		},
		model.Notification{
			ID:           uuid.New(),
			Category:     model.NotificationCategoryGeneral,
			EventType:    model.NotificationEventRestoreExported,
			TargetScope:  model.NotificationScopeUser,
			TargetUserID: &nabilID,
			Title:        "Export Berhasil",
			Status:       "",
			Description:  "Data Restore berhasil diekspor.",
			CreatedAt:    nowWIB.Add(-5 * time.Minute),
		},
		// Notifikasi aktivitas Server Access Export oleh Nabil
		model.Notification{
			ID:           uuid.New(),
			Category:     model.NotificationCategoryGeneral,
			EventType:    model.NotificationEventServerAccessExport,
			TargetScope:  model.NotificationScopeUser,
			TargetUserID: &nabilID,
			Title:        "Export Berhasil",
			Status:       "",
			Description:  "Data Server Access berhasil diekspor.",
			CreatedAt:    nowWIB.Add(-1 * time.Minute),
		},
		// Notifikasi aktivitas Report Export oleh Rani (IT Support)
		model.Notification{
			ID:           uuid.New(),
			Category:     model.NotificationCategoryGeneral,
			EventType:    model.NotificationEventReportExported,
			TargetScope:  model.NotificationScopeUser,
			TargetUserID: &raniID,
			Title:        "Export Berhasil",
			Status:       "",
			Description:  "Data Report berhasil diekspor.",
			CreatedAt:    nowWIB.Add(-6 * time.Minute),
		},
	)

	// Urutkan seluruh koleksi kronologis secara rapi
	sort.Slice(st.dataset.Telemetries, func(i, j int) bool {
		return st.dataset.Telemetries[i].RecordedAt.Before(st.dataset.Telemetries[j].RecordedAt)
	})

	// Bangun ringkasan tren 10 menit (sensor_trend_summaries) dari telemetri 4 sensor suhu & kelembapan
	envSensorNames := []string{
		"Suhu Ruang Server",
		"Suhu Rak Server",
		"Kelembapan Ruang Server",
		"Kelembapan Rak Server",
	}
	envSensorIDs := make(map[uuid.UUID]bool, 4)
	for _, sName := range envSensorNames {
		if sObj, ok := st.sensors[sName]; ok {
			envSensorIDs[sObj.ID] = true
		}
	}

	alarmTelIDs := make(map[uuid.UUID]bool, len(st.dataset.Alarms))
	for _, al := range st.dataset.Alarms {
		alarmTelIDs[al.SensorTelemetryID] = true
	}

	type trendKey struct {
		sensorID    uuid.UUID
		bucketStart time.Time
	}
	trendMap := make(map[trendKey]*model.SensorTrendSummary)
	telsBySensor := make(map[uuid.UUID][]model.SensorTelemetry, 4)
	for _, tel := range st.dataset.Telemetries {
		if !envSensorIDs[tel.SensorID] {
			continue
		}
		telsBySensor[tel.SensorID] = append(telsBySensor[tel.SensorID], tel)
		local := tel.RecordedAt.In(loc)
		slotMinute := (local.Minute() / 10) * 10
		bStart := time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), slotMinute, 0, 0, loc).UTC()
		k := trendKey{sensorID: tel.SensorID, bucketStart: bStart}
		if cur, exists := trendMap[k]; exists {
			cur.SumValue += tel.SensorValue
			cur.SampleCount++
			cur.AvgValue = cur.SumValue / float64(cur.SampleCount)
			cur.UpdatedAt = tel.RecordedAt.UTC()
		} else {
			trendMap[k] = &model.SensorTrendSummary{
				ID:          uuid.New(),
				SensorID:    tel.SensorID,
				BucketStart: bStart,
				AvgValue:    tel.SensorValue,
				SumValue:    tel.SensorValue,
				SampleCount: 1,
				UpdatedAt:   tel.RecordedAt.UTC(),
			}
		}
	}

	// Lengkapi slot 10 menit hari ini (00:00 WIB s/d nowWIB) untuk simulasi aliran MQTT berkala tanpa men-spam sensor_telemetries
	todayStartWIB := time.Date(nowWIB.Year(), nowWIB.Month(), nowWIB.Day(), 0, 0, 0, 0, loc)
	for _, sName := range envSensorNames {
		sObj, ok := st.sensors[sName]
		if !ok {
			continue
		}
		sensorTels := telsBySensor[sObj.ID]
		telIdx := 0
		var lastTel *model.SensorTelemetry
		for slot := todayStartWIB; slot.Before(nowWIB); slot = slot.Add(10 * time.Minute) {
			for telIdx < len(sensorTels) && !sensorTels[telIdx].RecordedAt.After(slot) {
				tCopy := sensorTels[telIdx]
				lastTel = &tCopy
				telIdx++
			}
			bStart := slot.UTC()
			k := trendKey{sensorID: sObj.ID, bucketStart: bStart}
			if _, exists := trendMap[k]; exists {
				continue
			}

			sampleAt := slot.Add(5 * time.Minute)
			if sampleAt.After(nowWIB) {
				sampleAt = nowWIB.Add(-1 * time.Minute)
				if sampleAt.Before(slot) {
					sampleAt = slot
				}
			}

			val := sensorNormalBaselineValueAt(sName, sampleAt)
			if lastTel != nil && alarmTelIDs[lastTel.ID] {
				// Pertahankan nilai kondisi anomali jika sensor sedang dalam insiden aktif
				val = lastTel.SensorValue
			}
			sumV := math.Round((val*3.0)*10) / 10
			trendMap[k] = &model.SensorTrendSummary{
				ID:          uuid.New(),
				SensorID:    sObj.ID,
				BucketStart: bStart,
				AvgValue:    sumV / 3.0,
				SumValue:    sumV,
				SampleCount: 3,
				UpdatedAt:   sampleAt.UTC(),
			}
		}
	}

	for _, item := range trendMap {
		st.dataset.TrendSummaries = append(st.dataset.TrendSummaries, *item)
	}
	sort.Slice(st.dataset.TrendSummaries, func(i, j int) bool {
		if st.dataset.TrendSummaries[i].BucketStart.Equal(st.dataset.TrendSummaries[j].BucketStart) {
			return st.dataset.TrendSummaries[i].SensorID.String() < st.dataset.TrendSummaries[j].SensorID.String()
		}
		return st.dataset.TrendSummaries[i].BucketStart.Before(st.dataset.TrendSummaries[j].BucketStart)
	})
	sort.Slice(st.dataset.Alarms, func(i, j int) bool {
		return st.dataset.Alarms[i].TriggeredAt.Before(st.dataset.Alarms[j].TriggeredAt)
	})
	sort.Slice(st.dataset.Notifications, func(i, j int) bool {
		return st.dataset.Notifications[i].CreatedAt.Before(st.dataset.Notifications[j].CreatedAt)
	})
	sort.Slice(st.dataset.ServerAccesses, func(i, j int) bool {
		return st.dataset.ServerAccesses[i].EntryTime.Before(st.dataset.ServerAccesses[j].EntryTime)
	})

	return st.dataset, nil
}
