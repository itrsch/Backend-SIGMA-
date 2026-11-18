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

	// Bersihkan kolom legacy yang sudah tidak digunakan di tabel audit_logs
	DB.Exec("ALTER TABLE IF EXISTS audit_logs DROP COLUMN IF EXISTS activity")
	DB.Exec("ALTER TABLE IF EXISTS audit_logs DROP COLUMN IF EXISTS module")
	DB.Exec("ALTER TABLE IF EXISTS audit_logs DROP COLUMN IF EXISTS description")

	// Pastikan index performa pada tabel alarms dan audit/session terpasang
	DB.Exec("CREATE INDEX IF NOT EXISTS idx_alarms_sensor_telemetry_id ON alarms (sensor_telemetry_id);")
	DB.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_audit_logs_session_jti ON audit_logs (session_jti) WHERE session_jti IS NOT NULL;")
	DB.Exec("CREATE INDEX IF NOT EXISTS idx_presence_last_seen ON session_presences (last_seen_at);")

	fmt.Println("Koneksi database berhasil!")
}

// ResetTransactionalTables membersihkan seluruh tabel transaksional dengan mematuhi
// hierarki foreign key constraint PostgreSQL secara aman dan mutlak.
func ResetTransactionalTables() {
	if DB == nil {
		return
	}
	if DB.Dialector != nil && DB.Dialector.Name() == "postgres" {
		err := DB.Exec("TRUNCATE TABLE helpdesk_ticket_histories, helpdesk_tickets, notifications, alarms, sensor_telemetries CASCADE;").Error
		if err != nil {
			log.Printf("[DB RESET ERROR] Gagal TRUNCATE CASCADE: %v", err)
		} else {
			fmt.Println("Seeder: Berhasil membersihkan seluruh tabel transaksional via TRUNCATE CASCADE!")
		}
	} else {
		// Fallback untuk SQLite / testing mock
		tables := []string{
			"helpdesk_ticket_histories",
			"helpdesk_tickets",
			"notifications",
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
		fmt.Println("Seeder: 9 Sensor IoT berhasil disuntikkan!")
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
		fmt.Println("Seeder: Konfigurasi 9 Sensor berhasil disuntikkan!")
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
	// 3. Anomali Berkelanjutan: Dicatat baris baru setiap 1 menit jika kondisi bertahan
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
		// === 19-21. JAM 07:15:00 - 07:18:20 WIB (SHU-01 PERINGATAN -> NORMAL) ===
		// ==========================================
		{"Suhu Ruang Server", 7, 15, 0, 27.8, "Peringatan", "Suhu pada ruang server mencapai 27.8 °C"},
		{"Suhu Ruang Server", 7, 16, 0, 27.9, "Peringatan", "Suhu pada ruang server mencapai 27.9 °C"},
		{"Suhu Ruang Server", 7, 18, 20, 22.5, "Normal", "Suhu pada ruang server normal"},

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
		// === 31-34. JAM 09:10:00 - 09:14:30 WIB (LEAK-01 KRITIS -> NORMAL -> TKT-01) ===
		// ==========================================
		{"Deteksi Kebocoran Air", 9, 10, 0, 1.0, "Kritis", "Terdeteksi kebocoran air pada ruang server"},
		{"Deteksi Kebocoran Air", 9, 11, 0, 1.0, "Kritis", "Terdeteksi kebocoran air pada ruang server"},
		{"Deteksi Kebocoran Air", 9, 12, 0, 1.0, "Kritis", "Terdeteksi kebocoran air pada ruang server"},
		{"Deteksi Kebocoran Air", 9, 14, 30, 0.0, "Normal", "Tidak terdeteksi kebocoran air pada ruang server"},

		// ==========================================
		// === 35-37. JAM 09:40:00 - 09:44:15 WIB (DOOR-01 PERINGATAN -> NORMAL) ===
		// ==========================================
		{"Pintu Ruang Server", 9, 40, 0, 1.0, "Peringatan", "Pintu pada ruang server kebuka"},
		{"Pintu Ruang Server", 9, 41, 0, 1.0, "Peringatan", "Pintu pada ruang server kebuka"},
		{"Pintu Ruang Server", 9, 44, 15, 0.0, "Normal", "Pintu pada ruang server tertutup"},

		// ==========================================
		// === 38-41. JAM 10:05:00 - 10:12:45 WIB (SMK-01 KRITIS -> NORMAL -> TKT-02) ===
		// ==========================================
		{"Deteksi Asap", 10, 5, 0, 1.0, "Kritis", "Terdeteksi asap pada ruang server"},
		{"Deteksi Asap", 10, 6, 0, 1.0, "Kritis", "Terdeteksi asap pada ruang server"},
		{"Deteksi Asap", 10, 7, 0, 1.0, "Kritis", "Terdeteksi asap pada ruang server"},
		{"Deteksi Asap", 10, 12, 45, 0.0, "Normal", "Tidak terdeteksi asap pada ruang server"},

		// ==========================================
		// === 42-46. JAM 10:15:00 - 10:25:15 WIB (SHU-01 KRITIS -> PERINGATAN -> NORMAL -> TKT-03) ===
		// ==========================================
		{"Suhu Ruang Server", 10, 15, 0, 30.5, "Kritis", "Suhu pada ruang server mencapai 30.5 °C"},
		{"Suhu Ruang Server", 10, 16, 0, 31.2, "Kritis", "Suhu pada ruang server mencapai 31.2 °C"},
		{"Suhu Ruang Server", 10, 17, 0, 31.0, "Kritis", "Suhu pada ruang server mencapai 31 °C"},
		{"Suhu Ruang Server", 10, 20, 0, 28.0, "Peringatan", "Suhu pada ruang server mencapai 28 °C"},
		{"Suhu Ruang Server", 10, 25, 15, 22.3, "Normal", "Suhu pada ruang server normal"},

		// ==========================================
		// === 47-49. JAM 10:45:00 - 10:48:40 WIB (HUM-01 PERINGATAN -> NORMAL) ===
		// ==========================================
		{"Kelembapan Ruang Server", 10, 45, 0, 65.5, "Peringatan", "Kelembapan pada ruang server mencapai 65.5 %"},
		{"Kelembapan Ruang Server", 10, 46, 0, 66.0, "Peringatan", "Kelembapan pada ruang server mencapai 66 %"},
		{"Kelembapan Ruang Server", 10, 48, 40, 53.0, "Normal", "Kelembapan pada ruang server normal"},

		// ==========================================
		// === 50-52. JAM 10:55:00 - 10:58:10 WIB (MOV-01 KRITIS -> NORMAL -> TKT-04) ===
		// ==========================================
		{"Deteksi Gerakan", 10, 55, 0, 1.0, "Kritis", "Terdeteksi gerakan pada ruang server"},
		{"Deteksi Gerakan", 10, 56, 0, 1.0, "Kritis", "Terdeteksi gerakan pada ruang server"},
		{"Deteksi Gerakan", 10, 58, 10, 0.0, "Normal", "Tidak terdeteksi gerakan pada ruang server"},

		// ==========================================
		// === 53-61. JAM 11:20:00 WIB (SELURUH 9 SENSOR OFFLINE) ===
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

	fmt.Printf("Seeder: Menambahkan %d baris telemetri dan %d alarm demo pada 17 November 2026.\n", totalTelemetries, totalAlarms)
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

	fmt.Println("Seeder: 26 akun berhasil disuntikkan ke database (25 staf + 1 akun Guest)!")
}

// SeedHelpdeskTickets menambahkan tiket demo historis yang terhubung ke alarm kritis.
func SeedHelpdeskTickets() {
	if !strings.EqualFold(os.Getenv("SEED_DEMO_DATA"), "true") {
		return
	}
	seedHistoricalHelpdeskTickets()
	if err := seedUnassignedDemoTicket(); err != nil {
		log.Printf("Seeder: gagal menambahkan tiket demo tanpa PIC: %v", err)
	}
}

func seedHistoricalHelpdeskTickets() {
	var ticketCount int64
	if err := DB.Model(&model.HelpdeskTicket{}).Count(&ticketCount).Error; err != nil {
		log.Printf("Seeder: gagal memeriksa tiket demo: %v", err)
		return
	}
	if ticketCount > 0 {
		return
	}

	// Ambil data referensi user (Suhartono, Agung Sunaryo, Didit Purwanto)
	var suhartono, agung, didit model.User
	DB.Where("nik = ?", "0220.02202").First(&suhartono)
	DB.Where("nik = ?", "0715.02124").First(&agung)
	DB.Where("nik = ?", "0624.02246").First(&didit)

	var suhartonoID *uuid.UUID
	if suhartono.ID != uuid.Nil {
		suhartonoID = &suhartono.ID
	}
	var agungID *uuid.UUID
	if agung.ID != uuid.Nil {
		agungID = &agung.ID
	}
	var diditID *uuid.UUID
	if didit.ID != uuid.Nil {
		diditID = &didit.ID
	}

	loc := time.FixedZone("WIB", 7*3600)
	date17 := time.Date(2026, 11, 17, 0, 0, 0, 0, loc)

	type seedTicketSpec struct {
		ticketNumber   string
		sensorName     string
		triggerHour    int
		triggerMinute  int
		triggerSecond  int
		status         string
		severity       string
		keterangan     string
		assignedTo     *uuid.UUID
		assignedToName string
		assignedBy     *uuid.UUID
		assignedByName string
		notes          string
		feedback       string
		handledMinute  int
		closedMinute   int
		closedSecond   int
	}

	// Empat tiket demo historis pada 17 November 2026.
	specs := []seedTicketSpec{
		// 1. TKT-01 (09:10:00 WIB) - Kebocoran Air (Selesai - Pak Suhartono)
		{
			ticketNumber:   "TKT-01",
			sensorName:     "Deteksi Kebocoran Air",
			triggerHour:    9,
			triggerMinute:  10,
			triggerSecond:  0,
			status:         model.TicketStatusSelesai,
			severity:       model.SeverityKritis,
			keterangan:     "Terdeteksi kebocoran air pada ruang server",
			assignedTo:     suhartonoID,
			assignedToName: "Suhartono",
			assignedBy:     agungID,
			assignedByName: "Agung Sunaryo, S.Kom",
			notes:          "Cek pipa pendingin AC",
			feedback:       "Area pipa ac bocor sudah diperbaiki dan lantai sudah kering.",
			handledMinute:  12,
			closedMinute:   14,
			closedSecond:   30,
		},
		// 2. TKT-02 (10:05:00 WIB) - Deteksi Asap (Selesai - Didit Purwanto)
		{
			ticketNumber:   "TKT-02",
			sensorName:     "Deteksi Asap",
			triggerHour:    10,
			triggerMinute:  5,
			triggerSecond:  0,
			status:         model.TicketStatusSelesai,
			severity:       model.SeverityKritis,
			keterangan:     "Terdeteksi asap pada ruang server",
			assignedTo:     diditID,
			assignedToName: "Didit Purwanto",
			assignedBy:     agungID,
			assignedByName: "Agung Sunaryo, S.Kom",
			notes:          "Periksa exhaust fan",
			feedback:       "Exhaust fan telah dinyalakan dan sirkulasi udara normal.",
			handledMinute:  8,
			closedMinute:   12,
			closedSecond:   45,
		},
		// 3. TKT-03 (10:15:00 WIB) - Suhu Ruang Server (Proses - Pak Suhartono)
		{
			ticketNumber:   "TKT-03",
			sensorName:     "Suhu Ruang Server",
			triggerHour:    10,
			triggerMinute:  15,
			triggerSecond:  0,
			status:         model.TicketStatusProses,
			severity:       model.SeverityKritis,
			keterangan:     "Suhu pada ruang server mencapai 31.0 °C",
			assignedTo:     suhartonoID,
			assignedToName: "Suhartono",
			assignedBy:     agungID,
			assignedByName: "Agung Sunaryo, S.Kom",
			notes:          "Suhu melonjak mencapai 31.0 °C, segera lakukan switchover AC",
			feedback:       "Sedang dilakukan switchover ke unit AC 2, suhu mulai menurun perlahan.",
			handledMinute:  20,
			closedMinute:   0,
			closedSecond:   0,
		},
		// 4. TKT-04 (10:55:00 WIB) - Deteksi Gerakan (Aktif - Baru Ditugaskan)
		{
			ticketNumber:   "TKT-04",
			sensorName:     "Deteksi Gerakan",
			triggerHour:    10,
			triggerMinute:  55,
			triggerSecond:  0,
			status:         model.TicketStatusAktif,
			severity:       model.SeverityKritis,
			keterangan:     "Terdeteksi gerakan pada ruang server",
			assignedTo:     suhartonoID,
			assignedToName: "Suhartono",
			assignedBy:     agungID,
			assignedByName: "Agung Sunaryo, S.Kom",
			notes:          "Terdeteksi gerakan di ruang server, segera lakukan patroli security",
			handledMinute:  0,
			closedMinute:   0,
			closedSecond:   0,
		},
	}

	createdTickets := 0
	for _, sp := range specs {
		tTime := date17.Add(time.Duration(sp.triggerHour)*time.Hour + time.Duration(sp.triggerMinute)*time.Minute + time.Duration(sp.triggerSecond)*time.Second)

		// Cocokkan sensor dan waktu kejadian agar tiket tertaut ke alarm yang tepat.
		var alarm model.Alarm
		err := DB.Joins("JOIN sensors ON sensors.id = alarms.sensor_id").
			Where("sensors.sensor_name = ? AND alarms.alarm_level = ? AND alarms.triggered_at = ?",
				sp.sensorName, model.SeverityKritis, tTime).
			First(&alarm).Error
		if err != nil {
			log.Printf("Seeder: alarm demo untuk %s tidak tersedia: %v", sp.ticketNumber, err)
			continue
		}

		var handledTime *time.Time
		var closedTime *time.Time
		var assignedTime *time.Time
		var closedByID *uuid.UUID

		if sp.assignedTo != nil {
			at := tTime.Add(2 * time.Minute)
			assignedTime = &at
		}

		if sp.handledMinute > 0 {
			ht := date17.Add(time.Duration(sp.triggerHour)*time.Hour + time.Duration(sp.handledMinute)*time.Minute)
			handledTime = &ht
		}

		if sp.status == model.TicketStatusSelesai && sp.closedMinute > 0 {
			ct := date17.Add(time.Duration(sp.triggerHour)*time.Hour + time.Duration(sp.closedMinute)*time.Minute + time.Duration(sp.closedSecond)*time.Second)
			closedTime = &ct
			closedByID = sp.assignedBy
		}

		resolutionNotes := sp.notes
		if sp.feedback != "" {
			resolutionNotes = sp.feedback
		}

		ticket := model.HelpdeskTicket{
			ID:              uuid.New(),
			TicketNumber:    sp.ticketNumber,
			AlarmID:         alarm.ID,
			Severity:        sp.severity,
			AssignedBy:      sp.assignedBy,
			AssignedTo:      sp.assignedTo,
			Title:           sp.keterangan,
			Description:     sp.keterangan,
			Status:          sp.status,
			ResolutionNotes: resolutionNotes,
			ClosedBy:        closedByID,
			AssignedAt:      assignedTime,
			HandledAt:       handledTime,
			ClosedAt:        closedTime,
			CreatedAt:       tTime,
		}
		if err := DB.Create(&ticket).Error; err != nil {
			log.Printf("Seeder: gagal membuat tiket demo %s: %v", sp.ticketNumber, err)
			continue
		}
		createdTickets++

		// Riwayat Linimasa Tiket
		initHist := model.HelpdeskTicketHistory{
			ID:          uuid.New(),
			TicketID:    ticket.ID,
			Action:      "Tiket dibuat",
			Description: "Tiket insiden dibuat dengan status Aktif",
			Status:      model.TicketStatusAktif,
			ActorName:   "Sistem",
			CreatedAt:   tTime,
		}
		DB.Create(&initHist)

		if sp.assignedTo != nil {
			assignHist := model.HelpdeskTicketHistory{
				ID:          uuid.New(),
				TicketID:    ticket.ID,
				Action:      "Penugasan",
				Description: sp.notes,
				Status:      model.TicketStatusAktif,
				ActorID:     sp.assignedBy,
				ActorName:   sp.assignedByName,
				PICID:       sp.assignedTo,
				PICName:     sp.assignedToName,
				Notes:       sp.notes,
				CreatedAt:   *assignedTime,
			}
			DB.Create(&assignHist)
		}

		if handledTime != nil {
			workHist := model.HelpdeskTicketHistory{
				ID:          uuid.New(),
				TicketID:    ticket.ID,
				Action:      "Sedang dikerjakan",
				Description: "Insiden sedang ditangani oleh PIC",
				Status:      model.TicketStatusProses,
				ActorID:     sp.assignedTo,
				ActorName:   sp.assignedToName,
				PICID:       sp.assignedTo,
				PICName:     sp.assignedToName,
				CreatedAt:   *handledTime,
			}
			DB.Create(&workHist)
		}

		if sp.feedback != "" {
			feedbackHist := model.HelpdeskTicketHistory{
				ID:          uuid.New(),
				TicketID:    ticket.ID,
				Action:      "Umpan balik",
				Description: sp.feedback,
				Status:      model.TicketStatusProses,
				ActorID:     sp.assignedTo,
				ActorName:   sp.assignedToName,
				PICID:       sp.assignedTo,
				PICName:     sp.assignedToName,
				Notes:       sp.feedback,
				CreatedAt:   tTime.Add(12 * time.Minute),
			}
			DB.Create(&feedbackHist)
		}

		if sp.status == model.TicketStatusSelesai && closedTime != nil {
			resolveHist := model.HelpdeskTicketHistory{
				ID:          uuid.New(),
				TicketID:    ticket.ID,
				Action:      "Selesai",
				Description: "Tiket telah selesai ditangani dan disetujui",
				Status:      model.TicketStatusSelesai,
				ActorID:     sp.assignedBy,
				ActorName:   sp.assignedByName,
				PICID:       sp.assignedTo,
				PICName:     sp.assignedToName,
				CreatedAt:   *closedTime,
			}
			DB.Create(&resolveHist)
		}
	}

	fmt.Printf("Seeder: Menambahkan %d tiket demo Helpdesk pada 17 November 2026.\n", createdTickets)
}

func seedUnassignedDemoTicket() error {
	const number = "DEMO-SHU-01"
	const message = "Suhu ruang server mencapai 35 °C"

	return DB.Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&model.HelpdeskTicket{}).Where("ticket_number = ?", number).Count(&count).Error; err != nil || count > 0 {
			return err
		}

		var sensor model.Sensor
		if err := tx.Where("sensor_name = ?", "Suhu Ruang Server").First(&sensor).Error; err != nil {
			return err
		}
		now := time.Now()
		reading := model.SensorTelemetry{SensorID: sensor.ID, SensorValue: 35, RecordedAt: now}
		if err := tx.Create(&reading).Error; err != nil {
			return err
		}
		alarm := model.Alarm{
			SensorID: sensor.ID, SensorTelemetryID: reading.ID, AlarmLevel: model.SeverityKritis,
			Message: message, Status: model.AlarmStatusAktif, TriggeredAt: now,
		}
		if err := tx.Create(&alarm).Error; err != nil {
			return err
		}
		ticket := model.HelpdeskTicket{
			TicketNumber: number, AlarmID: alarm.ID, Severity: model.SeverityKritis,
			Title: message, Description: message, Status: model.TicketStatusAktif, CreatedAt: now,
		}
		if err := tx.Create(&ticket).Error; err != nil {
			return err
		}
		history := model.HelpdeskTicketHistory{
			TicketID: ticket.ID, Action: "Tiket dibuat", Description: "Tiket demo menunggu penugasan PIC.",
			Status: ticket.Status, ActorName: "Sistem", CreatedAt: now,
		}
		return tx.Create(&history).Error
	})
}
