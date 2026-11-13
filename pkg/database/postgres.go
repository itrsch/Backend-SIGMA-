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

	var telCount int64
	DB.Model(&model.SensorTelemetry{}).Count(&telCount)
	if telCount > 0 {
		return // Jika telemetri sudah ada, tidak perlu disuntikkan ulang
	}

	// 3. Tambahkan Data Dummy Riwayat Sensor Realistis Sesuai 4 Aturan Emas Penyimpanan
	// - Aturan 1: Anomali (Peringatan/Kritis) -> Disimpan langsung saat terdeteksi.
	// - Aturan 2: Kondisi Tetap Anomali -> Disimpan ulang setiap 1 menit.
	// - Aturan 3: Kondisi Pulih Normal -> Disimpan langsung 1 baris pemulihan.
	// - Aturan 4: Kondisi Tetap Normal -> Disimpan berkala setiap 4 jam.

	type DummyPoint struct {
		OffsetMinutes int
		OffsetSeconds int
		Value         float64
		AlarmLevel    string // "Normal", "Peringatan", "Kritis", atau "" untuk Normal biasa tanpa alarm
		AlarmMsg      string
	}

	baseTime := time.Date(2025, 5, 22, 8, 0, 0, 0, time.FixedZone("WIB", 7*3600))

	sensorScenarios := [][]DummyPoint{
		// 0. Suhu Ruang Server (SHU-01)
		{
			{0, 0, 21.5, "Normal", "Suhu pada ruang server online"}, // 08:00 Online pertama kali
			{240, 0, 21.8, "", ""},  // 12:00 Normal (4 jam)
			{480, 0, 22.1, "", ""},  // 16:00 Normal (4 jam)
			{720, 0, 21.7, "", ""},  // 20:00 Normal (4 jam)
			{960, 0, 21.4, "", ""},  // 00:00 Normal (4 jam)
			{1200, 0, 21.2, "", ""}, // 04:00 Normal (4 jam)
			{1440, 0, 22.0, "", ""}, // 08:00 Normal (4 jam)
			{1575, 0, 27.6, "Peringatan", "Suhu pada ruang server mencapai 27.6 °C"}, // 10:15 Anomali -> langsung simpan
			{1576, 0, 27.9, "Peringatan", "Suhu pada ruang server mencapai 27.9 °C"}, // 10:16 Masih peringatan -> simpan 1 menit
			{1577, 0, 28.3, "Peringatan", "Suhu pada ruang server mencapai 28.3 °C"}, // 10:17 Masih peringatan -> simpan 1 menit
			{1578, 0, 30.5, "Kritis", "Suhu pada ruang server mencapai 30.5 °C"},     // 10:18 Naik ke Kritis -> langsung simpan
			{1579, 0, 30.8, "Kritis", "Suhu pada ruang server mencapai 30.8 °C"},     // 10:19 Masih kritis -> simpan 1 menit
			{1580, 0, 30.6, "Kritis", "Suhu pada ruang server mencapai 30.6 °C"},     // 10:20 Masih kritis -> simpan 1 menit
			{1580, 15, 22.5, "Normal", "Suhu pada ruang server normal"},              // 10:20:15 Pulih ke Normal -> langsung simpan pemulihan
			{1820, 15, 21.9, "", ""},                                    // 14:20:15 Normal berlanjut -> simpan 4 jam kemudian
			{2060, 15, 21.6, "", ""},                                    // 18:20:15 Normal (4 jam)
			{2300, 15, 21.4, "", ""},                                    // 22:20:15 Normal (4 jam)
			{2540, 15, 21.2, "", ""},                                    // 02:20:15 Normal (4 jam)
			{2780, 15, 21.5, "", ""},                                    // 06:20:15 Normal (4 jam)
			{3020, 15, 21.7, "", ""},                                    // 10:20:15 Normal (4 jam)
			{3260, 15, 21.4, "", ""},                                    // 14:20:15 Normal (4 jam)
			{3500, 15, 21.5, "", ""},                                    // 18:20:15 Normal (4 jam)
			{3740, 15, 21.3, "", ""},                                    // 22:20:15 Normal (4 jam)
			{3980, 15, 21.4, "", ""},                                    // 02:20:15 Normal (4 jam)
			{4100, 0, 0.0, "Offline", "Suhu pada ruang server offline"}, // Sempat offline
			{4130, 0, 21.5, "Normal", "Suhu pada ruang server online"},  // Online kembali
			{4220, 15, 21.5, "", ""},                                    // 06:20:15 Normal (4 jam)
		},
		// 1. Suhu Rak Server (SHU-02)
		{
			{30, 0, 23.2, "Normal", "Suhu pada rak server online"}, // 08:30 Online pertama kali
			{270, 0, 23.5, "", ""},                                 // 12:30 Normal (4 jam)
			{510, 0, 23.6, "", ""},                                 // 16:30 Normal (4 jam)
			{750, 0, 23.4, "", ""},                                 // 20:30 Normal (4 jam)
			{990, 0, 23.1, "", ""},                                 // 00:30 Normal (4 jam)
			{1230, 0, 23.3, "", ""},                                // 04:30 Normal (4 jam)
			{1470, 0, 23.5, "", ""},                                // 08:30 Normal (4 jam)
			{1710, 0, 23.3, "", ""},                                // 12:30 Normal (4 jam)
			{1890, 0, 27.8, "Peringatan", "Suhu pada rak server mencapai 27.8 °C"}, // 15:30 Anomali -> langsung simpan
			{1891, 0, 28.1, "Peringatan", "Suhu pada rak server mencapai 28.1 °C"}, // 15:31 Masih peringatan -> 1 menit
			{1892, 0, 28.4, "Peringatan", "Suhu pada rak server mencapai 28.4 °C"}, // 15:32 Masih peringatan -> 1 menit
			{1892, 15, 23.4, "Normal", "Suhu pada rak server normal"},              // 15:32:15 Pulih ke Normal -> langsung simpan
			{2132, 15, 23.3, "", ""},                                  // 19:32:15 Normal (4 jam)
			{2372, 15, 23.5, "", ""},                                  // 23:32:15 Normal (4 jam)
			{2612, 15, 23.2, "", ""},                                  // 03:32:15 Normal (4 jam)
			{2852, 15, 23.4, "", ""},                                  // 07:32:15 Normal (4 jam)
			{3092, 15, 23.6, "", ""},                                  // 11:32:15 Normal (4 jam)
			{3332, 15, 23.3, "", ""},                                  // 15:32:15 Normal (4 jam)
			{3572, 15, 23.2, "", ""},                                  // 19:32:15 Normal (4 jam)
			{3812, 15, 23.5, "", ""},                                  // 23:32:15 Normal (4 jam)
			{4050, 0, 0.0, "Offline", "Suhu pada rak server offline"}, // Sempat offline
			{4080, 0, 23.4, "Normal", "Suhu pada rak server online"},  // Online kembali
			{4320, 0, 23.3, "", ""},                                   // Normal
			{4560, 0, 23.5, "", ""},                                   // Normal
			{4800, 0, 23.4, "", ""},                                   // Normal
			{5018, 0, 0.0, "Offline", "Suhu pada rak server offline"}, // Status terkini: Offline
		},
		// 2. Kelembapan Ruang Server (HUM-01)
		{
			{0, 0, 52.0, "Normal", "Kelembapan pada ruang server online"}, // 08:00 Online pertama kali
			{240, 0, 51.5, "", ""},  // 12:00 Normal (4 jam)
			{480, 0, 53.0, "", ""},  // 16:00 Normal (4 jam)
			{720, 0, 52.4, "", ""},  // 20:00 Normal (4 jam)
			{960, 0, 51.8, "", ""},  // 00:00 Normal (4 jam)
			{1200, 0, 52.2, "", ""}, // 04:00 Normal (4 jam)
			{1440, 0, 52.5, "", ""}, // 08:00 Normal (4 jam)
			{1630, 0, 63.5, "Peringatan", "Kelembapan pada ruang server mencapai 63.5 %"}, // 11:10 Anomali -> langsung simpan
			{1631, 0, 64.2, "Peringatan", "Kelembapan pada ruang server mencapai 64.2 %"}, // 11:11 Masih peringatan -> 1 menit
			{1632, 0, 72.5, "Kritis", "Kelembapan pada ruang server mencapai 72.5 %"},     // 11:12 Naik ke Kritis -> langsung simpan
			{1633, 0, 73.0, "Kritis", "Kelembapan pada ruang server mencapai 73.0 %"},     // 11:13 Masih kritis -> 1 menit
			{1634, 0, 72.8, "Kritis", "Kelembapan pada ruang server mencapai 72.8 %"},     // 11:14 Masih kritis -> 1 menit
			{1634, 15, 53.2, "Normal", "Kelembapan pada ruang server normal"},             // 11:14:15 Pulih ke Normal -> langsung simpan
			{1874, 15, 52.1, "", ""}, // 15:14:15 Normal (4 jam)
			{2114, 15, 51.9, "", ""}, // 19:14:15 Normal (4 jam)
			{2354, 15, 52.3, "", ""}, // 23:14:15 Normal (4 jam)
			{2594, 15, 52.0, "", ""}, // 03:14:15 Normal (4 jam)
			{2834, 15, 51.7, "", ""}, // 07:14:15 Normal (4 jam)
			{3074, 15, 52.5, "", ""}, // 11:14:15 Normal (4 jam)
			{3314, 15, 52.1, "", ""}, // 15:14:15 Normal (4 jam)
			{3554, 15, 51.8, "", ""}, // 19:14:15 Normal (4 jam)
			{3794, 15, 52.4, "", ""}, // 23:14:15 Normal (4 jam)
			{4034, 15, 52.0, "", ""}, // 03:14:15 Normal (4 jam)
			{4150, 0, 0.0, "Offline", "Kelembapan pada ruang server offline"}, // Sempat offline
			{4180, 0, 52.0, "Normal", "Kelembapan pada ruang server online"},  // Online kembali
			{4274, 15, 51.6, "", ""}, // 07:14:15 Normal (4 jam)
			{4514, 15, 52.2, "", ""}, // 11:14:15 Normal (4 jam)
		},
		// 3. Kelembapan Rak Server (HUM-02)
		{
			{15, 0, 49.5, "Normal", "Kelembapan pada rak server online"}, // 08:15 Online pertama kali
			{255, 0, 50.0, "", ""},  // 12:15 Normal (4 jam)
			{495, 0, 48.8, "", ""},  // 16:15 Normal (4 jam)
			{735, 0, 50.2, "", ""},  // 20:15 Normal (4 jam)
			{975, 0, 49.7, "", ""},  // 00:15 Normal (4 jam)
			{1215, 0, 49.2, "", ""}, // 04:15 Normal (4 jam)
			{1455, 0, 50.5, "", ""}, // 08:15 Normal (4 jam)
			{1695, 0, 49.8, "", ""}, // 12:15 Normal (4 jam)
			{1925, 0, 36.5, "Peringatan", "Kelembapan pada rak server mencapai 36.5 %"}, // 16:05 Anomali -> langsung simpan
			{1926, 0, 35.8, "Peringatan", "Kelembapan pada rak server mencapai 35.8 %"}, // 16:06 Masih peringatan -> 1 menit
			{1927, 0, 35.2, "Peringatan", "Kelembapan pada rak server mencapai 35.2 %"}, // 16:07 Masih peringatan -> 1 menit
			{1927, 20, 49.0, "Normal", "Kelembapan pada rak server normal"},             // 16:07:20 Pulih ke Normal -> langsung simpan
			{2167, 20, 49.8, "", ""}, // 20:07:20 Normal (4 jam)
			{2407, 20, 49.3, "", ""}, // 00:07:20 Normal (4 jam)
			{2647, 20, 50.1, "", ""}, // 04:07:20 Normal (4 jam)
			{2887, 20, 49.6, "", ""}, // 08:07:20 Normal (4 jam)
			{3127, 20, 49.0, "", ""}, // 12:07:20 Normal (4 jam)
			{3367, 20, 50.2, "", ""}, // 16:07:20 Normal (4 jam)
			{3607, 20, 49.7, "", ""}, // 20:07:20 Normal (4 jam)
			{3847, 20, 49.1, "", ""}, // 00:07:20 Normal (4 jam)
			{4050, 0, 0.0, "Offline", "Kelembapan pada rak server offline"}, // Sempat offline
			{4080, 0, 49.5, "Normal", "Kelembapan pada rak server online"},  // Online kembali
			{4320, 0, 49.2, "", ""}, // Normal
			{4560, 0, 49.8, "", ""}, // Normal
			{4800, 0, 50.1, "", ""}, // Normal
			{5018, 0, 0.0, "Offline", "Kelembapan pada rak server offline"}, // Status saat ini: Offline
		},
		// 4. Pintu Ruang Server (DOOR-01)
		{
			{0, 0, 0.0, "Normal", "Pintu pada ruang server online"}, // 08:00 Online
			{240, 0, 0.0, "", ""},  // 12:00 Normal (4 jam)
			{480, 0, 0.0, "", ""},  // 16:00 Normal (4 jam)
			{720, 0, 0.0, "", ""},  // 20:00 Normal (4 jam)
			{960, 0, 0.0, "", ""},  // 00:00 Normal (4 jam)
			{1200, 0, 0.0, "", ""}, // 04:00 Normal (4 jam)
			{1440, 0, 0.0, "", ""}, // 08:00 Normal (4 jam)
			{1530, 0, 1.0, "Peringatan", "Pintu pada ruang server kebuka"}, // 09:30 Peringatan -> langsung simpan
			{1531, 0, 1.0, "Peringatan", "Pintu pada ruang server kebuka"}, // 09:31 Masih peringatan -> 1 menit
			{1532, 0, 1.0, "Peringatan", "Pintu pada ruang server kebuka"}, // 09:32 Masih peringatan -> 1 menit
			{1532, 20, 0.0, "Normal", "Pintu pada ruang server tertutup"},  // 09:32:20 Pintu ditutup -> pemulihan
			{1772, 20, 0.0, "", ""}, // 13:32:20 Normal (4 jam)
			{2012, 20, 0.0, "", ""},
			{2252, 20, 0.0, "", ""},
			{2492, 20, 0.0, "", ""},
			{2732, 20, 0.0, "", ""},
			{2972, 20, 0.0, "", ""},
			{3212, 20, 0.0, "", ""},
			{3452, 20, 0.0, "", ""},
			{3692, 20, 0.0, "", ""},
			{3932, 20, 0.0, "", ""},
			{4172, 20, 0.0, "", ""},
			{4412, 20, 0.0, "", ""},
		},
		// 5. Deteksi Gerakan (MOV-01) - Pencatatan per detik saat aktif (Level: Kritis, tanpa teks durasi)
		{
			{0, 0, 0.0, "Normal", "Deteksi gerakan pada ruang server online"}, // 08:00 Online
			{240, 0, 0.0, "", ""},
			{480, 0, 0.0, "", ""},
			{720, 0, 0.0, "", ""},
			{960, 0, 0.0, "", ""},
			{1200, 0, 0.0, "", ""},
			{1440, 0, 0.0, "", ""},
			{1680, 0, 0.0, "", ""},
			{1920, 0, 0.0, "", ""},
			{2160, 0, 0.0, "", ""},
			{2290, 3, 1.0, "Kritis", "Terdeteksi gerakan pada ruang server"},        // 22:10:03 Kritis
			{2290, 4, 1.0, "Kritis", "Terdeteksi gerakan pada ruang server"},        // 22:10:04 Kritis
			{2290, 5, 1.0, "Kritis", "Terdeteksi gerakan pada ruang server"},        // 22:10:05 Kritis
			{2290, 6, 1.0, "Kritis", "Terdeteksi gerakan pada ruang server"},        // 22:10:06 Kritis
			{2290, 7, 1.0, "Kritis", "Terdeteksi gerakan pada ruang server"},        // 22:10:07 Kritis
			{2290, 15, 0.0, "Normal", "Tidak terdeteksi gerakan pada ruang server"}, // 22:10:15 Pemulihan langsung
			{2530, 15, 0.0, "", ""}, // 02:10:15 Normal (4 jam)
			{2770, 15, 0.0, "", ""},
			{3010, 15, 0.0, "", ""},
			{3250, 15, 0.0, "", ""},
			{3490, 15, 0.0, "", ""},
			{3730, 15, 0.0, "", ""},
			{3970, 15, 0.0, "", ""},
			{4210, 15, 0.0, "", ""},
			{4450, 15, 0.0, "", ""},
			{4690, 15, 0.0, "", ""},
			{4930, 15, 0.0, "", ""},
			{5170, 15, 0.0, "", ""},
		},
		// 6. Deteksi Getaran (VBR-01) - Pencatatan saat getaran aktif (Level: Kritis, tanpa teks durasi)
		{
			{0, 0, 0.0, "Normal", "Deteksi getaran pada ruang server online"}, // 08:00 Online
			{240, 0, 0.0, "", ""},
			{480, 0, 0.0, "", ""},
			{720, 0, 0.0, "", ""},
			{960, 0, 0.0, "", ""},
			{1200, 0, 0.0, "", ""},
			{1440, 0, 0.0, "", ""},
			{1680, 0, 0.0, "", ""},
			{1815, 5, 1.0, "Kritis", "Terdeteksi getaran pada ruang server"},        // 14:15:05 Kritis
			{1815, 6, 1.0, "Kritis", "Terdeteksi getaran pada ruang server"},        // 14:15:06 Kritis
			{1815, 7, 1.0, "Kritis", "Terdeteksi getaran pada ruang server"},        // 14:15:07 Kritis
			{1815, 15, 0.0, "Normal", "Tidak terdeteksi getaran pada ruang server"}, // 14:15:15 Pemulihan langsung
			{2055, 15, 0.0, "", ""}, // 18:15:15 Normal (4 jam)
			{2295, 15, 0.0, "", ""},
			{2535, 15, 0.0, "", ""},
			{2775, 15, 0.0, "", ""},
			{3015, 15, 0.0, "", ""},
			{3255, 15, 0.0, "", ""},
			{3495, 15, 0.0, "", ""},
			{3735, 15, 0.0, "", ""},
			{3975, 15, 0.0, "", ""},
			{4215, 15, 0.0, "", ""},
			{4455, 15, 0.0, "", ""},
			{4695, 15, 0.0, "", ""},
			{4935, 15, 0.0, "", ""},
			{5175, 15, 0.0, "", ""},
		},
		// 7. Deteksi Asap (SMK-01)
		{
			{0, 0, 0.0, "Normal", "Deteksi asap pada ruang server online"}, // 08:00 Online
			{240, 0, 0.0, "", ""},
			{480, 0, 0.0, "", ""},
			{720, 0, 0.0, "", ""},
			{960, 0, 0.0, "", ""},
			{1200, 0, 0.0, "", ""},
			{1440, 0, 0.0, "", ""},
			{1680, 0, 0.0, "", ""},
			{1780, 0, 1.0, "Kritis", "Terdeteksi asap pada ruang server"},        // 13:40 Kritis -> langsung simpan
			{1781, 0, 1.0, "Kritis", "Terdeteksi asap pada ruang server"},        // 13:41 Masih kritis -> 1 menit
			{1782, 0, 1.0, "Kritis", "Terdeteksi asap pada ruang server"},        // 13:42 Masih kritis -> 1 menit
			{1782, 25, 0.0, "Normal", "Tidak terdeteksi asap pada ruang server"}, // 13:42:25 Asap reda -> langsung simpan pemulihan
			{2022, 25, 0.0, "", ""}, // 17:42:25 Normal (4 jam)
			{2262, 25, 0.0, "", ""},
			{2502, 25, 0.0, "", ""},
			{2742, 25, 0.0, "", ""},
			{2982, 25, 0.0, "", ""},
			{3222, 25, 0.0, "", ""},
			{3462, 25, 0.0, "", ""},
			{3702, 25, 0.0, "", ""},
			{3942, 25, 0.0, "", ""},
			{4182, 25, 0.0, "", ""},
			{4422, 25, 0.0, "", ""},
			{4662, 25, 0.0, "", ""},
			{4902, 25, 0.0, "", ""},
		},
		// 8. Deteksi Kebocoran Air (LEAK-01)
		{
			{0, 0, 0.0, "Normal", "Deteksi kebocoran air pada ruang server online"}, // 08:00 Online
			{240, 0, 0.0, "", ""},
			{480, 0, 0.0, "", ""},
			{720, 0, 0.0, "", ""},
			{960, 0, 0.0, "", ""},
			{1200, 0, 0.0, "", ""},
			{1425, 0, 1.0, "Kritis", "Terdeteksi kebocoran air pada ruang server"},        // 07:45 Kritis -> langsung simpan
			{1426, 0, 1.0, "Kritis", "Terdeteksi kebocoran air pada ruang server"},        // 07:46 Masih kritis -> 1 menit
			{1427, 0, 1.0, "Kritis", "Terdeteksi kebocoran air pada ruang server"},        // 07:47 Masih kritis -> 1 menit
			{1427, 20, 0.0, "Normal", "Tidak terdeteksi kebocoran air pada ruang server"}, // 07:47:20 Area dikeringkan -> langsung simpan pemulihan
			{1667, 20, 0.0, "", ""}, // 11:47:20 Normal (4 jam)
			{1907, 20, 0.0, "", ""},
			{2147, 20, 0.0, "", ""},
			{2387, 20, 0.0, "", ""},
			{2627, 20, 0.0, "", ""},
			{2867, 20, 0.0, "", ""},
			{3107, 20, 0.0, "", ""},
			{3347, 20, 0.0, "", ""},
			{3587, 20, 0.0, "", ""},
			{3827, 20, 0.0, "", ""},
			{4067, 20, 0.0, "", ""},
			{4307, 20, 0.0, "", ""},
			{4547, 20, 0.0, "", ""},
			{4787, 20, 0.0, "", ""},
			{5027, 20, 0.0, "", ""},
		},
	}

	totalTelemetries := 0
	totalAlarms := 0

	for sIdx, pts := range sensorScenarios {
		if sIdx >= len(sensors) {
			break
		}
		sID := sensors[sIdx].ID

		for _, pt := range pts {
			t := baseTime.Add(time.Duration(pt.OffsetMinutes)*time.Minute + time.Duration(pt.OffsetSeconds)*time.Second)
			telID := uuid.New()

			tel := model.SensorTelemetry{
				ID:          telID,
				SensorID:    sID,
				SensorValue: pt.Value,
				RecordedAt:  t,
			}
			DB.Create(&tel)
			totalTelemetries++

			if pt.AlarmLevel != "" {
				var resolvedTime *time.Time
				status := "Selesai"
				if pt.AlarmLevel == "Offline" && pt.OffsetMinutes >= 5000 {
					status = "Aktif"
					resolvedTime = nil
				} else {
					rt := t.Add(10 * time.Minute)
					resolvedTime = &rt
				}

				alarm := model.Alarm{
					ID:                uuid.New(),
					SensorID:          sID,
					SensorTelemetryID: telID,
					AlarmLevel:        pt.AlarmLevel,
					Message:           pt.AlarmMsg,
					Status:            status,
					TriggeredAt:       t,
					ResolvedAt:        resolvedTime,
				}
				DB.Create(&alarm)
				totalAlarms++
			}
		}
	}

	fmt.Printf("Seeder: Berhasil menambahkan %d baris telemetri dan %d alarm dummy sesuai 4 Aturan Emas!\n", totalTelemetries, totalAlarms)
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
		// Backfill signature_url untuk user yang belum memiliki tanda tangan
		var existingUsers []model.User
		DB.Where("signature_url = '' OR signature_url IS NULL").Find(&existingUsers)
		for _, u := range existingUsers {
			sigURL := FormatSignatureURL(u.NIK)
			DB.Model(&model.User{}).Where("id = ?", u.ID).Update("signature_url", sigURL)
		}
		// Bersihkan data dummy mock login agar data last_login murni riil (null jika belum pernah login)
		mockLoginTime := time.Date(2026, 10, 27, 6, 35, 0, 0, time.UTC)
		DB.Model(&model.User{}).Where("last_login = ?", mockLoginTime).Update("last_login", nil)
		return
	}

	passDefault, _ := utils.HashPassword("rsch123")
	passGuest, _ := utils.HashPassword("guest123")

	users := []model.User{
		{ID: uuid.New(), NIK: "0421.00005", Nama: "ARIFIN EFENDI", Jabatan: "Security", Unit: "Security", TipePegawai: model.EmployeeTypeInternal, NoHP: "081233109975", Role: "Security", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false, SignatureURL: FormatSignatureURL("0421.00005")},
		{ID: uuid.New(), NIK: "0621.00016", Nama: "RAHMAT RIYANTO", Jabatan: "Security", Unit: "Security", TipePegawai: model.EmployeeTypeEksternal, NoHP: "082139599950", Role: "Security", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false, SignatureURL: FormatSignatureURL("0621.00016")},
		{ID: uuid.New(), NIK: "0621.00015", Nama: "MOCHAMAD RONI", Jabatan: "Security", Unit: "Security", TipePegawai: model.EmployeeTypeEksternal, NoHP: "085311048313", Role: "Security", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false, SignatureURL: FormatSignatureURL("0621.00015")},
		{ID: uuid.New(), NIK: "0220.02202", Nama: "SUHARTONO", Jabatan: "Koordinator-Security", Unit: "Security", TipePegawai: model.EmployeeTypeEksternal, NoHP: "085784536927", Role: "Security", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false, SignatureURL: FormatSignatureURL("0220.02202")},
		{ID: uuid.New(), NIK: "0222.00055", Nama: "MOCH. JAILANI", Jabatan: "Security", Unit: "Security", TipePegawai: model.EmployeeTypeEksternal, NoHP: "081238904343", Role: "Security", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false, SignatureURL: FormatSignatureURL("0222.00055")},
		{ID: uuid.New(), NIK: "0222.00052", Nama: "HADI WIJAYA", Jabatan: "Security", Unit: "Security", TipePegawai: model.EmployeeTypeEksternal, NoHP: "082336726008", Role: "Security", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false, SignatureURL: FormatSignatureURL("0222.00052")},
		{ID: uuid.New(), NIK: "0422.00067", Nama: "BELLA KURNIA CRISTA", Jabatan: "Security", Unit: "Security", TipePegawai: model.EmployeeTypeEksternal, NoHP: "085943441801", Role: "Security", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false, SignatureURL: FormatSignatureURL("0422.00067")},
		{ID: uuid.New(), NIK: "0224.00096", Nama: "RISKI ADI PUTRA", Jabatan: "Security", Unit: "Security", TipePegawai: model.EmployeeTypeInternal, NoHP: "081252532093", Role: "Security", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false, SignatureURL: FormatSignatureURL("0224.00096")},
		{ID: uuid.New(), NIK: "1024.00109", Nama: "GESTI HOLILA", Jabatan: "Security", Unit: "Security", TipePegawai: model.EmployeeTypeEksternal, NoHP: "089530367474", Role: "Security", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false, SignatureURL: FormatSignatureURL("1024.00109")},
		{ID: uuid.New(), NIK: "0125.00113", Nama: "Edo Candra Putra", Jabatan: "Security", Unit: "Security", TipePegawai: model.EmployeeTypeEksternal, NoHP: "0", Role: "Security", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false, SignatureURL: FormatSignatureURL("0125.00113")},
		{ID: uuid.New(), NIK: "0518.02163", Nama: "Rani Ekasari Pratiwi, Amd.", Jabatan: "IT Support", Unit: "IT", TipePegawai: model.EmployeeTypeInternal, NoHP: "082234514825", Role: "IT Support", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false, SignatureURL: FormatSignatureURL("0518.02163")},
		{ID: uuid.New(), NIK: "0715.02124", Nama: "Agung Sunaryo, S.Kom", Jabatan: "Penanggung Jawab Informasi dan Teknologi", Unit: "IT", TipePegawai: model.EmployeeTypeInternal, NoHP: "08990523963", Role: "Super Admin", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false, SignatureURL: FormatSignatureURL("0715.02124")},
		{ID: uuid.New(), NIK: "0432.00000", Nama: "Nabiel", Jabatan: "Penanggung Jawab Informasi dan Teknologi", Unit: "IT", TipePegawai: model.EmployeeTypeInternal, NoHP: "081335531338", Role: "Super Admin", PasswordHash: passDefault, IDTelegram: "5398922591", IsTelegramEnabled: true, SignatureURL: FormatSignatureURL("0432.00000")},
		{ID: uuid.New(), NIK: "0523.02239", Nama: "Haris Arifin, S.Kom", Jabatan: "IT Support", Unit: "IT", TipePegawai: model.EmployeeTypeInternal, NoHP: "082338833248", Role: "IT Support", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false, SignatureURL: FormatSignatureURL("0523.02239")},
		{ID: uuid.New(), NIK: "0624.02246", Nama: "Didit Purwanto", Jabatan: "Umum RT", Unit: "Umum RT", TipePegawai: model.EmployeeTypeInternal, NoHP: "082142846778", Role: "Engineering", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false, SignatureURL: FormatSignatureURL("0624.02246")},
		{ID: uuid.New(), NIK: "0416.02134", Nama: "Ali Ridho Arifi", Jabatan: "Umum RT-IPSRS", Unit: "IPSRS", TipePegawai: model.EmployeeTypeInternal, NoHP: "082132222123", Role: "Engineering", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false, SignatureURL: FormatSignatureURL("0416.02134")},
		{ID: uuid.New(), NIK: "0220.02199", Nama: "M. Imron", Jabatan: "Umum RT-IPSRS", Unit: "IPSRS", TipePegawai: model.EmployeeTypeInternal, NoHP: "08971543954", Role: "Engineering", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false, SignatureURL: FormatSignatureURL("0220.02199")},
		{ID: uuid.New(), NIK: "0120.02213", Nama: "Angga Prahanian Syah", Jabatan: "Umum RT-IPSRS", Unit: "IPSRS", TipePegawai: model.EmployeeTypeInternal, NoHP: "082131539520", Role: "Engineering", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false, SignatureURL: FormatSignatureURL("0120.02213")},
		{ID: uuid.New(), NIK: "52.002.223", Nama: "Abdul Wahab", Jabatan: "Umum RT-IPSRS", Unit: "IPSRS", TipePegawai: model.EmployeeTypeInternal, NoHP: "085233151284", Role: "Engineering", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false, SignatureURL: FormatSignatureURL("52.002.223")},
		{ID: uuid.New(), NIK: "0816.02139", Nama: "Ageng Supriadi", Jabatan: "Ka. Unit-Umum RT", Unit: "Umum RT", TipePegawai: model.EmployeeTypeInternal, NoHP: "085233796252", Role: "Engineering", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false, SignatureURL: FormatSignatureURL("0816.02139")},
		{ID: uuid.New(), NIK: "0325.02251", Nama: "Dimas Adi Firmansyah", Jabatan: "Umum RT-IPSRS", Unit: "IPSRS", TipePegawai: model.EmployeeTypeInternal, NoHP: "081276805711", Role: "Engineering", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false, SignatureURL: FormatSignatureURL("0325.02251")},
		{ID: uuid.New(), NIK: "0915.01133", Nama: "dr. Fatkhur Ruli Malik Qilsi", Jabatan: "Direktur", Unit: "Direksi", TipePegawai: model.EmployeeTypeInternal, NoHP: "081326992108", Role: "Manajemen", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false, SignatureURL: FormatSignatureURL("0915.01133")},
		{ID: uuid.New(), NIK: "0309.02117", Nama: "Andre Kartawidjaja, B.Sc", Jabatan: "Ka. Umum dan Keuangan", Unit: "Direksi", TipePegawai: model.EmployeeTypeInternal, NoHP: "081230351153", Role: "Manajemen", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false, SignatureURL: FormatSignatureURL("0309.02117")},
		{ID: uuid.New(), NIK: "0317.01158", Nama: "dr. Dhea Anyssa Rachmati", Jabatan: "Ka. Bidang Yanmed", Unit: "Pelayanan Medik", TipePegawai: model.EmployeeTypeInternal, NoHP: "082244996959", Role: "Manajemen", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false, SignatureURL: FormatSignatureURL("0317.01158")},
		{ID: uuid.New(), NIK: "102.402.322", Nama: "dr. Andritta Febriana, Sp.MK", Jabatan: "Ka. Bidang Jangmed", Unit: "Penunjang Medik", TipePegawai: model.EmployeeTypeInternal, NoHP: "081332019999", Role: "Manajemen", PasswordHash: passDefault, IDTelegram: "", IsTelegramEnabled: false, SignatureURL: FormatSignatureURL("102.402.322")},
		{ID: uuid.New(), NIK: "guest", Nama: "Guest", Jabatan: "-", Unit: "-", TipePegawai: model.EmployeeTypeEksternal, NoHP: "-", Role: "Guest", PasswordHash: passGuest, IDTelegram: "", IsTelegramEnabled: false, SignatureURL: FormatSignatureURL("guest")},
	}

	for _, user := range users {
		DB.Create(&user)
	}

	fmt.Println("Seeder: 26 akun berhasil disuntikkan ke database (25 staf + 1 akun Guest)!")
}

// SeedHelpdeskTickets menyuntikkan data 16 tiket helpdesk terurut kronologis (TKT-01 terlama s/d TKT-16 terbaru)
func SeedHelpdeskTickets() {
	// Cek apakah data 16 tiket sudah berurutan kronologis (TKT-16 adalah yang paling baru dan berstatus Aktif)
	var tkt16 model.HelpdeskTicket
	err := DB.Where("ticket_number = ?", "TKT-16").First(&tkt16).Error
	if err == nil && tkt16.Status == model.TicketStatusAktif {
		return
	}

	// Bersihkan data lama jika belum lengkap/belum terurut kronologis
	DB.Exec("DELETE FROM helpdesk_ticket_histories")
	DB.Exec("DELETE FROM helpdesk_tickets")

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

	// Ambil seluruh sensor untuk referensi
	var sensors []model.Sensor
	DB.Find(&sensors)
	sensorMap := make(map[string]model.Sensor)
	for _, s := range sensors {
		sensorMap[s.SensorName] = s
	}

	now := time.Now()

	type seedTicketSpec struct {
		ticketNumber   string
		sensorName     string
		status         string
		severity       string
		keterangan     string
		timeOffset     time.Duration
		assignedTo     *uuid.UUID
		assignedToName string
		assignedBy     *uuid.UUID
		assignedByName string
		notes          string
		feedback       string
	}

	// Data 16 tiket urut kronologis: TKT-01 terlama (-72 jam) s/d TKT-16 terbaru (-10 menit).
	// TKT 1-12 status Selesai. TKT 13-16 status Aktif/Proses.
	// Tepat 8 tiket ditugaskan kepada Pak SUHARTONO (TKT-01, 04, 07, 09, 11, 14, 15, 16).
	specs := []seedTicketSpec{
		// 1. TKT-01 (-72 jam lalu) - Selesai (Pak Suhartono)
		{
			ticketNumber:   "TKT-01",
			sensorName:     "Deteksi Kebocoran Air",
			status:         model.TicketStatusSelesai,
			severity:       model.SeverityKritis,
			keterangan:     "Terdeteksi kebocoran air pada ruang server",
			timeOffset:     -72 * time.Hour,
			assignedTo:     suhartonoID,
			assignedToName: "SUHARTONO",
			assignedBy:     agungID,
			assignedByName: "Agung Sunaryo, S.Kom",
			notes:          "Cek pipa pendingin AC",
			feedback:       "Area pipa ac bocor sudah diperbaiki dan lantai sudah kering.",
		},
		// 2. TKT-02 (-60 jam lalu) - Selesai (Didit Purwanto)
		{
			ticketNumber:   "TKT-02",
			sensorName:     "Deteksi Asap",
			status:         model.TicketStatusSelesai,
			severity:       model.SeverityKritis,
			keterangan:     "Terdeteksi asap pada ruang server",
			timeOffset:     -60 * time.Hour,
			assignedTo:     diditID,
			assignedToName: "Didit Purwanto",
			assignedBy:     agungID,
			assignedByName: "Agung Sunaryo, S.Kom",
			notes:          "Periksa exhaust fan",
			feedback:       "Exhaust fan sudah dinyalakan.",
		},
		// 3. TKT-03 (-48 jam lalu) - Selesai (Didit Purwanto)
		{
			ticketNumber:   "TKT-03",
			sensorName:     "Pintu Ruang Server",
			status:         model.TicketStatusSelesai,
			severity:       model.SeverityKritis,
			keterangan:     "Pintu pada ruang server kebuka",
			timeOffset:     -48 * time.Hour,
			assignedTo:     diditID,
			assignedToName: "Didit Purwanto",
			assignedBy:     agungID,
			assignedByName: "Agung Sunaryo, S.Kom",
			notes:          "Cek access RFID",
			feedback:       "Kunci RFID berfungsi normal.",
		},
		// 4. TKT-04 (-40 jam lalu) - Selesai (Pak Suhartono)
		{
			ticketNumber:   "TKT-04",
			sensorName:     "Kelembapan Ruang Server",
			status:         model.TicketStatusSelesai,
			severity:       model.SeverityKritis,
			keterangan:     "Kelembapan pada ruang server mencapai 75 %",
			timeOffset:     -40 * time.Hour,
			assignedTo:     suhartonoID,
			assignedToName: "SUHARTONO",
			assignedBy:     agungID,
			assignedByName: "Agung Sunaryo, S.Kom",
			notes:          "Nyalakan alat dehumidifier",
			feedback:       "Dehumidifier ruang server sudah diaktifkan, kelembapan kembali normal.",
		},
		// 5. TKT-05 (-32 jam lalu) - Selesai (Didit Purwanto)
		{
			ticketNumber:   "TKT-05",
			sensorName:     "Suhu Ruang Server",
			status:         model.TicketStatusSelesai,
			severity:       model.SeverityKritis,
			keterangan:     "Suhu pada ruang server mencapai 28 °C",
			timeOffset:     -32 * time.Hour,
			assignedTo:     diditID,
			assignedToName: "Didit Purwanto",
			assignedBy:     agungID,
			assignedByName: "Agung Sunaryo, S.Kom",
			notes:          "Periksa filter AC",
			feedback:       "Filter AC dibersihkan dan suhu stabil 22 °C.",
		},
		// 6. TKT-06 (-24 jam lalu) - Selesai (Didit Purwanto)
		{
			ticketNumber:   "TKT-06",
			sensorName:     "Suhu Rak Server",
			status:         model.TicketStatusSelesai,
			severity:       model.SeverityKritis,
			keterangan:     "Suhu pada rak server mencapai 29 °C",
			timeOffset:     -24 * time.Hour,
			assignedTo:     diditID,
			assignedToName: "Didit Purwanto",
			assignedBy:     agungID,
			assignedByName: "Agung Sunaryo, S.Kom",
			notes:          "Periksa airflow rak server",
			feedback:       "Airflow rak server kembali lancar.",
		},
		// 7. TKT-07 (-18 jam lalu) - Selesai (Pak Suhartono)
		{
			ticketNumber:   "TKT-07",
			sensorName:     "Deteksi Getaran",
			status:         model.TicketStatusSelesai,
			severity:       model.SeverityKritis,
			keterangan:     "Terdeteksi getaran pada ruang server",
			timeOffset:     -18 * time.Hour,
			assignedTo:     suhartonoID,
			assignedToName: "SUHARTONO",
			assignedBy:     agungID,
			assignedByName: "Agung Sunaryo, S.Kom",
			notes:          "Cek getaran ruang server",
			feedback:       "Getaran berasal dari genset saat pengetesan berkala.",
		},
		// 8. TKT-08 (-14 jam lalu) - Selesai (Didit Purwanto)
		{
			ticketNumber:   "TKT-08",
			sensorName:     "Deteksi Gerakan",
			status:         model.TicketStatusSelesai,
			severity:       model.SeverityKritis,
			keterangan:     "Terdeteksi gerakan pada ruang server",
			timeOffset:     -14 * time.Hour,
			assignedTo:     diditID,
			assignedToName: "Didit Purwanto",
			assignedBy:     agungID,
			assignedByName: "Agung Sunaryo, S.Kom",
			notes:          "Patroli security",
			feedback:       "Petugas IT sedang melakukan backup data berkala.",
		},
		// 9. TKT-09 (-10 jam lalu) - Selesai (Pak Suhartono)
		{
			ticketNumber:   "TKT-09",
			sensorName:     "Deteksi Kebocoran Air",
			status:         model.TicketStatusSelesai,
			severity:       model.SeverityKritis,
			keterangan:     "Terdeteksi kebocoran air pada ruang server",
			timeOffset:     -10 * time.Hour,
			assignedTo:     suhartonoID,
			assignedToName: "SUHARTONO",
			assignedBy:     agungID,
			assignedByName: "Agung Sunaryo, S.Kom",
			notes:          "Cek talang air luar",
			feedback:       "Talang air sudah dibersihkan dari daun kering.",
		},
		// 10. TKT-10 (-6 jam lalu) - Selesai (Didit Purwanto)
		{
			ticketNumber:   "TKT-10",
			sensorName:     "Deteksi Asap",
			status:         model.TicketStatusSelesai,
			severity:       model.SeverityKritis,
			keterangan:     "Terdeteksi asap pada ruang server",
			timeOffset:     -6 * time.Hour,
			assignedTo:     diditID,
			assignedToName: "Didit Purwanto",
			assignedBy:     agungID,
			assignedByName: "Agung Sunaryo, S.Kom",
			notes:          "Periksa debu proyek",
			feedback:       "Sensor dikalibrasi ulang dari partikel debu halus.",
		},
		// 11. TKT-11 (-4 jam lalu) - Selesai (Pak Suhartono)
		{
			ticketNumber:   "TKT-11",
			sensorName:     "Pintu Ruang Server",
			status:         model.TicketStatusSelesai,
			severity:       model.SeverityKritis,
			keterangan:     "Pintu pada ruang server kebuka",
			timeOffset:     -4 * time.Hour,
			assignedTo:     suhartonoID,
			assignedToName: "SUHARTONO",
			assignedBy:     agungID,
			assignedByName: "Agung Sunaryo, S.Kom",
			notes:          "Pastikan pintu tertutup rapat",
			feedback:       "Pintu telah ditutup rapat dan magnet door lock terkunci.",
		},
		// 12. TKT-12 (-3 jam lalu) - Selesai (Didit Purwanto)
		{
			ticketNumber:   "TKT-12",
			sensorName:     "Suhu Ruang Server",
			status:         model.TicketStatusSelesai,
			severity:       model.SeverityKritis,
			keterangan:     "Suhu pada ruang server mencapai 28 °C",
			timeOffset:     -3 * time.Hour,
			assignedTo:     diditID,
			assignedToName: "Didit Purwanto",
			assignedBy:     agungID,
			assignedByName: "Agung Sunaryo, S.Kom",
			notes:          "Switchover AC",
			feedback:       "AC unit 2 aktif normal dan suhu turun ke 21 °C.",
		},
		// 13. TKT-13 (-2 jam lalu) - Aktif (Belum Ditugaskan / Tiket Baru)
		{
			ticketNumber: "TKT-13",
			sensorName:   "Kelembapan Ruang Server",
			status:       model.TicketStatusAktif,
			severity:     model.SeverityKritis,
			keterangan:   "Kelembapan pada ruang server mencapai 74 %",
			timeOffset:   -2 * time.Hour,
		},
		// 14. TKT-14 (-1 jam lalu) - Proses (Pak Suhartono - sudah ada feedback, siap ditinjau IT Support)
		{
			ticketNumber:   "TKT-14",
			sensorName:     "Suhu Ruang Server",
			status:         model.TicketStatusProses,
			severity:       model.SeverityKritis,
			keterangan:     "Suhu pada ruang server mencapai 30 °C",
			timeOffset:     -1 * time.Hour,
			assignedTo:     suhartonoID,
			assignedToName: "SUHARTONO",
			assignedBy:     agungID,
			assignedByName: "Agung Sunaryo, S.Kom",
			notes:          "Segera ditanganin ya mas, ada di ruang server...",
			feedback:       "Baik pakk, sudah dicek ac sempat mati, sekarang sudah nyala lagi dan suhu turun",
		},
		// 15. TKT-15 (-30 menit lalu) - Proses (Pak Suhartono - sedang dikerjakan, tombol '->', siap input feedback)
		{
			ticketNumber:   "TKT-15",
			sensorName:     "Deteksi Getaran",
			status:         model.TicketStatusProses,
			severity:       model.SeverityKritis,
			keterangan:     "Terdeteksi getaran pada ruang server",
			timeOffset:     -30 * time.Minute,
			assignedTo:     suhartonoID,
			assignedToName: "SUHARTONO",
			assignedBy:     agungID,
			assignedByName: "Agung Sunaryo, S.Kom",
			notes:          "Segera ditangani mas ada getaran di ruang server",
		},
		// 16. TKT-16 (-10 menit lalu) - Aktif (Pak Suhartono - baru ditugaskan, tombol 'Kerjakan')
		{
			ticketNumber:   "TKT-16",
			sensorName:     "Deteksi Gerakan",
			status:         model.TicketStatusAktif,
			severity:       model.SeverityKritis,
			keterangan:     "Terdeteksi gerakan pada ruang server",
			timeOffset:     -10 * time.Minute,
			assignedTo:     suhartonoID,
			assignedToName: "SUHARTONO",
			assignedBy:     agungID,
			assignedByName: "Agung Sunaryo, S.Kom",
			notes:          "Segera periksa ruang server ya mas Suhartono...",
		},
	}

	for _, sp := range specs {
		sensor, exists := sensorMap[sp.sensorName]
		var sensorID uuid.UUID
		if exists {
			sensorID = sensor.ID
		} else {
			sensorID = uuid.New()
		}

		tTime := now.Add(sp.timeOffset)

		// 1. Buat record telemetri pendukung
		telVal := 1.0
		if strings.Contains(sp.sensorName, "Suhu") {
			telVal = 28.5
		} else if strings.Contains(sp.sensorName, "Kelembapan") {
			telVal = 75.0
		}
		telemetry := model.SensorTelemetry{
			ID:          uuid.New(),
			SensorID:    sensorID,
			SensorValue: telVal,
			RecordedAt:  tTime,
		}
		if err := DB.Create(&telemetry).Error; err != nil {
			log.Printf("Seeder: Gagal membuat telemetri pendukung tiket: %v", err)
			continue
		}

		// 2. Buat alarm pendamping
		alarm := model.Alarm{
			ID:                uuid.New(),
			SensorID:          sensorID,
			SensorTelemetryID: telemetry.ID,
			AlarmLevel:        sp.severity,
			Message:           sp.keterangan,
			Status:            sp.status,
			TriggeredAt:       tTime,
		}
		switch sp.status {
		case model.TicketStatusSelesai:
			resTime := tTime.Add(20 * time.Minute)
			alarm.ResolvedAt = &resTime
		case model.TicketStatusProses:
			alarm.Status = model.AlarmStatusDiakui
		}
		if err := DB.Create(&alarm).Error; err != nil {
			log.Printf("Seeder: Gagal membuat alarm pendukung tiket: %v", err)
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

		switch sp.status {
		case model.TicketStatusProses:
			ht := tTime.Add(5 * time.Minute)
			handledTime = &ht
		case model.TicketStatusSelesai:
			ht := tTime.Add(5 * time.Minute)
			handledTime = &ht
			ct := tTime.Add(20 * time.Minute)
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
		DB.Create(&ticket)

		// 3. Catat riwayat linimasa sesuai tahapan
		// Titik 1: Tiket dibuat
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

		// Titik 2: Penugasan (jika sudah ditugaskan)
		if sp.assignedTo != nil {
			noteDesc := sp.notes
			if noteDesc == "" {
				noteDesc = fmt.Sprintf("Ditugaskan kepada %s", sp.assignedToName)
			}
			assignHist := model.HelpdeskTicketHistory{
				ID:          uuid.New(),
				TicketID:    ticket.ID,
				Action:      "Penugasan",
				Description: noteDesc,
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

		// Titik 3: Sedang dikerjakan (jika Proses atau Selesai)
		if sp.status == model.TicketStatusProses || sp.status == model.TicketStatusSelesai {
			workHist := model.HelpdeskTicketHistory{
				ID:          uuid.New(),
				TicketID:    ticket.ID,
				Action:      "Sedang dikerjakan",
				Description: "Insiden sedang ditangani",
				Status:      model.TicketStatusProses,
				ActorID:     sp.assignedTo,
				ActorName:   sp.assignedToName,
				PICID:       sp.assignedTo,
				PICName:     sp.assignedToName,
				CreatedAt:   tTime.Add(5 * time.Minute),
			}
			DB.Create(&workHist)
		}

		// Titik 4: Umpan balik (jika ada feedback)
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
				CreatedAt:   tTime.Add(10 * time.Minute),
			}
			DB.Create(&feedbackHist)
		}

		// Titik 5: Selesai (jika status Selesai, diselesaikan oleh IT Support/Super Admin)
		if sp.status == model.TicketStatusSelesai {
			resolveHist := model.HelpdeskTicketHistory{
				ID:          uuid.New(),
				TicketID:    ticket.ID,
				Action:      "Selesai",
				Description: "Tiket telah selesai ditangani",
				Status:      model.TicketStatusSelesai,
				ActorID:     sp.assignedBy,
				ActorName:   sp.assignedByName,
				PICID:       sp.assignedTo,
				PICName:     sp.assignedToName,
				CreatedAt:   tTime.Add(20 * time.Minute),
			}
			DB.Create(&resolveHist)
		}
	}

	fmt.Println("Seeder: 16 data tiket helpdesk berhasil disuntikkan (8 tiket khusus ditugaskan ke Pak SUHARTONO)!")
}

// SeedAuditLogs menyuntikkan 12 data audit log aktivitas login & logout (03 Nov 2026) sesuai mockup UI
func SeedAuditLogs() {
	var count int64
	DB.Model(&model.AuditLog{}).Count(&count)
	if count > 0 {
		return
	}

	loc, _ := time.LoadLocation("Asia/Jakarta")
	if loc == nil {
		loc = time.FixedZone("WIB", 7*3600)
	}

	// Cari user ID untuk relasi
	var rani, agung, haris, didit, andre, suhartono, gesti, wahab, ageng, ruli model.User
	DB.Where("nik = ?", "0518.02163").First(&rani)
	DB.Where("nik = ?", "0715.02124").First(&agung)
	DB.Where("nik = ?", "0523.02239").First(&haris)
	DB.Where("nik = ?", "0624.02246").First(&didit)
	DB.Where("nik = ?", "0309.02117").First(&andre)
	DB.Where("nik = ?", "0220.02202").First(&suhartono)
	DB.Where("nik = ?", "1024.00109").First(&gesti)
	DB.Where("nik = ?", "52.002.223").First(&wahab)
	DB.Where("nik = ?", "0816.02139").First(&ageng)
	DB.Where("nik = ?", "0915.01133").First(&ruli)

	makeTime := func(hour, min int) time.Time {
		return time.Date(2026, 11, 3, hour, min, 0, 0, loc)
	}

	timePtr := func(t time.Time) *time.Time {
		return &t
	}

	userPtr := func(u model.User) *uuid.UUID {
		if u.ID != uuid.Nil {
			return &u.ID
		}
		return nil
	}

	logs := []model.AuditLog{
		// 1. Rani Ekasari Pratiwi (15:00 - 15:07)
		{
			ID:        uuid.New(),
			UserID:    userPtr(rani),
			Name:      "Rani Ekasari Pratiwi",
			NIK:       "0518.02163",
			Role:      "IT Support",
			IPAddress: "192.168.1.15",
			LoginAt:   makeTime(15, 0),
			LogoutAt:  timePtr(makeTime(15, 7)),
		},
		// 2. Rani Ekasari Pratiwi (14:47 - 14:50)
		{
			ID:        uuid.New(),
			UserID:    userPtr(rani),
			Name:      "Rani Ekasari Pratiwi",
			NIK:       "0518.02163",
			Role:      "IT Support",
			IPAddress: "192.168.1.15",
			LoginAt:   makeTime(14, 47),
			LogoutAt:  timePtr(makeTime(14, 50)),
		},
		// 3. Agung Sunaryo (14:45 - 15:45)
		{
			ID:        uuid.New(),
			UserID:    userPtr(agung),
			Name:      "Agung Sunaryo",
			NIK:       "0715.02124",
			Role:      "Super Admin",
			IPAddress: "192.168.1.10",
			LoginAt:   makeTime(14, 45),
			LogoutAt:  timePtr(makeTime(15, 45)),
		},
		// 4. Haris Arifin (14:37 - 14:40)
		{
			ID:        uuid.New(),
			UserID:    userPtr(haris),
			Name:      "Haris Arifin",
			NIK:       "0523.02239",
			Role:      "IT Support",
			IPAddress: "192.168.1.16",
			LoginAt:   makeTime(14, 37),
			LogoutAt:  timePtr(makeTime(14, 40)),
		},
		// 5. Didit Purwanto (14:29 - 14:35)
		{
			ID:        uuid.New(),
			UserID:    userPtr(didit),
			Name:      "Didit Purwanto",
			NIK:       "0624.02246",
			Role:      "Engineering",
			IPAddress: "192.168.1.25",
			LoginAt:   makeTime(14, 29),
			LogoutAt:  timePtr(makeTime(14, 35)),
		},
		// 6. Andre Kartawidjaja (14:18 - 14:25)
		{
			ID:        uuid.New(),
			UserID:    userPtr(andre),
			Name:      "Andre Kartawidjaja",
			NIK:       "0309.02117",
			Role:      "Manajemen",
			IPAddress: "192.168.1.5",
			LoginAt:   makeTime(14, 18),
			LogoutAt:  timePtr(makeTime(14, 25)),
		},
		// 7. Suhartono (14:05 - 14:07)
		{
			ID:        uuid.New(),
			UserID:    userPtr(suhartono),
			Name:      "Suhartono",
			NIK:       "0220.02202",
			Role:      "Security",
			IPAddress: "192.168.1.30",
			LoginAt:   makeTime(14, 5),
			LogoutAt:  timePtr(makeTime(14, 7)),
		},
		// 8. Agung Sunaryo (07:00 - 12:00)
		{
			ID:        uuid.New(),
			UserID:    userPtr(agung),
			Name:      "Agung Sunaryo",
			NIK:       "0715.02124",
			Role:      "Super Admin",
			IPAddress: "192.168.1.10",
			LoginAt:   makeTime(7, 0),
			LogoutAt:  timePtr(makeTime(12, 0)),
		},
		// 9. Gesti Holila (06:55 - 07:10)
		{
			ID:        uuid.New(),
			UserID:    userPtr(gesti),
			Name:      "Gesti Holila",
			NIK:       "1024.00109",
			Role:      "Security",
			IPAddress: "192.168.1.31",
			LoginAt:   makeTime(6, 55),
			LogoutAt:  timePtr(makeTime(7, 10)),
		},
		// 10. Abdul Wahab (06:45 - 07:00)
		{
			ID:        uuid.New(),
			UserID:    userPtr(wahab),
			Name:      "Abdul Wahab",
			NIK:       "52.002.223",
			Role:      "Engineering",
			IPAddress: "192.168.1.26",
			LoginAt:   makeTime(6, 45),
			LogoutAt:  timePtr(makeTime(7, 0)),
		},
		// 11. Ageng Supriadi (06:30 - 06:45)
		{
			ID:        uuid.New(),
			UserID:    userPtr(ageng),
			Name:      "Ageng Supriadi",
			NIK:       "0816.02139",
			Role:      "Engineering",
			IPAddress: "192.168.1.27",
			LoginAt:   makeTime(6, 30),
			LogoutAt:  timePtr(makeTime(6, 45)),
		},
		// 12. dr. Fatkhur Ruli Malik Qilsi (06:00 - 06:30)
		{
			ID:        uuid.New(),
			UserID:    userPtr(ruli),
			Name:      "dr. Fatkhur Ruli Malik Qilsi",
			NIK:       "0915.01133",
			Role:      "Manajemen",
			IPAddress: "192.168.1.2",
			LoginAt:   makeTime(6, 0),
			LogoutAt:  timePtr(makeTime(6, 30)),
		},
	}

	for _, l := range logs {
		if err := DB.Create(&l).Error; err != nil {
			log.Printf("[AUDIT SEED ERROR] Gagal menyuntikkan audit log %s: %v", l.Name, err)
		}
	}

	fmt.Println("Seeder: 12 data audit log aktivitas pengguna berhasil disuntikkan!")
}
