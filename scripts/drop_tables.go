//go:build ignore

package main

import (
	"fmt"
	"log"
	"os"

	"server-room-auth/internal/config"
	"server-room-auth/internal/model"
	"server-room-auth/pkg/database"
)

func main() {
	if os.Getenv("CONFIRM_DROP_TABLES") != "YES" {
		log.Fatal("DIBATALKAN: Setel environment CONFIRM_DROP_TABLES=YES untuk mengonfirmasi penghapusan seluruh tabel database.")
	}

	config.LoadConfig()
	database.InitDB()

	// Menghapus tabel agar auto-migrate berjalan bersih dari awal
	tables := []string{
		"session_presences",
		"notification_reads", "notifications",
		"helpdesk_ticket_histories", "helpdesk_tickets", "alarms",
		"sensor_trend_summaries", "sensor_telemetries", "sensor_configurations", "sensors",
		"audit_logs", "access_logs", "server_accesses", "restore_histories", "users",
	}

	for _, table := range tables {
		err := database.DB.Exec(fmt.Sprintf("DROP TABLE IF EXISTS %s CASCADE;", table)).Error
		if err != nil {
			log.Fatalf("Gagal menghapus tabel %s: %v", table, err)
		}
	}

	fmt.Println("Tabel-tabel lama berhasil dibersihkan.")

	// Jalankan AutoMigrate
	if err := database.DB.AutoMigrate(
		&model.User{},
		&model.Sensor{},
		&model.SensorConfiguration{},
		&model.SensorTelemetry{},
		&model.SensorTrendSummary{},
		&model.Alarm{},
		&model.HelpdeskTicket{},
		&model.HelpdeskTicketHistory{},
		&model.AuditLog{},
		&model.SessionPresence{},
		&model.ServerAccess{},
		&model.RestoreHistory{},
		&model.Notification{},
		&model.NotificationRead{},
	); err != nil {
		log.Fatalf("Gagal AutoMigrate: %v", err)
	}
	database.EnsureIndexes()
	fmt.Println("AutoMigrate dan index untuk semua model berhasil dijalankan.")

	database.SeedUsers()
	database.SeedSensors()
	database.SeedDemoOperationalData()

	fmt.Println("Proses Reset Pabrik & Seeder Selesai 100%!")
}
