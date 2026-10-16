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
	// 1. Migrasi otomatis: Update nama sensor jika database sebelumnya menggunakan nama lama
	DB.Model(&model.Sensor{}).Where("sensor_name = ?", "Suhu Ruangan 1").Update("sensor_name", "Suhu Ruang Server")
	DB.Model(&model.Sensor{}).Where("sensor_name = ?", "Suhu Ruangan 2").Update("sensor_name", "Suhu Rak Server")
	DB.Model(&model.Sensor{}).Where("sensor_name = ?", "Kelembapan Ruangan 1").Update("sensor_name", "Kelembapan Ruang Server")
	DB.Model(&model.Sensor{}).Where("sensor_name = ?", "Kelembapan Ruangan 2").Update("sensor_name", "Kelembapan Rak Server")

	var count int64
	DB.Model(&model.Sensor{}).Count(&count)
	if count > 0 {
		return // Jika sudah ada data, jangan di-seed lagi
	}

	// Buat 9 Sensor
	sensors := []model.Sensor{
		{ID: uuid.New(), SensorName: "Suhu Ruang Server", SensorType: "TEMPERATURE", Unit: "°C"},
		{ID: uuid.New(), SensorName: "Suhu Rak Server", SensorType: "TEMPERATURE", Unit: "°C"},
		{ID: uuid.New(), SensorName: "Kelembapan Ruang Server", SensorType: "HUMIDITY", Unit: "%"},
		{ID: uuid.New(), SensorName: "Kelembapan Rak Server", SensorType: "HUMIDITY", Unit: "%"},
		{ID: uuid.New(), SensorName: "Deteksi Asap", SensorType: "SMOKE", Unit: "Boolean"},
		{ID: uuid.New(), SensorName: "Keamanan Pintu", SensorType: "DOOR", Unit: "Boolean"},
		{ID: uuid.New(), SensorName: "Sensor Getaran", SensorType: "VIBRATION", Unit: "Boolean"},
		{ID: uuid.New(), SensorName: "Kebocoran Air", SensorType: "WATER_LEAK", Unit: "Boolean"},
		{ID: uuid.New(), SensorName: "Sensor Gerakan", SensorType: "MOTION", Unit: "Boolean"},
	}

	for i := range sensors {
		DB.Create(&sensors[i])
	}

	// Konfigurasi Threshold (Ambang Batas)
	configs := []model.SensorConfiguration{
		// 1. Suhu Ruang Server
		{ID: uuid.New(), SensorID: sensors[0].ID, MinThreshold: 0, MaxThreshold: 26, SeverityLevel: "NORMAL"},   // Normal: <= 26 °C
		{ID: uuid.New(), SensorID: sensors[0].ID, MinThreshold: 27, MaxThreshold: 29, SeverityLevel: "WARNING"}, // Peringatan: 27 - 29 °C
		{ID: uuid.New(), SensorID: sensors[0].ID, MinThreshold: 30, MaxThreshold: 100, SeverityLevel: "CRITICAL"},// Kritis: >= 30 °C
		// 2. Suhu Rak Server
		{ID: uuid.New(), SensorID: sensors[1].ID, MinThreshold: 0, MaxThreshold: 26, SeverityLevel: "NORMAL"},   // Normal: <= 26 °C
		{ID: uuid.New(), SensorID: sensors[1].ID, MinThreshold: 27, MaxThreshold: 29, SeverityLevel: "WARNING"}, // Peringatan: 27 - 29 °C
		{ID: uuid.New(), SensorID: sensors[1].ID, MinThreshold: 30, MaxThreshold: 100, SeverityLevel: "CRITICAL"},// Kritis: >= 30 °C
		// 3. Kelembapan Ruang Server
		{ID: uuid.New(), SensorID: sensors[2].ID, MinThreshold: 0, MaxThreshold: 29, SeverityLevel: "CRITICAL"},  // Kritis Bawah: <= 29 %RH
		{ID: uuid.New(), SensorID: sensors[2].ID, MinThreshold: 30, MaxThreshold: 39, SeverityLevel: "WARNING"}, // Peringatan Bawah: 30 - 39 %RH
		{ID: uuid.New(), SensorID: sensors[2].ID, MinThreshold: 40, MaxThreshold: 60, SeverityLevel: "NORMAL"},  // Normal: 40 - 60 %RH
		{ID: uuid.New(), SensorID: sensors[2].ID, MinThreshold: 61, MaxThreshold: 70, SeverityLevel: "WARNING"}, // Peringatan Atas: 61 - 70 %RH
		{ID: uuid.New(), SensorID: sensors[2].ID, MinThreshold: 71, MaxThreshold: 100, SeverityLevel: "CRITICAL"},// Kritis Atas: >= 71 %RH
		// 4. Kelembapan Rak Server
		{ID: uuid.New(), SensorID: sensors[3].ID, MinThreshold: 0, MaxThreshold: 29, SeverityLevel: "CRITICAL"},  // Kritis Bawah: <= 29 %RH
		{ID: uuid.New(), SensorID: sensors[3].ID, MinThreshold: 30, MaxThreshold: 39, SeverityLevel: "WARNING"}, // Peringatan Bawah: 30 - 39 %RH
		{ID: uuid.New(), SensorID: sensors[3].ID, MinThreshold: 40, MaxThreshold: 60, SeverityLevel: "NORMAL"},  // Normal: 40 - 60 %RH
		{ID: uuid.New(), SensorID: sensors[3].ID, MinThreshold: 61, MaxThreshold: 70, SeverityLevel: "WARNING"}, // Peringatan Atas: 61 - 70 %RH
		{ID: uuid.New(), SensorID: sensors[3].ID, MinThreshold: 71, MaxThreshold: 100, SeverityLevel: "CRITICAL"},// Kritis Atas: >= 71 %RH
		// 5. Deteksi Asap (Boolean: 0 = Normal, 1 = Ada Asap / Emergency)
		{ID: uuid.New(), SensorID: sensors[4].ID, MinThreshold: 0, MaxThreshold: 0, SeverityLevel: "EMERGENCY"},
		// 6. Keamanan Pintu (0 = Normal/Tertutup, 1 = Pintu Terbuka)
		{ID: uuid.New(), SensorID: sensors[5].ID, MinThreshold: 0, MaxThreshold: 0, SeverityLevel: "WARNING"},
		// 7. Sensor Getaran (Unit: Boolean, ambang durasi: Normal <= 2s, Warning 3-4s, Critical >= 5s)
		{ID: uuid.New(), SensorID: sensors[6].ID, MinThreshold: 0, MaxThreshold: 2, SeverityLevel: "NORMAL"},
		{ID: uuid.New(), SensorID: sensors[6].ID, MinThreshold: 3, MaxThreshold: 4, SeverityLevel: "WARNING"},
		{ID: uuid.New(), SensorID: sensors[6].ID, MinThreshold: 5, MaxThreshold: 100, SeverityLevel: "CRITICAL"},
		// 8. Kebocoran Air (0 = Normal, 1 = Bocor)
		{ID: uuid.New(), SensorID: sensors[7].ID, MinThreshold: 0, MaxThreshold: 0, SeverityLevel: "CRITICAL"},
		// 9. Sensor Gerakan (Unit: Boolean, ambang durasi: Normal <= 2s, Warning 3-4s, Critical >= 5s)
		{ID: uuid.New(), SensorID: sensors[8].ID, MinThreshold: 0, MaxThreshold: 2, SeverityLevel: "NORMAL"},
		{ID: uuid.New(), SensorID: sensors[8].ID, MinThreshold: 3, MaxThreshold: 4, SeverityLevel: "WARNING"},
		{ID: uuid.New(), SensorID: sensors[8].ID, MinThreshold: 5, MaxThreshold: 100, SeverityLevel: "CRITICAL"},
	}

	for i := range configs {
		DB.Create(&configs[i])
	}

	fmt.Println("Seeder: 9 Sensor IoT beserta Konfigurasinya berhasil disuntikkan!")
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
		{ID: uuid.New(), NIK: "0421.00005", Nama: "ARIFIN EFENDI", Jabatan: "Security", Unit: "Security", TipePegawai: "internal", NoHP: "081233109975", Role: "Security", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0621.00016", Nama: "RAHMAT RIYANTO", Jabatan: "Security", Unit: "Security", TipePegawai: "external", NoHP: "082139599950", Role: "Security", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0621.00015", Nama: "MOCHAMAD RONI", Jabatan: "Security", Unit: "Security", TipePegawai: "external", NoHP: "085311048313", Role: "Security", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0220.02202", Nama: "SUHARTONO", Jabatan: "Koordinator-Security", Unit: "Security", TipePegawai: "external", NoHP: "085784536927", Role: "Security", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0222.00055", Nama: "MOCH. JAILANI", Jabatan: "Security", Unit: "Security", TipePegawai: "external", NoHP: "081238904343", Role: "Security", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0222.00052", Nama: "HADI WIJAYA", Jabatan: "Security", Unit: "Security", TipePegawai: "external", NoHP: "082336726008", Role: "Security", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0422.00067", Nama: "BELLA KURNIA CRISTA", Jabatan: "Security", Unit: "Security", TipePegawai: "external", NoHP: "085943441801", Role: "Security", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0224.00096", Nama: "RISKI ADI PUTRA", Jabatan: "Security", Unit: "Security", TipePegawai: "internal", NoHP: "081252532093", Role: "Security", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "1024.00109", Nama: "GESTI HOLILA", Jabatan: "Security", Unit: "Security", TipePegawai: "external", NoHP: "089530367474", Role: "Security", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0125.00113", Nama: "Edo Candra Putra", Jabatan: "Security", Unit: "Security", TipePegawai: "external", NoHP: "0", Role: "Security", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0518.02163", Nama: "Rani Ekasari Pratiwi, Amd.", Jabatan: "IT Support", Unit: "IT", TipePegawai: "internal", NoHP: "082234514825", Role: "IT Support", PasswordHash: passDefault, IDTelegram: "@ekasari_pratiwi"},
		{ID: uuid.New(), NIK: "0715.02124", Nama: "Agung Sunaryo, S.Kom", Jabatan: "Penanggung Jawab Informasi dan Teknologi", Unit: "IT", TipePegawai: "internal", NoHP: "08990523963", Role: "Super Admin", PasswordHash: passDefault, IDTelegram: "@Wicwiky"},
		{ID: uuid.New(), NIK: "0432.00000", Nama: "Nabiel", Jabatan: "Penanggung Jawab Informasi dan Teknologi", Unit: "IT", TipePegawai: "internal", NoHP: "081335531338", Role: "Super Admin", PasswordHash: passDefault, IDTelegram: "5398922591"},
		{ID: uuid.New(), NIK: "0523.02239", Nama: "Haris Arifin, S.Kom", Jabatan: "IT Support", Unit: "IT", TipePegawai: "internal", NoHP: "082338833248", Role: "IT Support", PasswordHash: passDefault, IDTelegram: "@harisrscitrahusada"},
		{ID: uuid.New(), NIK: "0624.02246", Nama: "Didit Purwanto", Jabatan: "Umum RT", Unit: "Umum RT", TipePegawai: "internal", NoHP: "082142846778", Role: "Engineering", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0416.02134", Nama: "Ali Ridho Arifi", Jabatan: "Umum RT-IPSRS", Unit: "IPSRS", TipePegawai: "internal", NoHP: "082132222123", Role: "Engineering", PasswordHash: passDefault, IDTelegram: "@Ridhoarifi"},
		{ID: uuid.New(), NIK: "0220.02199", Nama: "M. Imron", Jabatan: "Umum RT-IPSRS", Unit: "IPSRS", TipePegawai: "internal", NoHP: "08971543954", Role: "Engineering", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0120.02213", Nama: "Angga Prahanian Syah", Jabatan: "Umum RT-IPSRS", Unit: "IPSRS", TipePegawai: "internal", NoHP: "082131539520", Role: "Engineering", PasswordHash: passDefault, IDTelegram: "@Anggaprahaniansyah"},
		{ID: uuid.New(), NIK: "52.002.223", Nama: "Abdul Wahab", Jabatan: "Umum RT-IPSRS", Unit: "IPSRS", TipePegawai: "internal", NoHP: "085233151284", Role: "Engineering", PasswordHash: passDefault, IDTelegram: "@Bangwahab"},
		{ID: uuid.New(), NIK: "0816.02139", Nama: "Ageng Supriadi", Jabatan: "Ka. Unit-Umum RT", Unit: "Umum RT", TipePegawai: "internal", NoHP: "085233796252", Role: "Engineering", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0325.02251", Nama: "Dimas Adi Firmansyah", Jabatan: "Umum RT-IPSRS", Unit: "IPSRS", TipePegawai: "internal", NoHP: "081276805711", Role: "Engineering", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0915.01133", Nama: "dr. Fatkhur Ruli Malik Qilsi", Jabatan: "Direktur", Unit: "Direksi", TipePegawai: "internal", NoHP: "081326992108", Role: "Manajemen", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0309.02117", Nama: "Andre Kartawidjaja, B.Sc", Jabatan: "Ka. Umum dan Keuangan", Unit: "Direksi", TipePegawai: "internal", NoHP: "081230351153", Role: "Manajemen", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "0317.01158", Nama: "dr. Dhea Anyssa Rachmati", Jabatan: "Ka. Bidang Yanmed", Unit: "Pelayanan Medik", TipePegawai: "internal", NoHP: "082244996959", Role: "Manajemen", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "102.402.322", Nama: "dr. Andritta Febriana, Sp.MK", Jabatan: "Ka. Bidang Jangmed", Unit: "Penunjang Medik", TipePegawai: "internal", NoHP: "081332019999", Role: "Manajemen", PasswordHash: passDefault, IDTelegram: ""},
		{ID: uuid.New(), NIK: "guest", Nama: "Guest", Jabatan: "-", Unit: "-", TipePegawai: "-", NoHP: "-", Role: "Guest", PasswordHash: passGuest, IDTelegram: ""},
	}

	for _, user := range users {
		DB.Create(&user)
	}

	fmt.Println("Seeder: 26 akun berhasil disuntikkan ke database (25 staf + 1 akun Guest)!")
}
