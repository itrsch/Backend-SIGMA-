package repository

import (
	"fmt"
	"testing"
	"time"

	"server-room-auth/internal/config"
	"server-room-auth/internal/model"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openTestPostgresDB(t *testing.T) *gorm.DB {
	t.Helper()
	config.LoadConfig()
	cfg := config.AppConfig
	dsn := fmt.Sprintf("host=%s user=%s password=%s dbname=%s port=%s sslmode=disable TimeZone=Asia/Jakarta connect_timeout=2",
		cfg.DBHost, cfg.DBUser, cfg.DBPassword, cfg.DBName, cfg.DBPort)

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Skipf("melewati test integrasi PostgreSQL (database tidak terjangkau): %v", err)
	}
	return db
}

func TestSaveAnomalyTransaction_TicketDeduplicationPerSensor(t *testing.T) {
	db := openTestPostgresDB(t)
	repo := NewSensorRepository(db)

	sensorMov := model.Sensor{ID: uuid.New(), SensorName: "Test Dedup Gerakan " + uuid.NewString()[:8], SensorType: "Gerakan", Unit: "Boolean"}
	sensorSmk := model.Sensor{ID: uuid.New(), SensorName: "Test Dedup Asap " + uuid.NewString()[:8], SensorType: "Asap", Unit: "Boolean"}
	if err := db.Create(&sensorMov).Error; err != nil {
		t.Fatalf("gagal insert sensorMov: %v", err)
	}
	if err := db.Create(&sensorSmk).Error; err != nil {
		t.Fatalf("gagal insert sensorSmk: %v", err)
	}

	var createdTicketNumbers []string
	t.Cleanup(func() {
		if len(createdTicketNumbers) > 0 {
			var ticketIDs []uuid.UUID
			db.Model(&model.HelpdeskTicket{}).Where("ticket_number IN ?", createdTicketNumbers).Pluck("id", &ticketIDs)
			if len(ticketIDs) > 0 {
				db.Where("ticket_id IN ?", ticketIDs).Delete(&model.HelpdeskTicketHistory{})
				db.Where("id IN ?", ticketIDs).Delete(&model.HelpdeskTicket{})
			}
		}
		db.Where("sensor_id IN ?", []uuid.UUID{sensorMov.ID, sensorSmk.ID}).Delete(&model.Alarm{})
		db.Where("sensor_id IN ?", []uuid.UUID{sensorMov.ID, sensorSmk.ID}).Delete(&model.SensorTelemetry{})
		db.Where("id IN ?", []uuid.UUID{sensorMov.ID, sensorSmk.ID}).Delete(&model.Sensor{})
	})

	triggerCritical := func(sensor model.Sensor, msg string, at time.Time) (string, bool) {
		tel := model.SensorTelemetry{
			ID:          uuid.New(),
			SensorID:    sensor.ID,
			SensorValue: 1.0,
			RecordedAt:  at,
		}
		alarm := model.Alarm{
			ID:                uuid.New(),
			SensorID:          sensor.ID,
			SensorTelemetryID: tel.ID,
			AlarmLevel:        model.SeverityKritis,
			Message:           msg,
			Status:            model.AlarmStatusAktif,
			TriggeredAt:       at,
		}
		tktNum, created, err := repo.SaveAnomalyTransaction(&tel, &alarm, sensor.SensorName, 1.0)
		if err != nil {
			t.Fatalf("SaveAnomalyTransaction gagal: %v", err)
		}
		if created && tktNum != "" {
			createdTicketNumbers = append(createdTicketNumbers, tktNum)
		}
		return tktNum, created
	}

	now := time.Now()

	// 1. Kejadian kritis pertama pada sensorMov wajib membuat tiket baru
	tkt1, created1 := triggerCritical(sensorMov, "Terdeteksi gerakan pada ruang server", now)
	if !created1 || tkt1 == "" {
		t.Fatalf("Kejadian pertama harus membuat tiket baru (created=true), didapat (%q, %v)", tkt1, created1)
	}

	// 2. Kejadian kritis ke-2 pada sensorMov saat tiket pertama masih Aktif tidak boleh membuat tiket baru
	tkt2, created2 := triggerCritical(sensorMov, "Terdeteksi gerakan pada ruang server", now.Add(15*time.Second))
	if created2 || tkt2 != tkt1 {
		t.Fatalf("Kejadian ke-2 saat tiket Aktif tidak boleh buat tiket baru, didapat (%q, %v), diharapkan (%q, false)", tkt2, created2, tkt1)
	}

	// 3. Ubah status tiket pertama menjadi Proses -> kejadian kritis ke-3 tetap tidak boleh membuat tiket baru
	if err := db.Model(&model.HelpdeskTicket{}).Where("ticket_number = ?", tkt1).Update("status", model.TicketStatusProses).Error; err != nil {
		t.Fatalf("gagal ubah status ke Proses: %v", err)
	}
	tkt3, created3 := triggerCritical(sensorMov, "Terdeteksi gerakan pada ruang server", now.Add(40*time.Second))
	if created3 || tkt3 != tkt1 {
		t.Fatalf("Kejadian ke-3 saat tiket Proses tidak boleh buat tiket baru, didapat (%q, %v), diharapkan (%q, false)", tkt3, created3, tkt1)
	}

	// 4. Sensor berbeda (sensorSmk) tetap independen dan wajib membuat tiket sendiri
	tktSmk, createdSmk := triggerCritical(sensorSmk, "Terdeteksi asap pada ruang server", now.Add(45*time.Second))
	if !createdSmk || tktSmk == "" || tktSmk == tkt1 {
		t.Fatalf("Sensor berbeda harus tetap membuat tiket baru tersendiri, didapat (%q, %v)", tktSmk, createdSmk)
	}

	// 5. Setelah tiket pertama Selesai, kejadian kritis baru pada sensorMov barulah membuat tiket baru
	if err := db.Model(&model.HelpdeskTicket{}).Where("ticket_number = ?", tkt1).Update("status", model.TicketStatusSelesai).Error; err != nil {
		t.Fatalf("gagal ubah status ke Selesai: %v", err)
	}
	tkt4, created4 := triggerCritical(sensorMov, "Terdeteksi gerakan pada ruang server", now.Add(2*time.Minute))
	if !created4 || tkt4 == "" || tkt4 == tkt1 || tkt4 == tktSmk {
		t.Fatalf("Setelah tiket pertama Selesai, kejadian baru harus membuat tiket baru, didapat (%q, %v)", tkt4, created4)
	}
}

func TestPurgeTrendSummariesOlderThan(t *testing.T) {
	db := openTestPostgresDB(t)
	repo := NewSensorRepository(db)

	testSensor := model.Sensor{
		ID:         uuid.New(),
		SensorName: "Test Trend Retention " + uuid.NewString()[:8],
		SensorType: "Suhu",
		Unit:       "°C",
	}
	if err := db.Create(&testSensor).Error; err != nil {
		t.Fatalf("gagal insert sensor uji: %v", err)
	}
	t.Cleanup(func() {
		db.Where("sensor_id = ?", testSensor.ID).Delete(&model.SensorTrendSummary{})
		db.Where("id = ?", testSensor.ID).Delete(&model.Sensor{})
	})

	wib := time.FixedZone("WIB", 7*3600)
	nowWIB := time.Now().In(wib)
	todayStart := time.Date(nowWIB.Year(), nowWIB.Month(), nowWIB.Day(), 0, 0, 0, 0, wib)
	cutoff := todayStart.AddDate(0, 0, -model.TrendSummaryRetentionDays).UTC()

	// Sisipkan 2 baris kedaluwarsa (H-100, H-91) dan 2 baris dalam masa retensi (H-89, H-0)
	timestamps := []time.Time{
		todayStart.AddDate(0, 0, -100).Add(10 * time.Minute),
		todayStart.AddDate(0, 0, -91).Add(20 * time.Minute),
		todayStart.AddDate(0, 0, -89).Add(30 * time.Minute),
		todayStart.Add(40 * time.Minute),
	}
	for _, ts := range timestamps {
		if err := repo.RecordTrendSample(testSensor.ID, 22.5, ts); err != nil {
			t.Fatalf("RecordTrendSample(%v) gagal: %v", ts, err)
		}
	}

	purged, err := repo.PurgeTrendSummariesOlderThan(cutoff)
	if err != nil {
		t.Fatalf("PurgeTrendSummariesOlderThan gagal: %v", err)
	}
	if purged < 2 {
		t.Errorf("diharapkan minimal 2 baris kedaluwarsa terhapus, didapat %d", purged)
	}

	var remaining []model.SensorTrendSummary
	if err := db.Where("sensor_id = ?", testSensor.ID).Order("bucket_start asc").Find(&remaining).Error; err != nil {
		t.Fatalf("gagal verifikasi sisa baris: %v", err)
	}
	if len(remaining) != 2 {
		t.Fatalf("diharapkan tepat 2 baris tersisa (H-89 & H-0), didapat %d", len(remaining))
	}
	for _, row := range remaining {
		if row.BucketStart.Before(cutoff) {
			t.Errorf("baris kedaluwarsa %v seharusnya sudah terhapus (cutoff=%v)", row.BucketStart, cutoff)
		}
	}
}
