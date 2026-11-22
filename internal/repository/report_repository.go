package repository

import (
	"fmt"
	"math"
	"strings"
	"time"

	"server-room-auth/internal/model"
	"server-room-auth/pkg/database"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type IncidentDistributionItem struct {
	SensorCode string  `json:"sensor_code"`
	SensorName string  `json:"sensor_name"`
	Count      int64   `json:"count"`
	Percentage float64 `json:"percentage"`
}

type ConditionDistributionItem struct {
	Condition  string  `json:"condition"`
	Count      int64   `json:"count"`
	Percentage float64 `json:"percentage"`
}

type ReportRepository struct {
	db *gorm.DB
}

func NewReportRepository(db ...*gorm.DB) *ReportRepository {
	d := database.DB
	if len(db) > 0 && db[0] != nil {
		d = db[0]
	}
	return &ReportRepository{db: d}
}

// 9 Sensor Resmi Kanonis SIGMA sesuai urutan standar institusional
var CanonicalSensorOrder = []struct {
	Name string
	Code string
}{
	{Name: "Suhu Ruang Server", Code: "SHU-01"},
	{Name: "Suhu Rak Server", Code: "SHU-02"},
	{Name: "Kelembapan Ruang Server", Code: "HUM-01"},
	{Name: "Kelembapan Rak Server", Code: "HUM-02"},
	{Name: "Deteksi Asap", Code: "SMK-01"},
	{Name: "Pintu Ruang Server", Code: "DOOR-01"},
	{Name: "Deteksi Getaran", Code: "VBR-01"},
	{Name: "Deteksi Kebocoran Air", Code: "LEAK-01"},
	{Name: "Deteksi Gerakan", Code: "MOV-01"},
}

// GetIncidentTicketDistribution menghitung distribusi tiket insiden per sensor
func (r *ReportRepository) GetIncidentTicketDistribution(sensorFilter string, startDate, endDate *time.Time) ([]IncidentDistributionItem, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, nil
	}

	query := r.db.Model(&model.HelpdeskTicket{}).
		Joins("LEFT JOIN alarms ON alarms.id = helpdesk_tickets.alarm_id").
		Joins("LEFT JOIN sensors ON sensors.id = alarms.sensor_id")

	trimmedFilter := strings.TrimSpace(sensorFilter)
	if trimmedFilter != "" && !strings.EqualFold(trimmedFilter, "Semua Sensor") && !strings.EqualFold(trimmedFilter, "all") {
		// Cocokkan apakah filter berupa kode (misal SHU-01) atau nama sensor
		targetName := trimmedFilter
		upper := strings.ToUpper(trimmedFilter)
		for _, s := range CanonicalSensorOrder {
			if s.Code == upper || strings.EqualFold(s.Name, trimmedFilter) {
				targetName = s.Name
				break
			}
		}
		query = query.Where("sensors.sensor_name = ? OR helpdesk_tickets.title LIKE ? OR helpdesk_tickets.description LIKE ?", targetName, "%"+targetName+"%", "%"+targetName+"%")
	}

	if startDate != nil {
		query = query.Where("helpdesk_tickets.created_at >= ?", *startDate)
	}
	if endDate != nil {
		query = query.Where("helpdesk_tickets.created_at <= ?", *endDate)
	}

	var tickets []model.HelpdeskTicket
	if err := query.Preload("Alarm").Preload("Alarm.Sensor").Find(&tickets).Error; err != nil {
		return nil, 0, err
	}

	totalTickets := int64(len(tickets))
	counts := make(map[string]int64)

	// Petakan setiap tiket ke salah satu sensor kanonis
	for _, t := range tickets {
		sName := ""
		if t.Alarm != nil && t.Alarm.Sensor != nil && t.Alarm.Sensor.SensorName != "" {
			sName = t.Alarm.Sensor.SensorName
		} else {
			// Deteksi nama sensor dari isi pesan/judul tiket
			for _, cs := range CanonicalSensorOrder {
				if strings.Contains(t.Description, cs.Name) || strings.Contains(t.Title, cs.Name) ||
					strings.Contains(t.Description, cs.Code) || strings.Contains(t.Title, cs.Code) {
					sName = cs.Name
					break
				}
			}
		}

		if sName == "" {
			sName = "Suhu Ruang Server" // Default fallback
		}
		counts[sName]++
	}

	// Bentuk hasil terurut sesuai standar resmi
	items := make([]IncidentDistributionItem, 0, len(CanonicalSensorOrder))
	for _, cs := range CanonicalSensorOrder {
		c := counts[cs.Name]
		pct := 0.0
		if totalTickets > 0 {
			pct = math.Round((float64(c)/float64(totalTickets)*100)*100) / 100
		}
		items = append(items, IncidentDistributionItem{
			SensorCode: cs.Code,
			SensorName: cs.Name,
			Count:      c,
			Percentage: pct,
		})
	}

	return items, totalTickets, nil
}

// GetConditionDistribution menghitung agregasi kondisi sensor dari rekaman riwayat telemetri & alarm
func (r *ReportRepository) GetConditionDistribution(sensorFilter string, startDate, endDate *time.Time) ([]ConditionDistributionItem, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, nil
	}

	query := r.db.Table("sensor_telemetries").
		Joins("LEFT JOIN alarms ON alarms.sensor_telemetry_id = sensor_telemetries.id").
		Joins("LEFT JOIN sensors ON sensors.id = sensor_telemetries.sensor_id")

	trimmedFilter := strings.TrimSpace(sensorFilter)
	if trimmedFilter != "" && !strings.EqualFold(trimmedFilter, "Semua Sensor") && !strings.EqualFold(trimmedFilter, "all") {
		targetName := trimmedFilter
		upper := strings.ToUpper(trimmedFilter)
		for _, s := range CanonicalSensorOrder {
			if s.Code == upper || strings.EqualFold(s.Name, trimmedFilter) {
				targetName = s.Name
				break
			}
		}
		query = query.Where("sensors.sensor_name = ?", targetName)
	}

	if startDate != nil {
		query = query.Where("sensor_telemetries.recorded_at >= ?", *startDate)
	}
	if endDate != nil {
		query = query.Where("sensor_telemetries.recorded_at <= ?", *endDate)
	}

	type conditionQueryResult struct {
		Condition string `gorm:"column:cond"`
		Count     int64  `gorm:"column:cnt"`
	}

	var results []conditionQueryResult
	err := query.Select(`
		CASE 
			WHEN alarms.alarm_level = 'Offline' THEN 'Offline'
			WHEN alarms.alarm_level = 'Kritis' THEN 'Kritis'
			WHEN alarms.alarm_level = 'Peringatan' THEN 'Peringatan'
			ELSE 'Normal'
		END AS cond,
		COUNT(*) AS cnt
	`).Group("cond").Scan(&results).Error

	if err != nil {
		return nil, 0, err
	}

	counts := map[string]int64{
		model.SeverityNormal:     0,
		model.SeverityPeringatan: 0,
		model.SeverityKritis:     0,
		"Offline":                 0,
	}

	totalRecords := int64(0)
	for _, res := range results {
		counts[res.Condition] += res.Count
		totalRecords += res.Count
	}

	conditionsOrder := []string{model.SeverityNormal, model.SeverityPeringatan, model.SeverityKritis, "Offline"}
	items := make([]ConditionDistributionItem, 0, len(conditionsOrder))
	for _, cName := range conditionsOrder {
		cnt := counts[cName]
		pct := 0.0
		if totalRecords > 0 {
			pct = math.Round((float64(cnt)/float64(totalRecords)*100)*100) / 100
		}
		items = append(items, ConditionDistributionItem{
			Condition:  cName,
			Count:      cnt,
			Percentage: pct,
		})
	}

	return items, totalRecords, nil
}

// GetIncidentTicketsForReport mengambil rekaman tiket lengkap untuk laporan tiket insiden dan kondisi sensor
func (r *ReportRepository) GetIncidentTicketsForReport(sensorFilter string, startDate, endDate *time.Time) ([]model.HelpdeskTicket, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}

	query := r.db.Model(&model.HelpdeskTicket{}).
		Joins("LEFT JOIN alarms ON alarms.id = helpdesk_tickets.alarm_id").
		Joins("LEFT JOIN sensors ON sensors.id = alarms.sensor_id")

	trimmedFilter := strings.TrimSpace(sensorFilter)
	if trimmedFilter != "" && !strings.EqualFold(trimmedFilter, "Semua Sensor") && !strings.EqualFold(trimmedFilter, "all") {
		targetName := trimmedFilter
		upper := strings.ToUpper(trimmedFilter)
		for _, s := range CanonicalSensorOrder {
			if s.Code == upper || strings.EqualFold(s.Name, trimmedFilter) {
				targetName = s.Name
				break
			}
		}
		query = query.Where("sensors.sensor_name = ? OR helpdesk_tickets.title LIKE ? OR helpdesk_tickets.description LIKE ?", targetName, "%"+targetName+"%", "%"+targetName+"%")
	}

	if startDate != nil {
		query = query.Where("helpdesk_tickets.created_at >= ?", *startDate)
	}
	if endDate != nil {
		query = query.Where("helpdesk_tickets.created_at <= ?", *endDate)
	}

	var tickets []model.HelpdeskTicket
	err := query.Preload("Alarm").
		Preload("Alarm.Sensor").
		Order("helpdesk_tickets.created_at DESC").
		Find(&tickets).Error

	return tickets, err
}

// CheckTicketExists memeriksa apakah tiket dengan nomor tertentu sudah tercatat
func (r *ReportRepository) CheckTicketExists(ticketNumber string) (bool, error) {
	if r == nil || r.db == nil || strings.TrimSpace(ticketNumber) == "" {
		return false, nil
	}

	var count int64
	err := r.db.Model(&model.HelpdeskTicket{}).
		Where("LOWER(ticket_number) = ?", strings.ToLower(strings.TrimSpace(ticketNumber))).
		Count(&count).Error

	return count > 0, err
}

// InsertImportedTicket memasukkan tiket hasil impor beserta relasi alarm pendukung
func (r *ReportRepository) InsertImportedTicket(ticket *model.HelpdeskTicket, sensorName string) error {
	if r == nil || r.db == nil || ticket == nil {
		return fmt.Errorf("repository atau entitas tiket bernilai nil")
	}

	return r.db.Transaction(func(tx *gorm.DB) error {
		// 1. Cari sensor yang sesuai
		var sensor model.Sensor
		err := tx.Where("sensor_name = ?", sensorName).First(&sensor).Error
		if err != nil {
			// Coba cari dengan substring
			err = tx.Where("LOWER(sensor_name) LIKE ?", "%"+strings.ToLower(sensorName)+"%").First(&sensor).Error
		}

		var sensorID uuid.UUID
		if err == nil {
			sensorID = sensor.ID
		} else {
			// Fallback ke sensor pertama
			var firstSensor model.Sensor
			if errFirst := tx.First(&firstSensor).Error; errFirst == nil {
				sensorID = firstSensor.ID
			} else {
				sensorID = uuid.New()
			}
		}

		// 2. Buat telemetri dan alarm pendukung jika alarm_id belum terisi
		if ticket.AlarmID == uuid.Nil {
			tel := model.SensorTelemetry{
				ID:          uuid.New(),
				SensorID:    sensorID,
				SensorValue: 1.0,
				RecordedAt:  ticket.CreatedAt,
			}
			if err := tx.Create(&tel).Error; err != nil {
				return err
			}

			alarm := model.Alarm{
				ID:                uuid.New(),
				SensorID:          sensorID,
				SensorTelemetryID: tel.ID,
				AlarmLevel:        ticket.Severity,
				Message:           ticket.Description,
				Status:            ticket.Status,
				TriggeredAt:       ticket.CreatedAt,
			}
			if err := tx.Create(&alarm).Error; err != nil {
				return err
			}

			ticket.AlarmID = alarm.ID
		}

		// 3. Simpan tiket
		if ticket.ID == uuid.Nil {
			ticket.ID = uuid.New()
		}
		if err := tx.Create(ticket).Error; err != nil {
			return err
		}

		// 4. Catat linimasa pembuatan awal
		history := model.HelpdeskTicketHistory{
			ID:          uuid.New(),
			TicketID:    ticket.ID,
			Action:      "Tiket dibuat",
			Description: "Tiket insiden disinkronisasi melalui impor laporan resmi",
			Status:      ticket.Status,
			ActorName:   "Sistem (Impor Laporan)",
			Notes:       "Data tiket disinkronisasi melalui impor laporan resmi",
			CreatedAt:   ticket.CreatedAt,
		}
		return tx.Create(&history).Error
	})
}
