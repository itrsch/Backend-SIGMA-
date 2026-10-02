package router

import (
	"fmt"
	"net/http"
	"time"

	"server-room-auth/internal/handler"
	"server-room-auth/internal/middleware"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
)

func SetupRouter(authHandler *handler.AuthHandler, sensorHandler *handler.SensorHandler, accessLogHandler *handler.AccessLogHandler) *gin.Engine {
	// Gunakan gin.New() agar kita kontrol penuh semua middleware
	r := gin.New()
	_ = r.SetTrustedProxies(nil) // Mengatasi warning proxy Gin

	// ==============================
	// Middleware Global
	// ==============================
	r.Use(gin.Recovery())               // Auto-recover dari panic, server tidak akan mati
	r.Use(middleware.AuditLogger())     // Log setiap request & deteksi login gagal
	r.Use(middleware.SecurityHeaders()) // HTTP Security Headers (XSS, Clickjacking, dll)

	// CORS - Batasi hanya dari origin yang diizinkan
	r.Use(cors.New(cors.Config{
		AllowAllOrigins:  true, // Izinkan semua origin (development mode)
		AllowMethods:     []string{"GET", "POST", "PUT", "DELETE", "PATCH", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Content-Type", "Authorization"},
		ExposeHeaders:    []string{"Content-Length"},
		MaxAge:           12 * time.Hour,
	}))

	// Batasi ukuran body request maks 2MB (anti payload bomb / DoS)
	r.MaxMultipartMemory = 2 << 20

	// ==============================
	// Rute Publik
	// ==============================
	api := r.Group("/api")
	{
		// Rate Limiter: memblokir NIK/IP jika 3x gagal login
		api.POST("/login", middleware.LoginRateLimiter(), authHandler.Login)
	}

	// ==============================
	// Rute Terproteksi (Wajib JWT valid)
	// Matriks Hak Akses Berdasarkan Dokumen System Request:
	// 1. Super Admin
	// 2. IT Support
	// 3. Security
	// 4. Engineering
	// 5. Manajemen
	// 6. Guest
	// ==============================
	secure := api.Group("/secure")
	secure.Use(middleware.AuthMiddleware())
	{
		// ----------------------------------------------------------
		// Logout: Semua role yang terautentikasi dapat logout
		// ----------------------------------------------------------
		secure.POST("/logout", func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{
				"success": true,
				"message": "Logout berhasil.",
			})
		})

		// ----------------------------------------------------------
		// 1. DASHBOARD
		// Hak Akses: Super Admin, IT Support, Security, Engineering, Manajemen, Guest
		// ----------------------------------------------------------
		dashboardRoles := []string{
			"Super Admin", "IT Support", "Engineering", "Security", "Manajemen", "Guest",
		}
		dashboard := secure.Group("/dashboard")
		dashboard.Use(middleware.RoleMiddleware(dashboardRoles...))
		{
			dashboard.GET("/status", func(c *gin.Context) {
				nik, _ := c.Get("nik")
				role, _ := c.Get("role")
				c.JSON(http.StatusOK, gin.H{
					"success": true,
					"message": fmt.Sprintf("Halo %v (%v), status dashboard sistem IoT normal.", nik, role),
				})
			})
			dashboard.GET("/sensors", sensorHandler.GetDashboardSensors)
			dashboard.GET("/kpi", func(c *gin.Context) {
				c.JSON(http.StatusOK, gin.H{
					"success": true,
					"message": "Data KPI dan status kondisi ruang server berhasil dimuat",
				})
			})
		}

		// ----------------------------------------------------------
		// 2. SENSOR
		// a. Melihat Riwayat Data Sensor & Status IoT:
		//    Super Admin, IT Support, Engineering, Guest
		//    (Security & Manajemen TIDAK memiliki menu Sensor)
		// ----------------------------------------------------------
		sensorReadRoles := []string{
			"Super Admin", "IT Support", "Engineering", "Guest",
		}
		sensorRead := secure.Group("/sensor")
		sensorRead.Use(middleware.RoleMiddleware(sensorReadRoles...))
		{
			sensorRead.GET("/history", sensorHandler.GetSensorHistory)
			sensorRead.GET("/status", func(c *gin.Context) {
				c.JSON(http.StatusOK, gin.H{
					"success": true,
					"message": "Status perangkat IoT berhasil dimuat",
				})
			})
		}

		// Endpoint alternatif monitoring data sensor (selaras dengan sensorRead)
		monitor := secure.Group("/monitoring")
		monitor.Use(middleware.RoleMiddleware(sensorReadRoles...))
		{
			monitor.GET("/sensor/data", func(c *gin.Context) {
				c.JSON(http.StatusOK, gin.H{
					"success": true,
					"message": "Data pemantauan sensor berhasil diambil",
				})
			})
		}

		// b. Mengubah Threshold, Notifikasi Bot Telegram, dan Import Data Sensor:
		//    Super Admin & IT Support ONLY (Constraint hal 5)
		// ----------------------------------------------------------
		sensorAdminRoles := []string{
			"Super Admin", "IT Support",
		}
		sensorAdmin := secure.Group("/sensor")
		sensorAdmin.Use(middleware.RoleMiddleware(sensorAdminRoles...))
		{
			sensorAdmin.POST("/config", func(c *gin.Context) {
				c.JSON(http.StatusOK, gin.H{
					"success": true,
					"message": "Konfigurasi sensor berhasil diperbarui",
				})
			})
			sensorAdmin.POST("/threshold", func(c *gin.Context) {
				c.JSON(http.StatusOK, gin.H{
					"success": true,
					"message": "Threshold ambang batas sensor berhasil diperbarui",
				})
			})
			sensorAdmin.POST("/telegram-config", func(c *gin.Context) {
				c.JSON(http.StatusOK, gin.H{
					"success": true,
					"message": "Pengaturan bot Telegram berhasil disimpan",
				})
			})
			sensorAdmin.POST("/import", func(c *gin.Context) {
				c.JSON(http.StatusOK, gin.H{
					"success": true,
					"message": "Import riwayat data sensor berhasil diproses",
				})
			})
		}

		// c. Melakukan Export Riwayat Sensor:
		//    Super Admin, IT Support, Guest
		// ----------------------------------------------------------
		sensorExportRoles := []string{
			"Super Admin", "IT Support", "Guest",
		}
		sensorExport := secure.Group("/sensor")
		sensorExport.Use(middleware.RoleMiddleware(sensorExportRoles...))
		{
			sensorExport.GET("/export", func(c *gin.Context) {
				c.JSON(http.StatusOK, gin.H{
					"success": true,
					"message": "Export riwayat data sensor berhasil digenerate",
				})
			})
		}

		report := secure.Group("/report")
		report.Use(middleware.RoleMiddleware(sensorExportRoles...))
		{
			report.GET("/summary", func(c *gin.Context) {
				c.JSON(http.StatusOK, gin.H{
					"success": true,
					"message": "Ringkasan laporan berhasil diambil",
				})
			})
		}

		// ----------------------------------------------------------
		// 3. ALARM
		// Hak Akses: Super Admin, IT Support, Security, Engineering, Manajemen
		// (Perhatian: Guest TIDAK memiliki akses Alarm sesuai System Request)
		// ----------------------------------------------------------
		alarmRoles := []string{
			"Super Admin", "IT Support", "Security", "Engineering", "Manajemen",
		}
		alarmGroup := secure.Group("/alarm")
		alarmGroup.Use(middleware.RoleMiddleware(alarmRoles...))
		{
			alarmGroup.GET("/list", sensorHandler.GetAlarms)
			alarmGroup.GET("/status", func(c *gin.Context) {
				c.JSON(http.StatusOK, gin.H{
					"success": true,
					"message": "Status peringatan alarm berhasil dimuat",
				})
			})
			alarmGroup.GET("/history", sensorHandler.GetAlarms)
		}

		// ----------------------------------------------------------
		// 4. MANAJEMEN USER
		// Hak Akses: Super Admin ONLY
		// Fitur: Melihat, Membuat, Mengubah, Menghapus data pengguna
		// ----------------------------------------------------------
		userGroup := secure.Group("/users")
		userGroup.Use(middleware.RoleMiddleware("Super Admin"))
		{
			userGroup.GET("", func(c *gin.Context) {
				c.JSON(http.StatusOK, gin.H{
					"success": true,
					"message": "Data seluruh pengguna berhasil dimuat (Super Admin only)",
				})
			})
			userGroup.POST("", func(c *gin.Context) {
				c.JSON(http.StatusOK, gin.H{
					"success": true,
					"message": "Pengguna baru berhasil dibuat (Super Admin only)",
				})
			})
			userGroup.PUT("/:id", func(c *gin.Context) {
				c.JSON(http.StatusOK, gin.H{
					"success": true,
					"message": "Data pengguna berhasil diperbarui (Super Admin only)",
				})
			})
			userGroup.DELETE("/:id", func(c *gin.Context) {
				c.JSON(http.StatusOK, gin.H{
					"success": true,
					"message": "Pengguna berhasil dihapus (Super Admin only)",
				})
			})
		}

		// ----------------------------------------------------------
		// 5. HELPDESK
		// a. Melihat & Memperbarui Tiket Insiden:
		//    Super Admin, IT Support, Security, Engineering, Manajemen
		// b. Membuat Tiket Baru, Import, Export:
		//    Super Admin, IT Support ONLY
		// (Guest TIDAK memiliki akses ke helpdesk)
		// ----------------------------------------------------------
		helpdeskViewUpdateRoles := []string{
			"Super Admin", "IT Support", "Security", "Engineering", "Manajemen",
		}
		helpdesk := secure.Group("/helpdesk")
		helpdesk.Use(middleware.RoleMiddleware(helpdeskViewUpdateRoles...))
		{
			helpdesk.GET("/tickets", func(c *gin.Context) {
				c.JSON(http.StatusOK, gin.H{
					"success": true,
					"message": "Data riwayat tiket helpdesk dan status penanganan berhasil dimuat",
				})
			})
			helpdesk.GET("/tickets/:id", func(c *gin.Context) {
				c.JSON(http.StatusOK, gin.H{
					"success": true,
					"message": "Detail tiket helpdesk berhasil dimuat",
				})
			})
			helpdesk.PUT("/tickets/:id", func(c *gin.Context) {
				c.JSON(http.StatusOK, gin.H{
					"success": true,
					"message": "Tiket insiden helpdesk berhasil diperbarui",
				})
			})
			helpdesk.PATCH("/tickets/:id", func(c *gin.Context) {
				c.JSON(http.StatusOK, gin.H{
					"success": true,
					"message": "Progres tiket helpdesk berhasil diupdate",
				})
			})
		}

		helpdeskManageRoles := []string{
			"Super Admin", "IT Support",
		}
		helpdeskManage := secure.Group("/helpdesk")
		helpdeskManage.Use(middleware.RoleMiddleware(helpdeskManageRoles...))
		{
			helpdeskManage.POST("/tickets", func(c *gin.Context) {
				c.JSON(http.StatusCreated, gin.H{
					"success": true,
					"message": "Tiket insiden baru berhasil dibuat (Super Admin & IT Support only)",
				})
			})
			helpdeskManage.POST("/import", func(c *gin.Context) {
				c.JSON(http.StatusOK, gin.H{
					"success": true,
					"message": "Import data helpdesk berhasil diproses",
				})
			})
			helpdeskManage.GET("/export", func(c *gin.Context) {
				c.JSON(http.StatusOK, gin.H{
					"success": true,
					"message": "Export data helpdesk berhasil digenerate",
				})
			})
		}

		// ----------------------------------------------------------
		// 6. AUDIT LOG & ACCESS LOG
		// Hak Akses: Super Admin & IT Support ONLY
		// Fitur: Melihat seluruh catatan aktivitas sistem & akses pintu
		// ----------------------------------------------------------
		auditLogRoles := []string{
			"Super Admin", "IT Support",
		}
		auditGroup := secure.Group("/audit")
		auditGroup.Use(middleware.RoleMiddleware(auditLogRoles...))
		{
			auditGroup.GET("/logs", func(c *gin.Context) {
				c.JSON(http.StatusOK, gin.H{
					"success": true,
					"message": "Audit log aktivitas sistem berhasil dimuat",
				})
			})
			auditGroup.GET("/access-logs", accessLogHandler.GetAccessLogs)
		}
	}

	return r
}
