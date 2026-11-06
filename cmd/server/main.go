package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"server-room-auth/internal/config"
	"server-room-auth/internal/handler"
	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"
	"server-room-auth/internal/router"
	"server-room-auth/internal/service"
	"server-room-auth/pkg/database"
	"server-room-auth/pkg/jwt"
)

func main() {
	// 1. Load konfigurasi
	config.LoadConfig()

	// 2. Inisialisasi utilitas dan database
	jwt.InitJWTSecret(config.AppConfig.JWTSecret)
	database.InitDB()

	// AutoMigrate struktur tabel
	if err := database.DB.AutoMigrate(
		&model.User{},
		&model.Sensor{},
		&model.SensorConfiguration{},
		&model.SensorTelemetry{},
		&model.Alarm{},
		&model.Notification{},
		&model.HelpdeskTicket{},
		&model.HelpdeskTicketHistory{},
		&model.AuditLog{},
		&model.AccessLog{},
	); err != nil {
		log.Fatalf("Gagal migrasi skema database: %v", err)
	}

	// Jalankan seeder awal
	database.SeedUsers()
	database.SeedSensors()
	database.SeedHelpdeskTickets()

	// 3. Inisialisasi dependency injection
	userRepo := repository.NewUserRepository()
	authService := service.NewAuthService(userRepo)
	authHandler := handler.NewAuthHandler(authService)

	sensorRepo := repository.NewSensorRepository(database.DB)
	sensorService := service.NewSensorService(sensorRepo)
	sensorHandler := handler.NewSensorHandler(sensorService)

	accessLogRepo := repository.NewAccessLogRepository(database.DB)
	accessLogService := service.NewAccessLogService(accessLogRepo)
	accessLogHandler := handler.NewAccessLogHandler(accessLogService)

	helpdeskRepo := repository.NewHelpdeskRepository(database.DB)
	helpdeskService := service.NewHelpdeskService(helpdeskRepo, userRepo)
	helpdeskHandler := handler.NewHelpdeskHandler(helpdeskService)

	userService := service.NewUserService(userRepo)
	userHandler := handler.NewUserHandler(userService)

	// Mulai worker pengingat berkala tiket terbuka
	telegramReminder := service.NewTelegramReminderService(sensorRepo, sensorService)
	telegramReminder.Start()

	// Mulai MQTT subscriber untuk menangkap telemetri sensor
	mqttSubscriber := service.NewMQTTSubscriber(sensorRepo, sensorService)
	mqttSubscriber.Start()

	// Mulai listener bot Telegram
	telegramBot := service.NewTelegramBotService(sensorService, sensorRepo)
	telegramBot.StartBotListener()

	// 4. Setup router dan HTTP server
	r := router.SetupRouter(authHandler, sensorHandler, accessLogHandler, userHandler, helpdeskHandler)

	port := config.AppConfig.AppPort
	srv := &http.Server{
		Addr:    ":" + port,
		Handler: r,
	}

	// 5. Jalankan server dengan graceful shutdown
	go func() {
		fmt.Printf("Server IoT Backend berjalan di http://localhost:%s\n", port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Gagal menjalankan HTTP server: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("Mematikan server secara aman (graceful shutdown)...")
	mqttSubscriber.Stop()
	telegramBot.Stop()
	telegramReminder.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("Peringatan saat menutup HTTP server: %v", err)
	}
	log.Println("Server berhenti dengan aman.")
}
