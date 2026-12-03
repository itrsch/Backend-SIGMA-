package main

import (
	"context"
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
	if config.AppConfig.JWTSecret == "" || config.AppConfig.JWTSecret == config.DefaultJWTSecret {
		if os.Getenv("GIN_MODE") == "release" {
			log.Fatal("[SECURITY] JWT_SECRET wajib diisi dengan kunci acak yang kuat pada mode release")
		}
		log.Println("[SECURITY WARNING] JWT_SECRET masih menggunakan nilai default; segera ganti di .env sebelum produksi")
	}
	jwt.InitJWTSecret(config.AppConfig.JWTSecret)
	database.InitDB()

	// AutoMigrate struktur tabel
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
		log.Fatalf("Gagal migrasi skema database: %v", err)
	}

	// Pasang index performa setelah tabel dan kolom selesai dimigrasi
	database.EnsureIndexes()

	// Jalankan seeder awal
	database.SeedUsers()
	database.SeedSensors()
	database.SeedDemoOperationalData()

	// 3. Inisialisasi dependency injection
	userRepo := repository.NewUserRepository()
	auditLogRepo := repository.NewAuditLogRepository(database.DB)
	auditLogService := service.NewAuditLogService(auditLogRepo, userRepo)
	auditLogHandler := handler.NewAuditLogHandler(auditLogService)

	authService := service.NewAuthService(userRepo)
	authHandler := handler.NewAuthHandler(authService, auditLogService)

	sensorRepo := repository.NewSensorRepository(database.DB)
	sensorService := service.NewSensorService(sensorRepo)
	sensorHandler := handler.NewSensorHandler(sensorService)

	helpdeskRepo := repository.NewHelpdeskRepository(database.DB)
	helpdeskService := service.NewHelpdeskService(helpdeskRepo, userRepo)
	helpdeskHandler := handler.NewHelpdeskHandler(helpdeskService)

	userService := service.NewUserService(userRepo)
	userHandler := handler.NewUserHandler(userService)

	reportRepo := repository.NewReportRepository(database.DB)
	reportService := service.NewReportService(reportRepo, sensorService)
	reportHandler := handler.NewReportHandler(reportService)

	serverAccessRepo := repository.NewServerAccessRepository(database.DB)
	serverAccessService := service.NewServerAccessService(serverAccessRepo)
	serverAccessHandler := handler.NewServerAccessHandler(serverAccessService)

	restoreRepo := repository.NewRestoreRepository(database.DB)
	restoreService := service.NewRestoreService(restoreRepo, userRepo)
	restoreHandler := handler.NewRestoreHandler(restoreService)

	notificationRepo := repository.NewNotificationRepository(database.DB)
	notificationService := service.NewNotificationService(notificationRepo)
	notificationHandler := handler.NewNotificationHandler(notificationService)
	helpdeskService.SetNotificationService(notificationService)
	userService.SetNotificationService(notificationService)
	sensorService.SetNotificationService(notificationService)
	reportService.SetNotificationService(notificationService)
	serverAccessService.SetNotificationService(notificationService)
	restoreService.SetNotificationService(notificationService)

	// Mulai worker pemantau mesin akses pintu Hikvision DS-K1T804
	hikvisionWorker := service.NewHikvisionWorker(serverAccessService)
	hikvisionWorker.Start()

	// Mulai worker pengingat berkala tiket terbuka
	telegramReminder := service.NewTelegramReminderService(sensorRepo, sensorService)
	telegramReminder.Start()

	// Mulai MQTT subscriber untuk menangkap telemetri sensor
	mqttSubscriber := service.NewMQTTSubscriber(sensorRepo, sensorService)
	mqttSubscriber.SetNotificationService(notificationService)
	mqttSubscriber.Start()

	// Mulai listener bot Telegram
	telegramBot := service.NewTelegramBotService(sensorService, sensorRepo)
	telegramBot.StartBotListener()

	// 4. Bersihkan dan rekonsiliasi sesi menggantung saat boot & jalankan background reaper
	if auditLogService != nil {
		if reapedCount, err := auditLogService.ReconcileHistoricalSessions(); err == nil && reapedCount > 0 {
			log.Printf("[SESSION] Rekonsiliasi sesi saat boot (reconciled=%d)", reapedCount)
		}
	}
	if serverAccessService != nil {
		if closedAccess, err := serverAccessService.ReapExpiredAccessSessions(); err == nil && closedAccess > 0 {
			log.Printf("[SERVER ACCESS] Auto-timeout menutup sesi akses menggantung > 8 jam saat boot (closed=%d)", closedAccess)
		}
	}
	if notificationService != nil {
		if purged, err := notificationService.PurgeExpiredNotifications(); err == nil && purged > 0 {
			log.Printf("[NOTIFICATION] Pembersihan notifikasi > 28 hari saat boot (purged=%d)", purged)
		}
	}
	if sensorService != nil {
		if purged, err := sensorService.PurgeExpiredTrendSummaries(); err == nil && purged > 0 {
			log.Printf("[TREND] Pembersihan ringkasan tren > 90 hari saat boot (purged=%d)", purged)
		}
	}

	stopReaper := make(chan struct{})
	go func() {
		ticker := time.NewTicker(1 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if auditLogService != nil {
					if reapedCount, err := auditLogService.ReconcileHistoricalSessions(); err == nil && reapedCount > 0 {
						log.Printf("[SESSION] Rekonsiliasi berkala sesi menggantung (reconciled=%d)", reapedCount)
					}
				}
				if notificationService != nil {
					if purged, err := notificationService.PurgeExpiredNotifications(); err == nil && purged > 0 {
						log.Printf("[NOTIFICATION] Pembersihan berkala notifikasi > 28 hari (purged=%d)", purged)
					}
				}
				if sensorService != nil {
					if purged, err := sensorService.PurgeExpiredTrendSummaries(); err == nil && purged > 0 {
						log.Printf("[TREND] Pembersihan berkala ringkasan tren > 90 hari (purged=%d)", purged)
					}
				}
			case <-stopReaper:
				return
			}
		}
	}()

	// 4b. Background session checker setiap 15 detik untuk memantau tab presence dan auto-timeout sesi akses ruang server (> 8 jam)
	stopPresenceReaper := make(chan struct{})
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if auditLogService != nil {
					if reapedCount, err := auditLogService.ReapInactivePresences(); err == nil && reapedCount > 0 {
						log.Printf("[SESSION] Sesi tab tidak aktif ditutup (closed=%d)", reapedCount)
					}
				}
				if serverAccessService != nil {
					if closedAccess, err := serverAccessService.ReapExpiredAccessSessions(); err == nil && closedAccess > 0 {
						log.Printf("[SERVER ACCESS] Auto-timeout menutup sesi akses ruang server > 8 jam (closed=%d)", closedAccess)
					}
				}
			case <-stopPresenceReaper:
				return
			}
		}
	}()

	// 5. Setup router dan HTTP server
	r := router.SetupRouter(authHandler, sensorHandler, userHandler, helpdeskHandler, auditLogHandler, auditLogService, reportHandler, serverAccessHandler, restoreHandler, notificationHandler)

	port := config.AppConfig.AppPort
	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	// 6. Jalankan server dengan graceful shutdown
	go func() {
		log.Printf("[SERVER] HTTP server aktif di http://localhost:%s", port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("[SERVER] Gagal menjalankan HTTP server: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("[SERVER] Memulai graceful shutdown...")
	close(stopReaper)
	close(stopPresenceReaper)
	mqttSubscriber.Stop()
	telegramBot.Stop()
	telegramReminder.Stop()
	hikvisionWorker.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("[SERVER] Peringatan saat menutup HTTP server: %v", err)
	}
	log.Println("[SERVER] Server berhenti dengan aman")
}
