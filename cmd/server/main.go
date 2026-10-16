package main

import (
	"fmt"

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
	// 1. Load Konfigurasi
	config.LoadConfig()

	// 2. Init Utilitas & Database
	jwt.InitJWTSecret(config.AppConfig.JWTSecret)
	database.InitDB()
	
	// AutoMigrate untuk memastikan struktur tabel terbaru
	database.DB.AutoMigrate(
		&model.User{},
		&model.Sensor{},
		&model.SensorConfiguration{},
		&model.SensorTelemetry{},
		&model.Alarm{},
		&model.Notification{},
		&model.HelpdeskTicket{},
		&model.SystemState{},
		&model.AuditLog{},
		&model.AccessLog{},
	)
	
	// Jalankan Seeder
	database.SeedUsers()
	database.SeedSensors()

	// 3. Init Dependency Injection
	userRepo := repository.NewUserRepository()
	authService := service.NewAuthService(userRepo)
	authHandler := handler.NewAuthHandler(authService)

	sensorRepo := repository.NewSensorRepository(database.DB)
	sensorService := service.NewSensorService(sensorRepo)
	sensorHandler := handler.NewSensorHandler(sensorService)

	accessLogRepo := repository.NewAccessLogRepository(database.DB)
	accessLogService := service.NewAccessLogService(accessLogRepo)
	accessLogHandler := handler.NewAccessLogHandler(accessLogService)

	// Mulai Layanan Pengingat Berkala Tiket Open (Critical & Emergency) ke Telegram
	telegramReminder := service.NewTelegramReminderService(sensorRepo, sensorService)
	telegramReminder.Start()

	// Mulai MQTT Subscriber untuk menangkap data sensor real-time (ESP32)
	mqttSubscriber := service.NewMQTTSubscriber(sensorRepo, sensorService)
	mqttSubscriber.Start()

	// Mulai Telegram Bot Listener
	telegramBot := service.NewTelegramBotService(sensorService, sensorRepo)
	telegramBot.StartBotListener()

	userService := service.NewUserService(userRepo)
	userHandler := handler.NewUserHandler(userService)

	// 4. Setup Router
	r := router.SetupRouter(authHandler, sensorHandler, accessLogHandler, userHandler)

	// 5. Jalankan Server
	port := config.AppConfig.AppPort
	fmt.Printf("Server IoT Backend berjalan di http://localhost:%s\n", port)
	r.Run(":" + port)
}
