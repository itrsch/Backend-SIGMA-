package repository

import (
	"testing"
	"time"

	"server-room-auth/internal/model"

	"github.com/google/uuid"
)

func TestReportConditionDistribution_DedupMultipleAlarmsAndEvaluateUnalarmed(t *testing.T) {
	db := openTestPostgresDB(t)
	repo := NewReportRepository(db)

	sensorName := "Test Report Suhu " + uuid.NewString()[:8]
	sensor := model.Sensor{
		ID:         uuid.New(),
		SensorName: sensorName,
		SensorType: "Suhu",
		Unit:       "°C",
	}
	if err := db.Create(&sensor).Error; err != nil {
		t.Fatalf("gagal insert sensor uji: %v", err)
	}

	configs := []model.SensorConfiguration{
		{ID: uuid.New(), SensorID: sensor.ID, SeverityLevel: model.SeverityNormal, MinThreshold: 0, MaxThreshold: 26},
		{ID: uuid.New(), SensorID: sensor.ID, SeverityLevel: model.SeverityPeringatan, MinThreshold: 27, MaxThreshold: 29},
		{ID: uuid.New(), SensorID: sensor.ID, SeverityLevel: model.SeverityKritis, MinThreshold: 30, MaxThreshold: 100},
	}
	for _, cfg := range configs {
		if err := db.Create(&cfg).Error; err != nil {
			t.Fatalf("gagal insert konfigurasi sensor uji: %v", err)
		}
	}

	t.Cleanup(func() {
		db.Where("sensor_id = ?", sensor.ID).Delete(&model.Alarm{})
		db.Where("sensor_id = ?", sensor.ID).Delete(&model.SensorTelemetry{})
		db.Where("sensor_id = ?", sensor.ID).Delete(&model.SensorConfiguration{})
		db.Where("id = ?", sensor.ID).Delete(&model.Sensor{})
	})

	baseTime := time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)

	// 1. Telemetri Normal tanpa alarm
	telNormal := model.SensorTelemetry{ID: uuid.New(), SensorID: sensor.ID, SensorValue: 23.5, RecordedAt: baseTime}
	// 2. Telemetri Kritis tanpa alarm (simulasi data anomali berlanjut lama)
	telUnalarmedCrit := model.SensorTelemetry{ID: uuid.New(), SensorID: sensor.ID, SensorValue: 32.5, RecordedAt: baseTime.Add(15 * time.Minute)}
	// 3. Telemetri dengan 2 alarm ganda (Peringatan + Kritis) -> wajib terhitung 1x sebagai Kritis
	telMultiAlarm := model.SensorTelemetry{ID: uuid.New(), SensorID: sensor.ID, SensorValue: 31.0, RecordedAt: baseTime.Add(30 * time.Minute)}

	for _, tel := range []model.SensorTelemetry{telNormal, telUnalarmedCrit, telMultiAlarm} {
		if err := db.Create(&tel).Error; err != nil {
			t.Fatalf("gagal insert telemetri uji: %v", err)
		}
	}

	alarms := []model.Alarm{
		{
			ID:                uuid.New(),
			SensorID:          sensor.ID,
			SensorTelemetryID: telMultiAlarm.ID,
			AlarmLevel:        model.SeverityPeringatan,
			Message:           "Alarm peringatan ganda",
			Status:            model.AlarmStatusAktif,
			TriggeredAt:       baseTime.Add(30 * time.Minute),
		},
		{
			ID:                uuid.New(),
			SensorID:          sensor.ID,
			SensorTelemetryID: telMultiAlarm.ID,
			AlarmLevel:        model.SeverityKritis,
			Message:           "Alarm kritis ganda",
			Status:            model.AlarmStatusAktif,
			TriggeredAt:       baseTime.Add(31 * time.Minute),
		},
	}
	for _, a := range alarms {
		if err := db.Create(&a).Error; err != nil {
			t.Fatalf("gagal insert alarm uji: %v", err)
		}
	}

	start := baseTime.Add(-1 * time.Minute)
	end := baseTime.Add(1 * time.Hour)

	items, total, err := repo.GetConditionDistribution(sensorName, &start, &end)
	if err != nil {
		t.Fatalf("GetConditionDistribution error: %v", err)
	}

	if total != 3 {
		t.Fatalf("total_records harus 3 (tanpa duplikasi alarm ganda), dapat %d", total)
	}

	got := make(map[string]int64, len(items))
	for _, item := range items {
		got[item.Condition] = item.Count
	}

	if got[model.SeverityNormal] != 1 {
		t.Errorf("Normal harus 1, dapat %d", got[model.SeverityNormal])
	}
	if got[model.SeverityPeringatan] != 0 {
		t.Errorf("Peringatan harus 0, dapat %d", got[model.SeverityPeringatan])
	}
	if got[model.SeverityKritis] != 2 {
		t.Errorf("Kritis harus 2 (1 tanpa alarm + 1 alarm ganda terdeduplikasi), dapat %d", got[model.SeverityKritis])
	}
	if got["Offline"] != 0 {
		t.Errorf("Offline harus 0, dapat %d", got["Offline"])
	}
}

func TestReportIncidentTicketDistribution_SkipUnidentifiedSensorTicket(t *testing.T) {
	db := openTestPostgresDB(t)
	repo := NewReportRepository(db)

	// Rentang waktu terisolasi agar tidak tercampur data operasional
	baseTime := time.Date(2031, 1, 10, 12, 0, 0, 0, time.UTC)

	// Buat sensor non-kanonis untuk menguji tiket yang tidak terpetakan ke 10 sensor resmi
	unknownSensor := model.Sensor{
		ID:         uuid.New(),
		SensorName: "Sensor Uji Non-Kanonis " + uuid.NewString()[:6],
		SensorType: "Lainnya",
		Unit:       "-",
	}
	if err := db.Create(&unknownSensor).Error; err != nil {
		t.Fatalf("gagal insert sensor uji non-kanonis: %v", err)
	}

	var smokeSensor model.Sensor
	if err := db.Where("sensor_name = ?", "Deteksi Asap").First(&smokeSensor).Error; err != nil {
		t.Fatalf("gagal menemukan sensor Deteksi Asap: %v", err)
	}

	telUnknown := model.SensorTelemetry{ID: uuid.New(), SensorID: unknownSensor.ID, SensorValue: 1, RecordedAt: baseTime}
	telSmoke := model.SensorTelemetry{ID: uuid.New(), SensorID: smokeSensor.ID, SensorValue: 1, RecordedAt: baseTime.Add(5 * time.Minute)}
	if err := db.Create(&telUnknown).Error; err != nil {
		t.Fatalf("gagal insert telUnknown: %v", err)
	}
	if err := db.Create(&telSmoke).Error; err != nil {
		t.Fatalf("gagal insert telSmoke: %v", err)
	}

	alarmUnknown := model.Alarm{
		ID:                uuid.New(),
		SensorID:          unknownSensor.ID,
		SensorTelemetryID: telUnknown.ID,
		AlarmLevel:        model.SeverityKritis,
		Message:           "Kabel LAN rack B longgar",
		Status:            model.AlarmStatusAktif,
		TriggeredAt:       baseTime,
	}
	alarmSmoke := model.Alarm{
		ID:                uuid.New(),
		SensorID:          smokeSensor.ID,
		SensorTelemetryID: telSmoke.ID,
		AlarmLevel:        model.SeverityKritis,
		Message:           "Asap terdeteksi pada ruang server",
		Status:            model.AlarmStatusAktif,
		TriggeredAt:       baseTime.Add(5 * time.Minute),
	}
	if err := db.Create(&alarmUnknown).Error; err != nil {
		t.Fatalf("gagal insert alarmUnknown: %v", err)
	}
	if err := db.Create(&alarmSmoke).Error; err != nil {
		t.Fatalf("gagal insert alarmSmoke: %v", err)
	}

	ticketUnknown := model.HelpdeskTicket{
		ID:           uuid.New(),
		TicketNumber: "TKT-TEST-UNK-" + uuid.NewString()[:6],
		AlarmID:      alarmUnknown.ID,
		Severity:     model.SeverityKritis,
		Title:        "Kabel LAN rack B longgar",
		Description:  "Perlu pengecekan konektor switch utama",
		Status:       model.TicketStatusAktif,
		CreatedAt:    baseTime,
	}
	ticketSmoke := model.HelpdeskTicket{
		ID:           uuid.New(),
		TicketNumber: "TKT-TEST-SMK-" + uuid.NewString()[:6],
		AlarmID:      alarmSmoke.ID,
		Severity:     model.SeverityKritis,
		Title:        "Insiden Deteksi Asap",
		Description:  "Asap terdeteksi pada ruang server",
		Status:       model.TicketStatusAktif,
		CreatedAt:    baseTime.Add(5 * time.Minute),
	}

	if err := db.Create(&ticketUnknown).Error; err != nil {
		t.Fatalf("gagal insert tiket tanpa sensor kanonis: %v", err)
	}
	if err := db.Create(&ticketSmoke).Error; err != nil {
		t.Fatalf("gagal insert tiket asap: %v", err)
	}

	t.Cleanup(func() {
		db.Where("id IN ?", []uuid.UUID{ticketUnknown.ID, ticketSmoke.ID}).Delete(&model.HelpdeskTicket{})
		db.Where("id IN ?", []uuid.UUID{alarmUnknown.ID, alarmSmoke.ID}).Delete(&model.Alarm{})
		db.Where("id IN ?", []uuid.UUID{telUnknown.ID, telSmoke.ID}).Delete(&model.SensorTelemetry{})
		db.Where("id = ?", unknownSensor.ID).Delete(&model.Sensor{})
	})

	start := baseTime.Add(-1 * time.Minute)
	end := baseTime.Add(1 * time.Hour)

	items, total, err := repo.GetIncidentTicketDistribution("Semua Sensor", &start, &end)
	if err != nil {
		t.Fatalf("GetIncidentTicketDistribution error: %v", err)
	}

	if total != 1 {
		t.Fatalf("total_tickets harus 1 (tiket non-kanonis tidak dihitung), dapat %d", total)
	}

	got := make(map[string]int64, len(items))
	for _, item := range items {
		got[item.SensorName] = item.Count
	}

	if got["Suhu Ruang Server"] != 0 {
		t.Errorf("Suhu Ruang Server harus 0 (tidak boleh jadi fallback palsu), dapat %d", got["Suhu Ruang Server"])
	}
	if got["Deteksi Asap"] != 1 {
		t.Errorf("Deteksi Asap harus 1, dapat %d", got["Deteksi Asap"])
	}
}
