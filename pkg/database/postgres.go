package database

import (
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"server-room-auth/internal/config"
	"server-room-auth/internal/model"
	"server-room-auth/pkg/utils"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var DB *gorm.DB

func InitDB() {
	cfg := config.AppConfig
	dsn := fmt.Sprintf("host=%s user=%s password=%s dbname=%s port=%s sslmode=disable TimeZone=Asia/Jakarta",
		cfg.DBHost, cfg.DBUser, cfg.DBPassword, cfg.DBName, cfg.DBPort)

	newLogger := logger.New(
		log.New(os.Stdout, "\r\n", log.LstdFlags),
		logger.Config{
			SlowThreshold:             time.Second,
			LogLevel:                  logger.Warn,
			IgnoreRecordNotFoundError: true,
			Colorful:                  true,
		},
	)

	var err error
	DB, err = gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: newLogger,
	})
	if err != nil {
		log.Fatalf("Gagal terhubung ke database: %v", err)
	}

	// Bersihkan kolom dan tabel legacy yang sudah tidak digunakan
	DB.Exec("ALTER TABLE IF EXISTS audit_logs DROP COLUMN IF EXISTS activity")
	DB.Exec("ALTER TABLE IF EXISTS audit_logs DROP COLUMN IF EXISTS module")
	DB.Exec("ALTER TABLE IF EXISTS audit_logs DROP COLUMN IF EXISTS description")
	DB.Exec("ALTER TABLE IF EXISTS helpdesk_tickets DROP COLUMN IF EXISTS image_before")
	DB.Exec("ALTER TABLE IF EXISTS helpdesk_tickets DROP COLUMN IF EXISTS image_after")
	DB.Exec("ALTER TABLE IF EXISTS helpdesk_tickets DROP COLUMN IF EXISTS witness")
	DB.Exec("DROP TABLE IF EXISTS notifications CASCADE")
	DB.Exec("DROP TABLE IF EXISTS access_logs CASCADE")

	// Pastikan index performa pada tabel alarms dan audit/session terpasang
	DB.Exec("CREATE INDEX IF NOT EXISTS idx_alarms_sensor_telemetry_id ON alarms (sensor_telemetry_id);")
	DB.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_audit_logs_session_jti ON audit_logs (session_jti) WHERE session_jti IS NOT NULL;")
	DB.Exec("CREATE INDEX IF NOT EXISTS idx_presence_last_seen ON session_presences (last_seen_at);")

	log.Println("[DB] Terhubung ke PostgreSQL")
}

// ResetTransactionalTables membersihkan seluruh tabel transaksional dengan mematuhi
// hierarki foreign key constraint PostgreSQL secara aman dan mutlak.
func ResetTransactionalTables() {
	if DB == nil {
		return
	}
	if DB.Dialector != nil && DB.Dialector.Name() == "postgres" {
		err := DB.Exec("TRUNCATE TABLE helpdesk_ticket_histories, helpdesk_tickets, alarms, sensor_telemetries CASCADE;").Error
		if err != nil {
			log.Printf("[DB] Gagal TRUNCATE CASCADE: %v", err)
		}
	} else {
		// Fallback untuk SQLite / testing mock
		tables := []string{
			"helpdesk_ticket_histories",
			"helpdesk_tickets",
			"alarms",
			"sensor_telemetries",
		}
		for _, t := range tables {
			DB.Exec(fmt.Sprintf("DELETE FROM %s", t))
		}
	}
}

func SeedSensors() {
	var sensorCount int64
	DB.Model(&model.Sensor{}).Count(&sensorCount)

	var sensors []model.Sensor
	if sensorCount == 0 {
		// 1. Buat 9 Sensor Sesuai Urutan Standar Resmi
		sensors = []model.Sensor{
			{ID: uuid.New(), SensorName: "Suhu Ruang Server", SensorType: "Suhu", Unit: "°C"},
			{ID: uuid.New(), SensorName: "Suhu Rak Server", SensorType: "Suhu", Unit: "°C"},
			{ID: uuid.New(), SensorName: "Kelembapan Ruang Server", SensorType: "Kelembapan", Unit: "%"},
			{ID: uuid.New(), SensorName: "Kelembapan Rak Server", SensorType: "Kelembapan", Unit: "%"},
			{ID: uuid.New(), SensorName: "Pintu Ruang Server", SensorType: "Pintu", Unit: "Boolean"},
			{ID: uuid.New(), SensorName: "Deteksi Gerakan", SensorType: "Gerakan", Unit: "Boolean"},
			{ID: uuid.New(), SensorName: "Deteksi Getaran", SensorType: "Getaran", Unit: "Boolean"},
			{ID: uuid.New(), SensorName: "Deteksi Asap", SensorType: "Asap", Unit: "Boolean"},
			{ID: uuid.New(), SensorName: "Deteksi Kebocoran Air", SensorType: "Kebocoran Air", Unit: "Boolean"},
		}

		for i := range sensors {
			DB.Create(&sensors[i])
		}
		log.Println("[SEEDER] Master sensor diinisialisasi (count=9)")
	} else {
		sensorNames := []string{
			"Suhu Ruang Server",
			"Suhu Rak Server",
			"Kelembapan Ruang Server",
			"Kelembapan Rak Server",
			"Pintu Ruang Server",
			"Deteksi Gerakan",
			"Deteksi Getaran",
			"Deteksi Asap",
			"Deteksi Kebocoran Air",
		}
		for _, nm := range sensorNames {
			var s model.Sensor
			if err := DB.Where("sensor_name = ?", nm).First(&s).Error; err == nil {
				sensors = append(sensors, s)
			}
		}
	}

	// 2. Konfigurasi Threshold (Ambang Batas) Terstandarisasi Title Case (Normal, Peringatan, Kritis)
	var cfgCount int64
	DB.Model(&model.SensorConfiguration{}).Count(&cfgCount)
	if cfgCount == 0 && len(sensors) == 9 {
		configs := []model.SensorConfiguration{
			// 1. Suhu Ruang Server (Normal <= 26 °C, Peringatan: 27 - 29 °C, Kritis: >= 30 °C)
			{ID: uuid.New(), SensorID: sensors[0].ID, MinThreshold: 0, MaxThreshold: 26, SeverityLevel: "Normal"},
			{ID: uuid.New(), SensorID: sensors[0].ID, MinThreshold: 27, MaxThreshold: 29, SeverityLevel: "Peringatan"},
			{ID: uuid.New(), SensorID: sensors[0].ID, MinThreshold: 30, MaxThreshold: 100, SeverityLevel: "Kritis"},
			// 2. Suhu Rak Server (Normal <= 26 °C, Peringatan: 27 - 29 °C, Kritis: >= 30 °C)
			{ID: uuid.New(), SensorID: sensors[1].ID, MinThreshold: 0, MaxThreshold: 26, SeverityLevel: "Normal"},
			{ID: uuid.New(), SensorID: sensors[1].ID, MinThreshold: 27, MaxThreshold: 29, SeverityLevel: "Peringatan"},
			{ID: uuid.New(), SensorID: sensors[1].ID, MinThreshold: 30, MaxThreshold: 100, SeverityLevel: "Kritis"},
			// 3. Kelembapan Ruang Server (Normal 40 - 60 %, Peringatan 30 - 39 % & 61 - 70 %, Kritis <= 29 % & >= 71 %)
			{ID: uuid.New(), SensorID: sensors[2].ID, MinThreshold: 0, MaxThreshold: 29, SeverityLevel: "Kritis"},
			{ID: uuid.New(), SensorID: sensors[2].ID, MinThreshold: 30, MaxThreshold: 39, SeverityLevel: "Peringatan"},
			{ID: uuid.New(), SensorID: sensors[2].ID, MinThreshold: 40, MaxThreshold: 60, SeverityLevel: "Normal"},
			{ID: uuid.New(), SensorID: sensors[2].ID, MinThreshold: 61, MaxThreshold: 70, SeverityLevel: "Peringatan"},
			{ID: uuid.New(), SensorID: sensors[2].ID, MinThreshold: 71, MaxThreshold: 100, SeverityLevel: "Kritis"},
			// 4. Kelembapan Rak Server (Normal 40 - 60 %, Peringatan 30 - 39 % & 61 - 70 %, Kritis <= 29 % & >= 71 %)
			{ID: uuid.New(), SensorID: sensors[3].ID, MinThreshold: 0, MaxThreshold: 29, SeverityLevel: "Kritis"},
			{ID: uuid.New(), SensorID: sensors[3].ID, MinThreshold: 30, MaxThreshold: 39, SeverityLevel: "Peringatan"},
			{ID: uuid.New(), SensorID: sensors[3].ID, MinThreshold: 40, MaxThreshold: 60, SeverityLevel: "Normal"},
			{ID: uuid.New(), SensorID: sensors[3].ID, MinThreshold: 61, MaxThreshold: 70, SeverityLevel: "Peringatan"},
			{ID: uuid.New(), SensorID: sensors[3].ID, MinThreshold: 71, MaxThreshold: 100, SeverityLevel: "Kritis"},
			// 5. Pintu Ruang Server (Normal: Tertutup, Peringatan: Terbuka >= 5 Menit)
			{ID: uuid.New(), SensorID: sensors[4].ID, MinThreshold: 0, MaxThreshold: 4, SeverityLevel: "Normal"},
			{ID: uuid.New(), SensorID: sensors[4].ID, MinThreshold: 5, MaxThreshold: 100, SeverityLevel: "Peringatan"},
			// 6. Deteksi Gerakan (Normal: Tidak terdeteksi, Kritis: Terdeteksi)
			{ID: uuid.New(), SensorID: sensors[5].ID, MinThreshold: 0, MaxThreshold: 0, SeverityLevel: "Normal"},
			{ID: uuid.New(), SensorID: sensors[5].ID, MinThreshold: 1, MaxThreshold: 1, SeverityLevel: "Kritis"},
			// 7. Deteksi Getaran (Normal: Tidak terdeteksi, Kritis: Terdeteksi >= 5 detik)
			{ID: uuid.New(), SensorID: sensors[6].ID, MinThreshold: 0, MaxThreshold: 4, SeverityLevel: "Normal"},
			{ID: uuid.New(), SensorID: sensors[6].ID, MinThreshold: 5, MaxThreshold: 100, SeverityLevel: "Kritis"},
			// 8. Deteksi Asap (Normal: Tidak Terdeteksi, Kritis: Terdeteksi)
			{ID: uuid.New(), SensorID: sensors[7].ID, MinThreshold: 0, MaxThreshold: 0, SeverityLevel: "Normal"},
			{ID: uuid.New(), SensorID: sensors[7].ID, MinThreshold: 1, MaxThreshold: 1, SeverityLevel: "Kritis"},
			// 9. Deteksi Kebocoran Air (Normal: Tidak Terdeteksi, Kritis: Terdeteksi)
			{ID: uuid.New(), SensorID: sensors[8].ID, MinThreshold: 0, MaxThreshold: 0, SeverityLevel: "Normal"},
			{ID: uuid.New(), SensorID: sensors[8].ID, MinThreshold: 1, MaxThreshold: 1, SeverityLevel: "Kritis"},
		}

		for i := range configs {
			DB.Create(&configs[i])
		}
		log.Println("[SEEDER] Konfigurasi ambang batas sensor diinisialisasi")
	}

	if !strings.EqualFold(os.Getenv("SEED_DEMO_DATA"), "true") {
		return
	}
	var telemetryCount int64
	if err := DB.Model(&model.SensorTelemetry{}).Count(&telemetryCount).Error; err != nil {
		log.Printf("Seeder: gagal memeriksa telemetri demo: %v", err)
		return
	}
	if telemetryCount > 0 {
		return
	}

	sensorMap := make(map[string]model.Sensor)
	for _, s := range sensors {
		sensorMap[s.SensorName] = s
	}

	loc := time.FixedZone("WIB", 7*3600)
	date17 := time.Date(2026, 11, 17, 0, 0, 0, 0, loc)

	type DummyTelemetryItem struct {
		SensorName string
		Hour       int
		Minute     int
		Second     int
		Value      float64
		AlarmLevel string // "", "Normal", "Peringatan", "Kritis", "Offline"
		AlarmMsg   string
	}

	// SIMULASI PENUH 4 ATURAN EMAS PENYIMPANAN TELEMETRI (17 November 2026):
	// 1. Kondisi Normal Berkelanjutan: Dicatat setiap 4 jam sekali (00:01:00, 04:01:00, 08:01:00 WIB)
	// 2. Anomali Baru (Peringatan/Kritis): Dicatat detik itu juga saat terdeteksi
	// 3. Anomali Berkelanjutan: Dicatat baris baru setiap 15 menit jika kondisi bertahan pada tingkat yang sama
	// 4. Pemulihan Normal: Dicatat detik itu juga saat kondisi pulih ke normal
	// 5. Offline Jam 11:20:00 WIB: Seluruh 9 sensor dicatat offline
	telemetryPlan := []DummyTelemetryItem{
		// ==========================================
		// === 1-9. JAM 00:01:00 WIB (START NORMAL HARIAN 9 SENSOR) ===
		// ==========================================
		{"Suhu Ruang Server", 0, 1, 0, 22.0, "Normal", "Suhu pada ruang server online"},
		{"Suhu Rak Server", 0, 1, 0, 23.5, "Normal", "Suhu pada rak server online"},
		{"Kelembapan Ruang Server", 0, 1, 0, 52.0, "Normal", "Kelembapan pada ruang server online"},
		{"Kelembapan Rak Server", 0, 1, 0, 50.0, "Normal", "Kelembapan pada rak server online"},
		{"Pintu Ruang Server", 0, 1, 0, 0.0, "Normal", "Pintu pada ruang server online"},
		{"Deteksi Gerakan", 0, 1, 0, 0.0, "Normal", "Deteksi gerakan pada ruang server online"},
		{"Deteksi Getaran", 0, 1, 0, 0.0, "Normal", "Deteksi getaran pada ruang server online"},
		{"Deteksi Asap", 0, 1, 0, 0.0, "Normal", "Deteksi asap pada ruang server online"},
		{"Deteksi Kebocoran Air", 0, 1, 0, 0.0, "Normal", "Deteksi kebocoran air pada ruang server online"},

		// ==========================================
		// === 10-18. JAM 04:01:00 WIB (RUTIN 4 JAM NORMAL 9 SENSOR) ===
		// ==========================================
		{"Suhu Ruang Server", 4, 1, 0, 21.8, "Normal", "Suhu pada ruang server normal"},
		{"Suhu Rak Server", 4, 1, 0, 23.4, "Normal", "Suhu pada rak server normal"},
		{"Kelembapan Ruang Server", 4, 1, 0, 51.5, "Normal", "Kelembapan pada ruang server normal"},
		{"Kelembapan Rak Server", 4, 1, 0, 49.8, "Normal", "Kelembapan pada rak server normal"},
		{"Pintu Ruang Server", 4, 1, 0, 0.0, "Normal", "Pintu pada ruang server tertutup"},
		{"Deteksi Gerakan", 4, 1, 0, 0.0, "Normal", "Tidak terdeteksi gerakan pada ruang server"},
		{"Deteksi Getaran", 4, 1, 0, 0.0, "Normal", "Tidak terdeteksi getaran pada ruang server"},
		{"Deteksi Asap", 4, 1, 0, 0.0, "Normal", "Tidak terdeteksi asap pada ruang server"},
		{"Deteksi Kebocoran Air", 4, 1, 0, 0.0, "Normal", "Tidak terdeteksi kebocoran air pada ruang server"},

		// ==========================================
		// === 19-21. JAM 07:15:00 - 07:33:20 WIB (SHU-01 PERINGATAN BERKELANJUTAN +15 MENIT -> NORMAL) ===
		// ==========================================
		{"Suhu Ruang Server", 7, 15, 0, 27.8, "Peringatan", "Suhu pada ruang server mencapai 27.8 °C"},
		{"Suhu Ruang Server", 7, 30, 0, 27.9, "Peringatan", "Suhu pada ruang server mencapai 27.9 °C"},
		{"Suhu Ruang Server", 7, 33, 20, 22.5, "Normal", "Suhu pada ruang server normal"},

		// ==========================================
		// === 22-30. JAM 08:01:00 WIB (RUTIN 4 JAM NORMAL 9 SENSOR) ===
		// ==========================================
		{"Suhu Ruang Server", 8, 1, 0, 22.1, "Normal", "Suhu pada ruang server normal"},
		{"Suhu Rak Server", 8, 1, 0, 23.3, "Normal", "Suhu pada rak server normal"},
		{"Kelembapan Ruang Server", 8, 1, 0, 52.3, "Normal", "Kelembapan pada ruang server normal"},
		{"Kelembapan Rak Server", 8, 1, 0, 50.2, "Normal", "Kelembapan pada rak server normal"},
		{"Pintu Ruang Server", 8, 1, 0, 0.0, "Normal", "Pintu pada ruang server tertutup"},
		{"Deteksi Gerakan", 8, 1, 0, 0.0, "Normal", "Tidak terdeteksi gerakan pada ruang server"},
		{"Deteksi Getaran", 8, 1, 0, 0.0, "Normal", "Tidak terdeteksi getaran pada ruang server"},
		{"Deteksi Asap", 8, 1, 0, 0.0, "Normal", "Tidak terdeteksi asap pada ruang server"},
		{"Deteksi Kebocoran Air", 8, 1, 0, 0.0, "Normal", "Tidak terdeteksi kebocoran air pada ruang server"},

		// ==========================================
		// === 31-33. JAM 09:05:00 - 09:23:30 WIB (LEAK-01 KRITIS BERKELANJUTAN +15 MENIT -> NORMAL -> TKT-01) ===
		// ==========================================
		{"Deteksi Kebocoran Air", 9, 5, 0, 1.0, "Kritis", "Terdeteksi kebocoran air pada ruang server"},
		{"Deteksi Kebocoran Air", 9, 20, 0, 1.0, "Kritis", "Terdeteksi kebocoran air pada ruang server"},
		{"Deteksi Kebocoran Air", 9, 23, 30, 0.0, "Normal", "Tidak terdeteksi kebocoran air pada ruang server"},

		// ==========================================
		// === 34-35. JAM 09:40:00 - 09:44:15 WIB (DOOR-01 PERINGATAN SINGKAT < 15 MENIT -> NORMAL) ===
		// ==========================================
		{"Pintu Ruang Server", 9, 40, 0, 1.0, "Peringatan", "Pintu pada ruang server kebuka"},
		{"Pintu Ruang Server", 9, 44, 15, 0.0, "Normal", "Pintu pada ruang server tertutup"},

		// ==========================================
		// === 36-38. JAM 10:00:00 - 10:18:45 WIB (SMK-01 KRITIS BERKELANJUTAN +15 MENIT -> NORMAL -> TKT-02) ===
		// ==========================================
		{"Deteksi Asap", 10, 0, 0, 1.0, "Kritis", "Terdeteksi asap pada ruang server"},
		{"Deteksi Asap", 10, 15, 0, 1.0, "Kritis", "Terdeteksi asap pada ruang server"},
		{"Deteksi Asap", 10, 18, 45, 0.0, "Normal", "Tidak terdeteksi asap pada ruang server"},

		// ==========================================
		// === 39-42. JAM 10:25:00 - 10:45:15 WIB (SHU-01 KRITIS +15 MENIT -> PERINGATAN -> NORMAL -> TKT-03) ===
		// ==========================================
		{"Suhu Ruang Server", 10, 25, 0, 30.5, "Kritis", "Suhu pada ruang server mencapai 30.5 °C"},
		{"Suhu Ruang Server", 10, 40, 0, 31.0, "Kritis", "Suhu pada ruang server mencapai 31 °C"},
		{"Suhu Ruang Server", 10, 42, 0, 28.0, "Peringatan", "Suhu pada ruang server mencapai 28 °C"},
		{"Suhu Ruang Server", 10, 45, 15, 22.3, "Normal", "Suhu pada ruang server normal"},

		// ==========================================
		// === 43-44. JAM 10:50:00 - 10:53:40 WIB (HUM-01 PERINGATAN SINGKAT < 15 MENIT -> NORMAL) ===
		// ==========================================
		{"Kelembapan Ruang Server", 10, 50, 0, 65.5, "Peringatan", "Kelembapan pada ruang server mencapai 65.5 %"},
		{"Kelembapan Ruang Server", 10, 53, 40, 53.0, "Normal", "Kelembapan pada ruang server normal"},

		// ==========================================
		// === 45-47. JAM 10:58:00 - 11:15:10 WIB (MOV-01 KRITIS BERKELANJUTAN +15 MENIT -> NORMAL -> TKT-04) ===
		// ==========================================
		{"Deteksi Gerakan", 10, 58, 0, 1.0, "Kritis", "Terdeteksi gerakan pada ruang server"},
		{"Deteksi Gerakan", 11, 13, 0, 1.0, "Kritis", "Terdeteksi gerakan pada ruang server"},
		{"Deteksi Gerakan", 11, 15, 10, 0.0, "Normal", "Tidak terdeteksi gerakan pada ruang server"},

		// ==========================================
		// === 48-56. JAM 11:20:00 WIB (SELURUH 9 SENSOR OFFLINE) ===
		// ==========================================
		{"Suhu Ruang Server", 11, 20, 0, 0.0, "Offline", "Suhu pada ruang server offline"},
		{"Suhu Rak Server", 11, 20, 0, 0.0, "Offline", "Suhu pada rak server offline"},
		{"Kelembapan Ruang Server", 11, 20, 0, 0.0, "Offline", "Kelembapan pada ruang server offline"},
		{"Kelembapan Rak Server", 11, 20, 0, 0.0, "Offline", "Kelembapan pada rak server offline"},
		{"Pintu Ruang Server", 11, 20, 0, 0.0, "Offline", "Pintu pada ruang server offline"},
		{"Deteksi Gerakan", 11, 20, 0, 0.0, "Offline", "Deteksi gerakan pada ruang server offline"},
		{"Deteksi Getaran", 11, 20, 0, 0.0, "Offline", "Deteksi getaran pada ruang server offline"},
		{"Deteksi Asap", 11, 20, 0, 0.0, "Offline", "Deteksi asap pada ruang server offline"},
		{"Deteksi Kebocoran Air", 11, 20, 0, 0.0, "Offline", "Deteksi kebocoran air pada ruang server offline"},
	}

	totalTelemetries := 0
	totalAlarms := 0

	for _, item := range telemetryPlan {
		sensor, exists := sensorMap[item.SensorName]
		if !exists {
			continue
		}

		t := date17.Add(time.Duration(item.Hour)*time.Hour + time.Duration(item.Minute)*time.Minute + time.Duration(item.Second)*time.Second)
		telID := uuid.New()

		tel := model.SensorTelemetry{
			ID:          telID,
			SensorID:    sensor.ID,
			SensorValue: item.Value,
			RecordedAt:  t,
		}
		DB.Create(&tel)
		totalTelemetries++

		if item.AlarmLevel != "" {
			var resolvedTime *time.Time
			status := "Selesai"
			if item.AlarmLevel == "Offline" {
				status = "Aktif"
				resolvedTime = nil
			} else if item.AlarmLevel == "Kritis" && (item.SensorName == "Suhu Ruang Server" || item.SensorName == "Deteksi Gerakan") {
				// Tiket TKT-03 dan TKT-04 masih proses / aktif
				status = "Aktif"
				resolvedTime = nil
			} else {
				rt := t.Add(15 * time.Minute)
				resolvedTime = &rt
			}

			alarm := model.Alarm{
				ID:                uuid.New(),
				SensorID:          sensor.ID,
				SensorTelemetryID: telID,
				AlarmLevel:        item.AlarmLevel,
				Message:           item.AlarmMsg,
				Status:            status,
				TriggeredAt:       t,
				ResolvedAt:        resolvedTime,
			}
			DB.Create(&alarm)
			totalAlarms++
		}
	}

	log.Printf("Seeder: Menambahkan %d baris telemetri dan %d alarm demo pada 17 November 2026.\n", totalTelemetries, totalAlarms)
}

// FormatSignatureURL menghasilkan path berkas tanda tangan personal berbasis NIK
func FormatSignatureURL(nik string) string {
	clean := strings.ReplaceAll(nik, ".", "")
	clean = strings.ReplaceAll(clean, " ", "_")
	return "/uploads/signatures/ttd_" + strings.ToLower(clean) + ".png"
}

func SeedUsers() {
	var count int64
	DB.Model(&model.User{}).Count(&count)
	if count > 0 {
		// Bersihkan data dummy mock login agar data last_login murni riil (null jika belum pernah login)
		mockLoginTime := time.Date(2026, 10, 27, 6, 35, 0, 0, time.UTC)
		DB.Model(&model.User{}).Where("last_login = ?", mockLoginTime).Update("last_login", nil)
		return
	}

	passDefault, _ := utils.HashPassword("rsch123")
	passGuest, _ := utils.HashPassword("guest123")

	users := []model.User{
		{ID: uuid.New(), NIK: "0421.00005", Nama: "Arifin Efendi", Jabatan: "Security", Unit: "Security", TipePegawai: model.EmployeeTypeInternal, NoHP: "081233109975", Role: "Security", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false},
		{ID: uuid.New(), NIK: "0621.00016", Nama: "Rahmat Riyanto", Jabatan: "Security", Unit: "Security", TipePegawai: model.EmployeeTypeEksternal, NoHP: "082139599950", Role: "Security", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false},
		{ID: uuid.New(), NIK: "0621.00015", Nama: "Mochamad Roni", Jabatan: "Security", Unit: "Security", TipePegawai: model.EmployeeTypeEksternal, NoHP: "085311048313", Role: "Security", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false},
		{ID: uuid.New(), NIK: "0220.02202", Nama: "Suhartono", Jabatan: "Koordinator-Security", Unit: "Security", TipePegawai: model.EmployeeTypeEksternal, NoHP: "085784536927", Role: "Security", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false},
		{ID: uuid.New(), NIK: "0222.00055", Nama: "Moch. Jailani", Jabatan: "Security", Unit: "Security", TipePegawai: model.EmployeeTypeEksternal, NoHP: "081238904343", Role: "Security", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false},
		{ID: uuid.New(), NIK: "0222.00052", Nama: "Hadi Wijaya", Jabatan: "Security", Unit: "Security", TipePegawai: model.EmployeeTypeEksternal, NoHP: "082336726008", Role: "Security", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false},
		{ID: uuid.New(), NIK: "0422.00067", Nama: "Bella Kurnia Crista", Jabatan: "Security", Unit: "Security", TipePegawai: model.EmployeeTypeEksternal, NoHP: "085943441801", Role: "Security", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false},
		{ID: uuid.New(), NIK: "0224.00096", Nama: "Riski Adi Putra", Jabatan: "Security", Unit: "Security", TipePegawai: model.EmployeeTypeInternal, NoHP: "081252532093", Role: "Security", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false},
		{ID: uuid.New(), NIK: "1024.00109", Nama: "Gesti Holila", Jabatan: "Security", Unit: "Security", TipePegawai: model.EmployeeTypeEksternal, NoHP: "089530367474", Role: "Security", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false},
		{ID: uuid.New(), NIK: "0125.00113", Nama: "Edo Candra Putra", Jabatan: "Security", Unit: "Security", TipePegawai: model.EmployeeTypeEksternal, NoHP: "0", Role: "Security", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false},
		{ID: uuid.New(), NIK: "0518.02163", Nama: "Rani Ekasari Pratiwi, Amd.", Jabatan: "IT Support", Unit: "IT", TipePegawai: model.EmployeeTypeInternal, NoHP: "082234514825", Role: "IT Support", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false},
		{ID: uuid.New(), NIK: "0715.02124", Nama: "Agung Sunaryo, S.Kom", Jabatan: "Penanggung Jawab Informasi dan Teknologi", Unit: "IT", TipePegawai: model.EmployeeTypeInternal, NoHP: "08990523963", Role: "Super Admin", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false},
		{ID: uuid.New(), NIK: "0432.00000", Nama: "Nabil", Jabatan: "Penanggung Jawab Informasi dan Teknologi", Unit: "IT", TipePegawai: model.EmployeeTypeInternal, NoHP: "081335531338", Role: "Super Admin", PasswordHash: passDefault, IDTelegram: "5398922591", IsTelegramEnabled: true, SignatureURL: FormatSignatureURL("0432.00000")},
		{ID: uuid.New(), NIK: "0523.02239", Nama: "Haris Arifin, S.Kom", Jabatan: "IT Support", Unit: "IT", TipePegawai: model.EmployeeTypeInternal, NoHP: "082338833248", Role: "IT Support", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false},
		{ID: uuid.New(), NIK: "0624.02246", Nama: "Didit Purwanto", Jabatan: "Umum RT", Unit: "Umum RT", TipePegawai: model.EmployeeTypeInternal, NoHP: "082142846778", Role: "Engineering", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false},
		{ID: uuid.New(), NIK: "0416.02134", Nama: "Ali Ridho Arifi", Jabatan: "Umum RT-IPSRS", Unit: "IPSRS", TipePegawai: model.EmployeeTypeInternal, NoHP: "082132222123", Role: "Engineering", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false},
		{ID: uuid.New(), NIK: "0220.02199", Nama: "M. Imron", Jabatan: "Umum RT-IPSRS", Unit: "IPSRS", TipePegawai: model.EmployeeTypeInternal, NoHP: "08971543954", Role: "Engineering", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false},
		{ID: uuid.New(), NIK: "0120.02213", Nama: "Angga Prahanian Syah", Jabatan: "Umum RT-IPSRS", Unit: "IPSRS", TipePegawai: model.EmployeeTypeInternal, NoHP: "082131539520", Role: "Engineering", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false},
		{ID: uuid.New(), NIK: "52.002.223", Nama: "Abdul Wahab", Jabatan: "Umum RT-IPSRS", Unit: "IPSRS", TipePegawai: model.EmployeeTypeInternal, NoHP: "085233151284", Role: "Engineering", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false},
		{ID: uuid.New(), NIK: "0816.02139", Nama: "Ageng Supriadi", Jabatan: "Ka. Unit-Umum RT", Unit: "Umum RT", TipePegawai: model.EmployeeTypeInternal, NoHP: "085233796252", Role: "Engineering", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false},
		{ID: uuid.New(), NIK: "0325.02251", Nama: "Dimas Adi Firmansyah", Jabatan: "Umum RT-IPSRS", Unit: "IPSRS", TipePegawai: model.EmployeeTypeInternal, NoHP: "081276805711", Role: "Engineering", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false},
		{ID: uuid.New(), NIK: "0915.01133", Nama: "Dr. Fatkhur Ruli Malik Qilsi", Jabatan: "Direktur", Unit: "Direksi", TipePegawai: model.EmployeeTypeInternal, NoHP: "081326992108", Role: "Manajemen", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false},
		{ID: uuid.New(), NIK: "0309.02117", Nama: "Andre Kartawidjaja, B.Sc", Jabatan: "Ka. Umum dan Keuangan", Unit: "Direksi", TipePegawai: model.EmployeeTypeInternal, NoHP: "081230351153", Role: "Manajemen", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false},
		{ID: uuid.New(), NIK: "0317.01158", Nama: "Dr. Dhea Anyssa Rachmati", Jabatan: "Ka. Bidang Yanmed", Unit: "Pelayanan Medik", TipePegawai: model.EmployeeTypeInternal, NoHP: "082244996959", Role: "Manajemen", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false},
		{ID: uuid.New(), NIK: "102.402.322", Nama: "Dr. Andritta Febriana, Sp.MK", Jabatan: "Ka. Bidang Jangmed", Unit: "Penunjang Medik", TipePegawai: model.EmployeeTypeInternal, NoHP: "081332019999", Role: "Manajemen", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false},
		{ID: uuid.New(), NIK: "guest", Nama: "Guest", Jabatan: "-", Unit: "-", TipePegawai: model.EmployeeTypeEksternal, NoHP: "-", Role: "Guest", PasswordHash: passGuest, IDTelegram: "", IsTelegramEnabled: false},
	}

	for _, user := range users {
		DB.Create(&user)
	}

	log.Printf("[SEEDER] Master akun pengguna diinisialisasi (count=%d)", len(users))
}
