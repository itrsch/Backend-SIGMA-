//go:build ignore

package main

import (
	"fmt"
	"log"

	"server-room-auth/internal/config"
	"server-room-auth/internal/model"
	"server-room-auth/pkg/database"
)

func main() {
	config.LoadConfig()
	database.InitDB()

	// Menghapus tabel agar auto-migrate berjalan bersih dari awal
	tables := []string{
		"session_presences",
		"helpdesk_ticket_histories", "helpdesk_tickets", "notifications", "alarms",
		"sensor_telemetries", "sensor_configurations", "sensors",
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
	database.DB.AutoMigrate(
		&model.User{},
		&model.Sensor{},
		&model.SensorConfiguration{},
		&model.SensorTelemetry{},
		&model.Alarm{},
		&model.Notification{},
		&model.HelpdeskTicket{},
		&model.HelpdeskTicketHistory{},
		&model.AuditLog{},
		&model.SessionPresence{},
		&model.AccessLog{},
		&model.ServerAccess{},
		&model.RestoreHistory{},
	)
	fmt.Println("AutoMigrate untuk semua model berhasil dijalankan.")

	database.SeedUsers()
	database.SeedSensors()

	fmt.Println("Proses Reset Pabrik & Seeder Selesai 100%!")
}
