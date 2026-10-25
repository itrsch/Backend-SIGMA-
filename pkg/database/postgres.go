package database

import (
	"fmt"
	"log"

	"os"
	"time"

	"server-room-auth/internal/config"
	"server-room-auth/internal/model"
	"server-room-auth/pkg/utils"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"github.com/google/uuid"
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

	fmt.Println("Koneksi database berhasil!")
}

func SeedSensors() {
	var count int64
	DB.Model(&model.Sensor{}).Count(&count)
	if count > 0 {
		return // Jika sudah ada data, jangan di-seed lagi
	}

	// 1. Buat 9 Sensor Sesuai Urutan Standar Resmi
	sensors := []model.Sensor{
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

	// 2. Konfigurasi Threshold (Ambang Batas) Terstandarisasi Title Case (Normal, Peringatan, Kritis, Darurat)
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
		// 5. Pintu Ruang Server (Tertutup = Normal, Terbuka >= 3 menit = Peringatan, >= 5 menit = Kritis)
		{ID: uuid.New(), SensorID: sensors[4].ID, MinThreshold: 0, MaxThreshold: 2, SeverityLevel: "Normal"},
		{ID: uuid.New(), SensorID: sensors[4].ID, MinThreshold: 3, MaxThreshold: 4, SeverityLevel: "Peringatan"},
		{ID: uuid.New(), SensorID: sensors[4].ID, MinThreshold: 5, MaxThreshold: 100, SeverityLevel: "Kritis"},
		// 6. Deteksi Gerakan (Durasi: Normal < 3s, Peringatan: 3 - 4s, Kritis: >= 5s)
		{ID: uuid.New(), SensorID: sensors[5].ID, MinThreshold: 0, MaxThreshold: 2, SeverityLevel: "Normal"},
		{ID: uuid.New(), SensorID: sensors[5].ID, MinThreshold: 3, MaxThreshold: 4, SeverityLevel: "Peringatan"},
		{ID: uuid.New(), SensorID: sensors[5].ID, MinThreshold: 5, MaxThreshold: 100, SeverityLevel: "Kritis"},
		// 7. Deteksi Getaran (Durasi: Normal < 3s, Peringatan: 3 - 4s, Kritis: >= 5s)
		{ID: uuid.New(), SensorID: sensors[6].ID, MinThreshold: 0, MaxThreshold: 2, SeverityLevel: "Normal"},
		{ID: uuid.New(), SensorID: sensors[6].ID, MinThreshold: 3, MaxThreshold: 4, SeverityLevel: "Peringatan"},
		{ID: uuid.New(), SensorID: sensors[6].ID, MinThreshold: 5, MaxThreshold: 100, SeverityLevel: "Kritis"},
		// 8. Deteksi Asap (Boolean: 0 = Normal, 1 = Darurat)
		{ID: uuid.New(), SensorID: sensors[7].ID, MinThreshold: 0, MaxThreshold: 0, SeverityLevel: "Darurat"},
		// 9. Deteksi Kebocoran Air (0 = Normal, 1 = Darurat)
		{ID: uuid.New(), SensorID: sensors[8].ID, MinThreshold: 0, MaxThreshold: 0, SeverityLevel: "Darurat"},
	}

	for i := range configs {
		DB.Create(&configs[i])
	}
	fmt.Println("Seeder: 9 Sensor IoT beserta Konfigurasinya berhasil disuntikkan!")

	// 3. Tambahkan Data Dummy Riwayat Sensor Realistis Sesuai 4 Aturan Emas Penyimpanan
	// - Aturan 1: Anomali (Peringatan/Kritis/Darurat) -> Disimpan langsung saat terdeteksi.
	// - Aturan 2: Kondisi Tetap Anomali -> Disimpan ulang setiap 1 menit.
	// - Aturan 3: Kondisi Pulih Normal -> Disimpan langsung 1 baris pemulihan.
	// - Aturan 4: Kondisi Tetap Normal -> Disimpan berkala setiap 4 jam.

	type DummyPoint struct {
		OffsetMinutes int
		Value         float64
		AlarmLevel    string // "Peringatan", "Kritis", "Darurat", atau "" untuk Normal
		AlarmMsg      string
	}

	baseTime := time.Date(2025, 5, 22, 8, 0, 0, 0, time.FixedZone("WIB", 7*3600))

	sensorScenarios := [][]DummyPoint{
		// 0. Suhu Ruang Server (SHU-01)
		{
			{0, 21.5, "", ""},       // 08:00 Normal
			{240, 21.8, "", ""},     // 12:00 Normal (4 jam)
			{480, 22.1, "", ""},     // 16:00 Normal (4 jam)
			{720, 21.7, "", ""},     // 20:00 Normal (4 jam)
			{960, 21.4, "", ""},     // 00:00 Normal (4 jam)
			{1200, 21.2, "", ""},    // 04:00 Normal (4 jam)
			{1440, 22.0, "", ""},    // 08:00 Normal (4 jam)
			{1575, 27.6, "Peringatan", "Suhu Ruang Server mencapai 27.6 °C"}, // 10:15 Anomali -> langsung simpan
			{1576, 27.9, "Peringatan", "Suhu Ruang Server mencapai 27.9 °C"}, // 10:16 Masih peringatan -> simpan 1 menit
			{1577, 28.3, "Peringatan", "Suhu Ruang Server mencapai 28.3 °C"}, // 10:17 Masih peringatan -> simpan 1 menit
			{1578, 30.5, "Kritis", "Suhu Ruang Server mencapai 30.5 °C"},          // 10:18 Naik ke Kritis -> langsung simpan
			{1579, 30.8, "Kritis", "Suhu Ruang Server mencapai 30.8 °C"},          // 10:19 Masih kritis -> simpan 1 menit
			{1585, 22.5, "", ""},    // 10:25 Pulih ke Normal -> langsung simpan pemulihan
			{1825, 21.9, "", ""},    // 14:25 Normal berlanjut -> simpan 4 jam kemudian
			{2065, 21.6, "", ""},    // 18:25 Normal (4 jam)
			{2305, 21.4, "", ""},    // 22:25 Normal (4 jam)
			{2545, 21.2, "", ""},    // 02:25 Normal (4 jam)
			{2785, 21.5, "", ""},    // 06:25 Normal (4 jam)
			{3025, 21.7, "", ""},    // 10:25 Normal (4 jam)
			{3265, 21.4, "", ""},    // 14:25 Normal (4 jam)
			{3505, 21.5, "", ""},    // 18:25 Normal (4 jam)
			{3745, 21.3, "", ""},    // 22:25 Normal (4 jam)
			{3985, 21.4, "", ""},    // 02:25 Normal (4 jam)
			{4225, 21.5, "", ""},    // 06:25 Normal (4 jam)
		},
		// 1. Suhu Rak Server (SHU-02)
		{
			{30, 23.2, "", ""},      // 08:30 Normal
			{270, 23.5, "", ""},     // 12:30 Normal (4 jam)
			{510, 23.6, "", ""},     // 16:30 Normal (4 jam)
			{750, 23.4, "", ""},     // 20:30 Normal (4 jam)
			{990, 23.1, "", ""},     // 00:30 Normal (4 jam)
			{1230, 23.3, "", ""},    // 04:30 Normal (4 jam)
			{1470, 23.5, "", ""},    // 08:30 Normal (4 jam)
			{1890, 27.8, "Peringatan", "Suhu Rak Server mencapai 27.8 °C"}, // 15:30 Anomali -> langsung simpan
			{1891, 28.1, "Peringatan", "Suhu Rak Server mencapai 28.1 °C"}, // 15:31 Masih peringatan -> 1 menit
			{1892, 28.4, "Peringatan", "Suhu Rak Server mencapai 28.4 °C"}, // 15:32 Masih peringatan -> 1 menit
			{1898, 23.4, "", ""},    // 15:38 Pulih ke Normal -> langsung simpan
			{2138, 23.3, "", ""},    // 19:38 Normal (4 jam)
			{2378, 23.5, "", ""},    // 23:38 Normal (4 jam)
			{2618, 23.2, "", ""},    // 03:38 Normal (4 jam)
			{2858, 23.4, "", ""},    // 07:38 Normal (4 jam)
			{3098, 23.6, "", ""},    // 11:38 Normal (4 jam)
			{3338, 23.3, "", ""},    // 15:38 Normal (4 jam)
			{3578, 23.2, "", ""},    // 19:38 Normal (4 jam)
			{3818, 23.5, "", ""},    // 23:38 Normal (4 jam)
			{4058, 23.3, "", ""},    // 03:38 Normal (4 jam)
			{4298, 23.4, "", ""},    // 07:38 Normal (4 jam)
			{4538, 23.5, "", ""},    // 11:38 Normal (4 jam)
			{4778, 23.3, "", ""},    // 15:38 Normal (4 jam)
			{5018, 23.4, "", ""},    // 19:38 Normal (4 jam)
		},
		// 2. Kelembapan Ruang Server (HUM-01)
		{
			{0, 52.0, "", ""},       // 08:00 Normal
			{240, 51.5, "", ""},     // 12:00 Normal (4 jam)
			{480, 53.0, "", ""},     // 16:00 Normal (4 jam)
			{720, 52.4, "", ""},     // 20:00 Normal (4 jam)
			{960, 51.8, "", ""},     // 00:00 Normal (4 jam)
			{1200, 52.2, "", ""},    // 04:00 Normal (4 jam)
			{1440, 52.5, "", ""},    // 08:00 Normal (4 jam)
			{1630, 63.5, "Peringatan", "Kelembapan Ruang Server mencapai 63.5 %"}, // 11:10 Anomali -> langsung simpan
			{1631, 64.2, "Peringatan", "Kelembapan Ruang Server mencapai 64.2 %"}, // 11:11 Masih peringatan -> 1 menit
			{1632, 72.5, "Kritis", "Kelembapan Ruang Server mencapai 72.5 %"},          // 11:12 Naik ke Kritis -> langsung simpan
			{1633, 73.0, "Kritis", "Kelembapan Ruang Server mencapai 73.0 %"},          // 11:13 Masih kritis -> 1 menit
			{1640, 53.2, "", ""},    // 11:20 Pulih ke Normal -> langsung simpan
			{1880, 52.1, "", ""},    // 15:20 Normal (4 jam)
			{2120, 51.9, "", ""},    // 19:20 Normal (4 jam)
			{2360, 52.3, "", ""},    // 23:20 Normal (4 jam)
			{2600, 52.0, "", ""},    // 03:20 Normal (4 jam)
			{2840, 51.7, "", ""},    // 07:20 Normal (4 jam)
			{3080, 52.5, "", ""},    // 11:20 Normal (4 jam)
			{3320, 52.1, "", ""},    // 15:20 Normal (4 jam)
			{3560, 51.8, "", ""},    // 19:20 Normal (4 jam)
			{3800, 52.4, "", ""},    // 23:20 Normal (4 jam)
			{4040, 52.0, "", ""},    // 03:20 Normal (4 jam)
			{4280, 51.6, "", ""},    // 07:20 Normal (4 jam)
			{4520, 52.2, "", ""},    // 11:20 Normal (4 jam)
		},
		// 3. Kelembapan Rak Server (HUM-02)
		{
			{15, 49.5, "", ""},      // 08:15 Normal
			{255, 50.0, "", ""},     // 12:15 Normal (4 jam)
			{495, 48.8, "", ""},     // 16:15 Normal (4 jam)
			{735, 50.2, "", ""},     // 20:15 Normal (4 jam)
			{975, 49.7, "", ""},     // 00:15 Normal (4 jam)
			{1215, 49.2, "", ""},    // 04:15 Normal (4 jam)
			{1455, 50.5, "", ""},    // 08:15 Normal (4 jam)
			{1925, 36.5, "Peringatan", "Kelembapan Rak Server turun ke 36.5 %"}, // 16:05 Anomali -> langsung simpan
			{1926, 35.8, "Peringatan", "Kelembapan Rak Server turun ke 35.8 %"}, // 16:06 Masih peringatan -> 1 menit
			{1935, 49.0, "", ""},    // 16:15 Pulih ke Normal -> langsung simpan
			{2175, 49.8, "", ""},    // 20:15 Normal (4 jam)
			{2415, 49.3, "", ""},    // 00:15 Normal (4 jam)
			{2655, 50.1, "", ""},    // 04:15 Normal (4 jam)
			{2895, 49.6, "", ""},    // 08:15 Normal (4 jam)
			{3135, 49.0, "", ""},    // 12:15 Normal (4 jam)
			{3375, 50.2, "", ""},    // 16:15 Normal (4 jam)
			{3615, 49.7, "", ""},    // 20:15 Normal (4 jam)
			{3855, 49.1, "", ""},    // 00:15 Normal (4 jam)
			{4095, 50.0, "", ""},    // 04:15 Normal (4 jam)
			{4335, 49.5, "", ""},    // 08:15 Normal (4 jam)
			{4575, 49.2, "", ""},    // 12:15 Normal (4 jam)
			{4815, 49.8, "", ""},    // 16:15 Normal (4 jam)
			{5055, 50.1, "", ""},    // 20:15 Normal (4 jam)
			{5295, 49.4, "", ""},    // 00:15 Normal (4 jam)
		},
		// 4. Pintu Ruang Server (DOOR-01)
		{
			{0, 0.0, "", ""},
			{240, 0.0, "", ""},
			{480, 0.0, "", ""},
			{720, 0.0, "", ""},
			{960, 0.0, "", ""},
			{1200, 0.0, "", ""},
			{1440, 0.0, "", ""},
			{1530, 3.0, "Peringatan", "Pintu Ruang Server terbuka lebih dari 3 menit"}, // 09:30 Peringatan -> langsung simpan
			{1531, 4.0, "Peringatan", "Pintu Ruang Server terbuka lebih dari 4 menit"}, // 09:31 Masih peringatan -> 1 menit
			{1532, 5.0, "Kritis", "Pintu Ruang Server terbuka melebihi batas kritis 5 menit"}, // 09:32 Naik ke Kritis -> langsung simpan
			{1533, 6.0, "Kritis", "Pintu Ruang Server terbuka melebihi batas kritis 5 menit"}, // 09:33 Masih kritis -> 1 menit
			{1538, 0.0, "", ""}, // 09:38 Pintu ditutup kembali -> langsung simpan pemulihan
			{1778, 0.0, "", ""}, // 13:38 Normal (4 jam)
			{2018, 0.0, "", ""},
			{2258, 0.0, "", ""},
			{2498, 0.0, "", ""},
			{2738, 0.0, "", ""},
			{2978, 0.0, "", ""},
			{3218, 0.0, "", ""},
			{3458, 0.0, "", ""},
			{3698, 0.0, "", ""},
			{3938, 0.0, "", ""},
			{4178, 0.0, "", ""},
			{4418, 0.0, "", ""},
		},
		// 5. Deteksi Gerakan (MOV-01)
		{
			{0, 0.0, "", ""},
			{240, 0.0, "", ""},
			{480, 0.0, "", ""},
			{720, 0.0, "", ""},
			{960, 0.0, "", ""},
			{1200, 0.0, "", ""},
			{1440, 0.0, "", ""},
			{2290, 3.0, "Peringatan", "Deteksi Gerakan: Terdeteksi pergerakan di luar jadwal kerja"}, // 22:10 Peringatan -> langsung simpan
			{2291, 3.0, "Peringatan", "Deteksi Gerakan: Terdeteksi pergerakan di luar jadwal kerja"}, // 22:11 Masih peringatan -> 1 menit
			{2292, 5.0, "Kritis", "Deteksi Gerakan: Pergerakan mencurigakan terus terdeteksi > 5 detik!"}, // 22:12 Naik ke Kritis -> langsung simpan
			{2293, 5.0, "Kritis", "Deteksi Gerakan: Pergerakan mencurigakan terus terdeteksi > 5 detik!"}, // 22:13 Masih kritis -> 1 menit
			{2300, 0.0, "", ""}, // 22:20 Ruangan tenang kembali -> langsung simpan pemulihan
			{2540, 0.0, "", ""}, // 02:20 Normal (4 jam)
			{2780, 0.0, "", ""},
			{3020, 0.0, "", ""},
			{3260, 0.0, "", ""},
			{3500, 0.0, "", ""},
			{3740, 0.0, "", ""},
			{3980, 0.0, "", ""},
			{4220, 0.0, "", ""},
			{4460, 0.0, "", ""},
			{4700, 0.0, "", ""},
			{4940, 0.0, "", ""},
			{5180, 0.0, "", ""},
		},
		// 6. Deteksi Getaran (VBR-01)
		{
			{0, 0.0, "", ""},
			{240, 0.0, "", ""},
			{480, 0.0, "", ""},
			{720, 0.0, "", ""},
			{960, 0.0, "", ""},
			{1200, 0.0, "", ""},
			{1440, 0.0, "", ""},
			{1815, 3.0, "Peringatan", "Deteksi Getaran: Terdeteksi getaran abnormal berdurasi 3 detik"}, // 14:15 Peringatan -> langsung simpan
			{1816, 3.0, "Peringatan", "Deteksi Getaran: Terdeteksi getaran abnormal berdurasi 3 detik"}, // 14:16 Masih peringatan -> 1 menit
			{1822, 0.0, "", ""}, // 14:22 Getaran reda -> langsung simpan pemulihan
			{2062, 0.0, "", ""}, // 18:22 Normal (4 jam)
			{2302, 0.0, "", ""},
			{2542, 0.0, "", ""},
			{2782, 0.0, "", ""},
			{3022, 0.0, "", ""},
			{3262, 0.0, "", ""},
			{3502, 0.0, "", ""},
			{3742, 0.0, "", ""},
			{3982, 0.0, "", ""},
			{4222, 0.0, "", ""},
			{4462, 0.0, "", ""},
			{4702, 0.0, "", ""},
			{4942, 0.0, "", ""},
			{5182, 0.0, "", ""},
		},
		// 7. Deteksi Asap (SMK-01)
		{
			{0, 0.0, "", ""},
			{240, 0.0, "", ""},
			{480, 0.0, "", ""},
			{720, 0.0, "", ""},
			{960, 0.0, "", ""},
			{1200, 0.0, "", ""},
			{1440, 0.0, "", ""},
			{1780, 1.0, "Darurat", "Deteksi Asap: Indikasi asap terdeteksi di ruang server!"}, // 13:40 Darurat -> langsung simpan
			{1781, 1.0, "Darurat", "Deteksi Asap: Indikasi asap terdeteksi di ruang server!"}, // 13:41 Masih darurat -> 1 menit
			{1782, 1.0, "Darurat", "Deteksi Asap: Indikasi asap terdeteksi di ruang server!"}, // 13:42 Masih darurat -> 1 menit
			{1788, 0.0, "", ""}, // 13:48 Asap reda -> langsung simpan pemulihan
			{2028, 0.0, "", ""}, // 17:48 Normal (4 jam)
			{2268, 0.0, "", ""},
			{2508, 0.0, "", ""},
			{2748, 0.0, "", ""},
			{2988, 0.0, "", ""},
			{3228, 0.0, "", ""},
			{3468, 0.0, "", ""},
			{3708, 0.0, "", ""},
			{3948, 0.0, "", ""},
			{4188, 0.0, "", ""},
			{4428, 0.0, "", ""},
			{4668, 0.0, "", ""},
			{4908, 0.0, "", ""},
		},
		// 8. Deteksi Kebocoran Air (LEAK-01)
		{
			{0, 0.0, "", ""},
			{240, 0.0, "", ""},
			{480, 0.0, "", ""},
			{720, 0.0, "", ""},
			{960, 0.0, "", ""},
			{1200, 0.0, "", ""},
			{1425, 1.0, "Darurat", "Deteksi Kebocoran Air: Terdeteksi genangan air di lantai!"}, // 07:45 Darurat -> langsung simpan
			{1426, 1.0, "Darurat", "Deteksi Kebocoran Air: Terdeteksi genangan air di lantai!"}, // 07:46 Masih darurat -> 1 menit
			{1435, 0.0, "", ""}, // 07:55 Area dikeringkan -> langsung simpan pemulihan
			{1675, 0.0, "", ""}, // 11:55 Normal (4 jam)
			{1915, 0.0, "", ""},
			{2155, 0.0, "", ""},
			{2395, 0.0, "", ""},
			{2635, 0.0, "", ""},
			{2875, 0.0, "", ""},
			{3115, 0.0, "", ""},
			{3355, 0.0, "", ""},
			{3595, 0.0, "", ""},
			{3835, 0.0, "", ""},
			{4075, 0.0, "", ""},
			{4315, 0.0, "", ""},
			{4555, 0.0, "", ""},
			{4795, 0.0, "", ""},
			{5035, 0.0, "", ""},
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
			t := baseTime.Add(time.Duration(pt.OffsetMinutes) * time.Minute)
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
				resolvedTime := t.Add(10 * time.Minute)
				alarm := model.Alarm{
					ID:                uuid.New(),
					SensorID:          sID,
					SensorTelemetryID: telID,
					AlarmLevel:        pt.AlarmLevel,
					Message:           pt.AlarmMsg,
					Status:            "Selesai",
					TriggeredAt:       t,
					ResolvedAt:        &resolvedTime,
				}
				DB.Create(&alarm)
				totalAlarms++
			}
		}
	}

	fmt.Printf("Seeder: Berhasil menambahkan %d baris telemetri dan %d alarm dummy sesuai 4 Aturan Emas!\n", totalTelemetries, totalAlarms)
}

func SeedUsers() {
	var count int64
	DB.Model(&model.User{}).Count(&count)
	if count > 0 {
		return // Jika sudah ada data, jangan di-seed lagi
	}

	passDefault, _ := utils.HashPassword("rsch123")
	passGuest, _ := utils.HashPassword("guest123")

	users := []model.User{
		{ID: uuid.New(), NIK: "0421.00005", Nama: "ARIFIN EFENDI", Jabatan: "Security", Unit: "Security", NoHP: "081233109975", Role: "Security", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0621.00016", Nama: "RAHMAT RIYANTO", Jabatan: "Security", Unit: "Security", NoHP: "082139599950", Role: "Security", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0621.00015", Nama: "MOCHAMAD RONI", Jabatan: "Security", Unit: "Security", NoHP: "085311048313", Role: "Security", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0220.02202", Nama: "SUHARTONO", Jabatan: "Koordinator-Security", Unit: "Security", NoHP: "085784536927", Role: "Security", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0222.00055", Nama: "MOCH. JAILANI", Jabatan: "Security", Unit: "Security", NoHP: "081238904343", Role: "Security", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0222.00052", Nama: "HADI WIJAYA", Jabatan: "Security", Unit: "Security", NoHP: "082336726008", Role: "Security", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0422.00067", Nama: "BELLA KURNIA CRISTA", Jabatan: "Security", Unit: "Security", NoHP: "085943441801", Role: "Security", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0224.00096", Nama: "RISKI ADI PUTRA", Jabatan: "Security", Unit: "Security", NoHP: "081252532093", Role: "Security", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "1024.00109", Nama: "GESTI HOLILA", Jabatan: "Security", Unit: "Security", NoHP: "089530367474", Role: "Security", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0125.00113", Nama: "Edo Candra Putra", Jabatan: "Security", Unit: "Security", NoHP: "0", Role: "Security", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0518.02163", Nama: "Rani Ekasari Pratiwi, Amd.", Jabatan: "IT Support", Unit: "IT", NoHP: "082234514825", Role: "IT Support", PasswordHash: passDefault, IDTelegram: "@ekasari_pratiwi"},
		{ID: uuid.New(), NIK: "0715.02124", Nama: "Agung Sunaryo, S.Kom", Jabatan: "Penanggung Jawab Informasi dan Teknologi", Unit: "IT", NoHP: "08990523963", Role: "Super Admin", PasswordHash: passDefault, IDTelegram: "@Wicwiky"},
		{ID: uuid.New(), NIK: "0432.00000", Nama: "Nabiel", Jabatan: "Penanggung Jawab Informasi dan Teknologi", Unit: "IT", NoHP: "081335531338", Role: "Super Admin", PasswordHash: passDefault, IDTelegram: "5398922591"},
		{ID: uuid.New(), NIK: "0523.02239", Nama: "Haris Arifin, S.Kom", Jabatan: "IT Support", Unit: "IT", NoHP: "082338833248", Role: "IT Support", PasswordHash: passDefault, IDTelegram: "@harisrscitrahusada"},
		{ID: uuid.New(), NIK: "0624.02246", Nama: "Didit Purwanto", Jabatan: "Umum RT", Unit: "Umum RT", NoHP: "082142846778", Role: "Engineering", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0416.02134", Nama: "Ali Ridho Arifi", Jabatan: "Umum RT-IPSRS", Unit: "IPSRS", NoHP: "082132222123", Role: "Engineering", PasswordHash: passDefault, IDTelegram: "@Ridhoarifi"},
		{ID: uuid.New(), NIK: "0220.02199", Nama: "M. Imron", Jabatan: "Umum RT-IPSRS", Unit: "IPSRS", NoHP: "08971543954", Role: "Engineering", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0120.02213", Nama: "Angga Prahanian Syah", Jabatan: "Umum RT-IPSRS", Unit: "IPSRS", NoHP: "082131539520", Role: "Engineering", PasswordHash: passDefault, IDTelegram: "@Anggaprahaniansyah"},
		{ID: uuid.New(), NIK: "52.002.223", Nama: "Abdul Wahab", Jabatan: "Umum RT-IPSRS", Unit: "IPSRS", NoHP: "085233151284", Role: "Engineering", PasswordHash: passDefault, IDTelegram: "@Bangwahab"},
		{ID: uuid.New(), NIK: "0816.02139", Nama: "Ageng Supriadi", Jabatan: "Ka. Unit-Umum RT", Unit: "Umum RT", NoHP: "085233796252", Role: "Engineering", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0325.02251", Nama: "Dimas Adi Firmansyah", Jabatan: "Umum RT-IPSRS", Unit: "IPSRS", NoHP: "081276805711", Role: "Engineering", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0915.01133", Nama: "dr. Fatkhur Ruli Malik Qilsi", Jabatan: "Direktur", Unit: "Direksi", NoHP: "081326992108", Role: "Manajemen", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0309.02117", Nama: "Andre Kartawidjaja, B.Sc", Jabatan: "Ka. Umum dan Keuangan", Unit: "Direksi", NoHP: "081230351153", Role: "Manajemen", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0317.01158", Nama: "dr. Dhea Anyssa Rachmati", Jabatan: "Ka. Bidang Yanmed", Unit: "Pelayanan Medik", NoHP: "082244996959", Role: "Manajemen", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "102.402.322", Nama: "dr. Andritta Febriana, Sp.MK", Jabatan: "Ka. Bidang Jangmed", Unit: "Penunjang Medik", NoHP: "081332019999", Role: "Manajemen", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "guest", Nama: "Guest", Jabatan: "-", Unit: "-", NoHP: "-", Role: "Guest", PasswordHash: passGuest, IDTelegram: ""},
	}

	for _, user := range users {
		DB.Create(&user)
	}

	fmt.Println("Seeder: 26 akun berhasil disuntikkan ke database (25 staf + 1 akun Guest)!")
}
