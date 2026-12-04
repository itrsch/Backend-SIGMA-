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

	// Konfigurasi connection pool PostgreSQL agar aman menangani ratusan request paralel tanpa 'too many clients'
	if sqlDB, err := DB.DB(); err == nil {
		sqlDB.SetMaxOpenConns(40)
		sqlDB.SetMaxIdleConns(15)
		sqlDB.SetConnMaxLifetime(30 * time.Minute)
		sqlDB.SetConnMaxIdleTime(5 * time.Minute)
	}

	// Bersihkan kolom dan tabel legacy yang sudah tidak digunakan
	DB.Exec("ALTER TABLE IF EXISTS audit_logs DROP COLUMN IF EXISTS activity")
	DB.Exec("ALTER TABLE IF EXISTS audit_logs DROP COLUMN IF EXISTS module")
	DB.Exec("ALTER TABLE IF EXISTS audit_logs DROP COLUMN IF EXISTS description")
	DB.Exec("ALTER TABLE IF EXISTS helpdesk_tickets DROP COLUMN IF EXISTS image_before")
	DB.Exec("ALTER TABLE IF EXISTS helpdesk_tickets DROP COLUMN IF EXISTS image_after")
	DB.Exec("ALTER TABLE IF EXISTS helpdesk_tickets DROP COLUMN IF EXISTS witness")
	DB.Exec("DROP TABLE IF EXISTS access_logs CASCADE")

	if err := allowWebNotificationInserts(DB); err != nil {
		log.Fatalf("Gagal menyiapkan skema notifikasi: %v", err)
	}

	log.Println("[DB] Terhubung ke PostgreSQL")
}

// Versi lama mewajibkan alarm dan pesan pada tabel yang sekarang dipakai notifikasi web.
func allowWebNotificationInserts(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if tx.Migrator().HasColumn("notifications", "alarm_id") {
			if err := tx.Exec("ALTER TABLE notifications ALTER COLUMN alarm_id DROP NOT NULL").Error; err != nil {
				return err
			}
		}
		if tx.Migrator().HasColumn("notifications", "message") {
			return tx.Exec("ALTER TABLE notifications ALTER COLUMN message DROP NOT NULL").Error
		}
		return nil
	})
}

// EnsureIndexes memasang index performa setelah seluruh tabel dan kolom selesai dimigrasi.
func EnsureIndexes() {
	if DB == nil {
		return
	}
	DB.Exec("CREATE INDEX IF NOT EXISTS idx_alarms_sensor_telemetry_id ON alarms (sensor_telemetry_id);")
	DB.Exec("CREATE INDEX IF NOT EXISTS idx_sensor_telemetries_sensor_recorded ON sensor_telemetries (sensor_id, recorded_at DESC);")
	DB.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_sensor_trend_bucket ON sensor_trend_summaries (sensor_id, bucket_start);")
	DB.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_audit_logs_session_jti ON audit_logs (session_jti) WHERE session_jti IS NOT NULL;")
	DB.Exec("CREATE INDEX IF NOT EXISTS idx_presence_last_seen ON session_presences (last_seen_at);")
	DB.Exec("CREATE INDEX IF NOT EXISTS idx_notif_created_at ON notifications (created_at DESC);")
	DB.Exec("CREATE INDEX IF NOT EXISTS idx_notif_cat_scope_created ON notifications (category, target_scope, created_at DESC);")
	DB.Exec("CREATE INDEX IF NOT EXISTS idx_notif_reads_user_id ON notification_reads (user_id);")
	DB.Exec("CREATE INDEX IF NOT EXISTS idx_server_accesses_user_status ON server_accesses (user_id, status);")
	if DB.Dialector != nil && DB.Dialector.Name() == "postgres" {
		DB.Exec("ALTER TABLE server_accesses ALTER COLUMN entry_time DROP NOT NULL;")
		DB.Exec("ALTER TABLE users DROP CONSTRAINT IF EXISTS uni_users_nik;")
		DB.Exec("DROP INDEX IF EXISTS idx_users_nik;")
		DB.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_users_nik_active ON users (nik) WHERE deleted_at IS NULL;")
	}
}

// ResetTransactionalTables membersihkan seluruh tabel transaksional dengan mematuhi
// hierarki foreign key constraint PostgreSQL secara aman dan mutlak.
func ResetTransactionalTables() {
	if DB == nil {
		return
	}
	if DB.Dialector != nil && DB.Dialector.Name() == "postgres" {
		err := DB.Exec("TRUNCATE TABLE notification_reads, notifications, helpdesk_ticket_histories, helpdesk_tickets, alarms, sensor_trend_summaries, sensor_telemetries CASCADE;").Error
		if err != nil {
			log.Printf("[DB] Gagal TRUNCATE CASCADE: %v", err)
		}
	} else {
		// Fallback untuk SQLite / testing mock
		tables := []string{
			"notification_reads",
			"notifications",
			"helpdesk_ticket_histories",
			"helpdesk_tickets",
			"alarms",
			"sensor_trend_summaries",
			"sensor_telemetries",
		}
		for _, t := range tables {
			DB.Exec(fmt.Sprintf("DELETE FROM %s", t))
		}
	}
}

func defaultSensorConfigurations(sensor model.Sensor) []model.SensorConfiguration {
	switch sensor.SensorType {
	case "Suhu":
		return []model.SensorConfiguration{
			{ID: uuid.New(), SensorID: sensor.ID, MinThreshold: 0, MaxThreshold: 26, SeverityLevel: "Normal"},
			{ID: uuid.New(), SensorID: sensor.ID, MinThreshold: 27, MaxThreshold: 29, SeverityLevel: "Peringatan"},
			{ID: uuid.New(), SensorID: sensor.ID, MinThreshold: 30, MaxThreshold: 100, SeverityLevel: "Kritis"},
		}
	case "Kelembapan":
		return []model.SensorConfiguration{
			{ID: uuid.New(), SensorID: sensor.ID, MinThreshold: 0, MaxThreshold: 29, SeverityLevel: "Kritis"},
			{ID: uuid.New(), SensorID: sensor.ID, MinThreshold: 30, MaxThreshold: 39, SeverityLevel: "Peringatan"},
			{ID: uuid.New(), SensorID: sensor.ID, MinThreshold: 40, MaxThreshold: 60, SeverityLevel: "Normal"},
			{ID: uuid.New(), SensorID: sensor.ID, MinThreshold: 61, MaxThreshold: 70, SeverityLevel: "Peringatan"},
			{ID: uuid.New(), SensorID: sensor.ID, MinThreshold: 71, MaxThreshold: 100, SeverityLevel: "Kritis"},
		}
	case "Pintu":
		return []model.SensorConfiguration{
			{ID: uuid.New(), SensorID: sensor.ID, MinThreshold: 0, MaxThreshold: 4, SeverityLevel: "Normal"},
			{ID: uuid.New(), SensorID: sensor.ID, MinThreshold: 5, MaxThreshold: 100, SeverityLevel: "Peringatan"},
		}
	case "Getaran":
		return []model.SensorConfiguration{
			{ID: uuid.New(), SensorID: sensor.ID, MinThreshold: 0, MaxThreshold: 4, SeverityLevel: "Normal"},
			{ID: uuid.New(), SensorID: sensor.ID, MinThreshold: 5, MaxThreshold: 100, SeverityLevel: "Kritis"},
		}
	default:
		return []model.SensorConfiguration{
			{ID: uuid.New(), SensorID: sensor.ID, MinThreshold: 0, MaxThreshold: 0, SeverityLevel: "Normal"},
			{ID: uuid.New(), SensorID: sensor.ID, MinThreshold: 1, MaxThreshold: 1, SeverityLevel: "Kritis"},
		}
	}
}

func SeedSensors() {
	canonicalDefs := []model.Sensor{
		{SensorName: "Suhu Ruang Server", SensorType: "Suhu", Unit: "°C"},
		{SensorName: "Suhu Rak Server", SensorType: "Suhu", Unit: "°C"},
		{SensorName: "Kelembapan Ruang Server", SensorType: "Kelembapan", Unit: "%"},
		{SensorName: "Kelembapan Rak Server", SensorType: "Kelembapan", Unit: "%"},
		{SensorName: "Pintu Ruang Server", SensorType: "Pintu", Unit: "Boolean"},
		{SensorName: "Deteksi Gerakan", SensorType: "Gerakan", Unit: "Boolean"},
		{SensorName: "Deteksi Getaran Plafon", SensorType: "Getaran", Unit: "Boolean"},
		{SensorName: "Deteksi Getaran Rak", SensorType: "Getaran", Unit: "Boolean"},
		{SensorName: "Deteksi Asap", SensorType: "Asap", Unit: "Boolean"},
		{SensorName: "Deteksi Kebocoran Air", SensorType: "Kebocoran Air", Unit: "Boolean"},
	}

	// Migrasi aman untuk database lama: ubah nama "Deteksi Getaran" -> "Deteksi Getaran Plafon" tanpa memutus FK
	var legacyVib model.Sensor
	if err := DB.Where("sensor_name = ?", "Deteksi Getaran").First(&legacyVib).Error; err == nil {
		var plafonExists int64
		DB.Model(&model.Sensor{}).Where("sensor_name = ?", "Deteksi Getaran Plafon").Count(&plafonExists)
		if plafonExists == 0 {
			DB.Model(&model.Sensor{}).Where("id = ?", legacyVib.ID).Update("sensor_name", "Deteksi Getaran Plafon")
			log.Println("[SEEDER] Sensor legacy 'Deteksi Getaran' dimigrasikan ke 'Deteksi Getaran Plafon'")
		}
	}

	createdSensors := 0
	createdConfigs := 0

	// Pastikan seluruh 10 sensor kanonis dan konfigurasi ambang batas bawaannya tersedia
	for _, def := range canonicalDefs {
		var s model.Sensor
		if err := DB.Where("sensor_name = ?", def.SensorName).First(&s).Error; err != nil {
			s = model.Sensor{
				ID:         uuid.New(),
				SensorName: def.SensorName,
				SensorType: def.SensorType,
				Unit:       def.Unit,
			}
			if err := DB.Create(&s).Error; err != nil {
				log.Printf("[SEEDER] Gagal membuat sensor '%s': %v", def.SensorName, err)
				continue
			}
			createdSensors++
		}

		var cfgCount int64
		DB.Model(&model.SensorConfiguration{}).Where("sensor_id = ?", s.ID).Count(&cfgCount)
		if cfgCount == 0 {
			configs := defaultSensorConfigurations(s)
			for i := range configs {
				DB.Create(&configs[i])
				createdConfigs++
			}
		}
	}

	if createdSensors > 0 {
		log.Printf("[SEEDER] Master sensor diinisialisasi/disinkronkan (baru=%d, total=10)", createdSensors)
	}
	if createdConfigs > 0 {
		log.Printf("[SEEDER] Konfigurasi ambang batas sensor diinisialisasi (baru=%d)", createdConfigs)
	}
}

// FormatSignatureURL menghasilkan path berkas tanda tangan personal berbasis NIK
func FormatSignatureURL(nik string) string {
	clean := strings.ReplaceAll(nik, ".", "")
	clean = strings.ReplaceAll(clean, " ", "_")
	return "/uploads/signatures/ttd_" + strings.ToLower(clean) + ".png"
}

// signatureFileExists memeriksa apakah berkas fisik tanda tangan tersedia di disk
func signatureFileExists(sigURL string) bool {
	relPath := strings.TrimPrefix(strings.TrimSpace(sigURL), "/")
	if relPath == "" {
		return false
	}
	info, err := os.Stat(relPath)
	return err == nil && !info.IsDir()
}

// syncMasterUserSignatures menyelaraskan signature_url dari berkas fisik di disk serta membersihkan akun nonaktif/guest
func syncMasterUserSignatures() {
	// Pastikan akun guest tidak memiliki tanda tangan
	DB.Model(&model.User{}).Where("LOWER(nik) = ? AND signature_url != ?", "guest", "").Update("signature_url", "")

	// Hapus akun Dr. Andritta Febriana, Sp.MK yang sudah tidak aktif/keluar
	var resignedUser model.User
	if err := DB.Where("nik = ?", "102.402.322").First(&resignedUser).Error; err == nil {
		DB.Where("user_id = ?", resignedUser.ID).Delete(&model.NotificationRead{})
		DB.Where("target_user_id = ?", resignedUser.ID).Delete(&model.Notification{})
		DB.Where("user_id = ?", resignedUser.ID).Delete(&model.SessionPresence{})
		DB.Where("user_id = ?", resignedUser.ID).Delete(&model.AuditLog{})
		DB.Delete(&resignedUser)
	}

	// Hubungkan signature_url untuk user yang masih kosong jika berkas PNG fisiknya ada di disk
	var usersWithoutSig []model.User
	if err := DB.Where("signature_url = ? AND LOWER(nik) != ?", "", "guest").Find(&usersWithoutSig).Error; err == nil {
		for _, u := range usersWithoutSig {
			sigURL := FormatSignatureURL(u.NIK)
			if signatureFileExists(sigURL) {
				DB.Model(&model.User{}).Where("id = ?", u.ID).Update("signature_url", sigURL)
			}
		}
	}
}

func SeedUsers() {
	var count int64
	DB.Unscoped().Model(&model.User{}).Count(&count)
	if count > 0 {
		// Bersihkan data dummy mock login agar data last_login murni riil (null jika belum pernah login)
		mockLoginTime := time.Date(2026, 10, 27, 6, 35, 0, 0, time.UTC)
		DB.Model(&model.User{}).Where("last_login = ?", mockLoginTime).Update("last_login", nil)
		syncMasterUserSignatures()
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
		{ID: uuid.New(), NIK: "0432.00000", Nama: "Nabil", Jabatan: "Penanggung Jawab Informasi dan Teknologi", Unit: "IT", TipePegawai: model.EmployeeTypeInternal, NoHP: "081335531338", Role: "Super Admin", PasswordHash: passDefault, IDTelegram: "5398922591", IsTelegramEnabled: true},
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
		{ID: uuid.New(), NIK: "guest", Nama: "Guest", Jabatan: "-", Unit: "-", TipePegawai: model.EmployeeTypeEksternal, NoHP: "-", Role: "Guest", PasswordHash: passGuest, IDTelegram: "", IsTelegramEnabled: false},
	}

	for _, user := range users {
		// Hubungkan tanda tangan hanya untuk user non-guest yang berkas PNG-nya tersedia di disk
		if !strings.EqualFold(user.NIK, "guest") {
			sigURL := FormatSignatureURL(user.NIK)
			if signatureFileExists(sigURL) {
				user.SignatureURL = sigURL
			}
		}
		DB.Create(&user)
	}

	log.Printf("[SEEDER] Master akun pengguna diinisialisasi (count=%d)", len(users))
}
