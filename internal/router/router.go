package router

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"server-room-auth/internal/config"
	"server-room-auth/internal/handler"
	"server-room-auth/internal/middleware"
	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"
	"server-room-auth/internal/service"
	"server-room-auth/pkg/response"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func SetupRouter(
	authHandler *handler.AuthHandler,
	sensorHandler *handler.SensorHandler,
	userHandler *handler.UserHandler,
	extraHandlers ...any,
) *gin.Engine {
	var helpdeskHandler *handler.HelpdeskHandler
	var auditLogHandler *handler.AuditLogHandler
	var reportHandler *handler.ReportHandler
	var serverAccessHandler *handler.ServerAccessHandler
	var restoreHandler *handler.RestoreHandler
	var notificationHandler *handler.NotificationHandler
	var auditLogService *service.AuditLogService
	var customSessionChecker middleware.SessionChecker

	for _, h := range extraHandlers {
		switch v := h.(type) {
		case *handler.HelpdeskHandler:
			helpdeskHandler = v
		case *handler.AuditLogHandler:
			auditLogHandler = v
		case *handler.ReportHandler:
			reportHandler = v
		case *handler.ServerAccessHandler:
			serverAccessHandler = v
		case *handler.RestoreHandler:
			restoreHandler = v
		case *handler.NotificationHandler:
			notificationHandler = v
		case *service.AuditLogService:
			auditLogService = v
		case middleware.SessionChecker:
			customSessionChecker = v
		}
	}
	if helpdeskHandler == nil {
		helpdeskHandler = &handler.HelpdeskHandler{}
	}
	if auditLogHandler == nil {
		auditLogHandler = &handler.AuditLogHandler{}
	}
	if reportHandler == nil {
		reportHandler = &handler.ReportHandler{}
	}
	if serverAccessHandler == nil {
		serverAccessHandler = &handler.ServerAccessHandler{}
	}
	if restoreHandler == nil {
		restoreHandler = &handler.RestoreHandler{}
	}
	if notificationHandler == nil {
		notificationHandler = &handler.NotificationHandler{}
	}

	r := gin.New()
	rawProxies := strings.TrimSpace(config.AppConfig.TrustedProxies)
	if strings.EqualFold(rawProxies, "none") {
		_ = r.SetTrustedProxies(nil)
	} else {
		proxies := splitCSV(rawProxies)
		if len(proxies) == 0 {
			proxies = splitCSV(config.DefaultTrustedProxies)
		}
		_ = r.SetTrustedProxies(proxies)
	}

	// Middleware global
	r.Use(gin.Recovery())
	r.Use(middleware.AuditLogger())
	r.Use(middleware.SecurityHeaders())

	// Konfigurasi CORS
	corsCfg := cors.Config{
		AllowMethods:  []string{"GET", "POST", "PUT", "DELETE", "PATCH", "OPTIONS"},
		AllowHeaders:  []string{"Origin", "Content-Type", "Authorization"},
		ExposeHeaders: []string{"Content-Length", "Content-Disposition"},
		MaxAge:        12 * time.Hour,
	}
	if origins := splitCSV(config.AppConfig.CORSAllowedOrigins); len(origins) > 0 {
		corsCfg.AllowOrigins = origins
	} else if gin.Mode() != gin.ReleaseMode {
		corsCfg.AllowAllOrigins = true
	}
	r.Use(cors.New(corsCfg))

	// Batas ukuran body request (2MB)
	r.MaxMultipartMemory = 2 << 20

	// Penyajian file statis publik (tanda tangan dan berkas unggahan)
	r.Static("/uploads", "./uploads")

	exportLimiter := middleware.APIRateLimiter(15, time.Minute)
	loginBurstLimiter := middleware.APIRateLimiter(5, time.Minute)
	userCreateLimiter := middleware.APIRateLimiter(5, time.Minute)
	userModifyLimiter := middleware.APIRateLimiter(15, time.Minute)

	// Rute publik
	api := r.Group("/api")
	api.Use(middleware.APIRateLimiter(120, time.Minute))
	{
		api.POST("/login", loginBurstLimiter, middleware.LoginRateLimiter(), authHandler.Login)
		// Kanal penerimaan event autentikasi mesin HIKVision / iVMS-4200
		api.POST("/external/hikvision/events", middleware.HikvisionAuthMiddleware(), serverAccessHandler.ReceiveHikvisionEvent)

		// Monitor depan ruang server (akses langsung tanpa login user; opsional dikunci via IP allowlist perangkat)
		monitorLimiter := middleware.APIRateLimiter(60, time.Minute)
		accessMonitor := api.Group("/server-access/monitor")
		accessMonitor.Use(monitorLimiter, middleware.ServerAccessMonitorIPMiddleware())
		{
			accessMonitor.GET("/options", serverAccessHandler.GetPurposeOptions)
			accessMonitor.GET("/pending", serverAccessHandler.GetMonitorPendingAccess)
			accessMonitor.POST("/:id/purpose", serverAccessHandler.SubmitMonitorPurpose)
		}
	}

	// Rute terproteksi JWT
	secure := api.Group("/secure")
	var sessionChecker middleware.SessionChecker
	if customSessionChecker != nil {
		sessionChecker = customSessionChecker
	} else if auditLogService != nil {
		sessionChecker = auditLogService
	}
	secure.Use(middleware.AuthMiddleware(sessionChecker))
	{
		// Logout (Mendukung penutupan sesi manual maupun pemanggilan berulang secara idempoten)
		secure.POST("/logout", func(c *gin.Context) {
			jti := c.GetString("jti")
			if jti != "" && auditLogService != nil {
				_ = auditLogService.RecordLogoutByJTI(jti)
			} else {
				userIDStr := c.GetString("user_id")
				if userID, err := uuid.Parse(userIDStr); err == nil && auditLogService != nil {
					_ = auditLogService.RecordLogout(userID)
				}
			}
			response.Success(c, http.StatusOK, "Logout berhasil.", nil)
		})

		// Ping Keep-Alive Heartbeat (Mendukung tab_id UUID dan legacy ping tanpa body)
		handlePing := func(c *gin.Context) {
			jti := c.GetString("jti")

			// Jika request adalah POST dan memiliki body JSON
			if c.Request.Method == http.MethodPost && c.Request.ContentLength > 0 {
				var req struct {
					TabID *string `json:"tab_id"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					response.Error(c, http.StatusBadRequest, "Format payload tidak valid (tab_id harus berupa UUID)", "ERR_INVALID_PAYLOAD", "")
					return
				}

				if req.TabID != nil {
					tabUUID, err := uuid.Parse(strings.TrimSpace(*req.TabID))
					if err != nil || tabUUID == uuid.Nil {
						response.Error(c, http.StatusBadRequest, "tab_id tidak valid (harus berupa UUID)", "ERR_INVALID_PAYLOAD", "")
						return
					}

					if jti != "" && auditLogService != nil {
						if err := auditLogService.RecordTabPing(jti, tabUUID); err != nil {
							if errors.Is(err, repository.ErrSessionAlreadyClosed) {
								response.Error(c, http.StatusUnauthorized, "Sesi anda telah berakhir atau ditutup", "ERR_SESSION_CLOSED", "")
								return
							}
						}
					}
					response.Success(c, http.StatusOK, "pong", gin.H{"timestamp": time.Now().Unix()})
					return
				}
			}

			// Jalur legacy ping (GET atau POST tanpa tab_id)
			if jti != "" && auditLogService != nil {
				if isClosed, err := auditLogService.IsSessionClosed(jti); err == nil && isClosed {
					response.Error(c, http.StatusUnauthorized, "Sesi anda telah berakhir atau ditutup", "ERR_SESSION_CLOSED", "")
					return
				}
			}
			userIDStr := c.GetString("user_id")
			if userID, err := uuid.Parse(userIDStr); err == nil && auditLogService != nil {
				_ = auditLogService.RecordActivity(userID)
			}
			response.Success(c, http.StatusOK, "pong", gin.H{"timestamp": time.Now().Unix()})
		}
		secure.GET("/ping", handlePing)
		secure.POST("/ping", handlePing)

		// Session Leave (Menandai tab telah ditutup sebelum window unload)
		secure.POST("/session/leave", func(c *gin.Context) {
			var req struct {
				TabID string `json:"tab_id" binding:"required"`
			}
			if err := c.ShouldBindJSON(&req); err != nil {
				response.Error(c, http.StatusBadRequest, "Format payload tidak valid (tab_id wajib diisi)", "ERR_INVALID_PAYLOAD", "")
				return
			}

			tabUUID, err := uuid.Parse(strings.TrimSpace(req.TabID))
			if err != nil || tabUUID == uuid.Nil {
				response.Error(c, http.StatusBadRequest, "tab_id tidak valid (harus berupa UUID)", "ERR_INVALID_PAYLOAD", "")
				return
			}

			jti := c.GetString("jti")
			if jti != "" && auditLogService != nil {
				if err := auditLogService.RecordTabLeave(jti, tabUUID); err != nil {
					if errors.Is(err, repository.ErrSessionAlreadyClosed) {
						response.Error(c, http.StatusUnauthorized, "Sesi anda telah berakhir atau ditutup", "ERR_SESSION_CLOSED", "")
						return
					}
					response.Error(c, http.StatusInternalServerError, "Gagal menandai penutupan tab", "ERR_SESSION_LEAVE", err.Error())
					return
				}
			}

			response.Success(c, http.StatusOK, "Tab berhasil ditandai keluar", nil)
		})

		// 1. Dashboard (Semua 6 role)
		dashboardRoles := []string{
			model.RoleSuperAdmin, model.RoleITSupport, model.RoleEngineering,
			model.RoleSecurity, model.RoleManajemen, model.RoleGuest,
		}
		dashboard := secure.Group("/dashboard")
		dashboard.Use(middleware.RoleMiddleware(dashboardRoles...))
		{
			dashboard.GET("/status", func(c *gin.Context) {
				nik, _ := c.Get("nik")
				role, _ := c.Get("role")
				msg := fmt.Sprintf("Halo %v (%v), status dashboard sistem IoT normal.", nik, role)
				response.Success(c, http.StatusOK, msg, nil)
			})
			dashboard.GET("/sensors", sensorHandler.GetDashboardSensors)
			dashboard.GET("/kpi", sensorHandler.GetDashboardSensors)
			dashboard.GET("/trends", sensorHandler.GetDashboardTrends)
		}

		// 2. Sensor (Read: Super Admin, IT Support, Engineering, Manajemen, Guest)
		sensorReadRoles := []string{
			model.RoleSuperAdmin, model.RoleITSupport, model.RoleEngineering, model.RoleManajemen, model.RoleGuest,
		}
		sensorRead := secure.Group("/sensor")
		sensorRead.Use(middleware.RoleMiddleware(sensorReadRoles...))
		{
			sensorRead.GET("/management", sensorHandler.GetSensorManagement)
			sensorRead.GET("/history", sensorHandler.GetSensorHistory)
			sensorRead.GET("/status", sensorHandler.GetDashboardSensors)
			sensorRead.GET("/threshold", sensorHandler.GetSensorThreshold)
			sensorRead.GET("/:id/threshold", sensorHandler.GetSensorThreshold)
		}

		monitor := secure.Group("/monitoring")
		monitor.Use(middleware.RoleMiddleware(sensorReadRoles...))
		{
			monitor.GET("/sensor/data", sensorHandler.GetDashboardSensors)
		}

		// Konfigurasi sensor (Super Admin & IT Support)
		sensorAdminRoles := []string{
			model.RoleSuperAdmin, model.RoleITSupport,
		}
		sensorAdmin := secure.Group("/sensor")
		sensorAdmin.Use(middleware.RoleMiddleware(sensorAdminRoles...))
		{
			sensorAdmin.POST("/config", sensorHandler.UpdateSensorThreshold)
			sensorAdmin.POST("/threshold", sensorHandler.UpdateSensorThreshold)
			sensorAdmin.PUT("/threshold", sensorHandler.UpdateSensorThreshold)
			sensorAdmin.POST("/:id/threshold", sensorHandler.UpdateSensorThreshold)
			sensorAdmin.PUT("/:id/threshold", sensorHandler.UpdateSensorThreshold)
			sensorAdmin.POST("/telegram-config", func(c *gin.Context) {
				response.Success(c, http.StatusOK, "Pengaturan bot Telegram berhasil disimpan", nil)
			})
		}

		// Export riwayat sensor ke PDF (Super Admin, IT Support, Guest)
		sensorExportRoles := []string{
			model.RoleSuperAdmin, model.RoleITSupport, model.RoleGuest,
		}
		sensorExport := secure.Group("/sensor")
		sensorExport.Use(middleware.RoleMiddleware(sensorExportRoles...))
		{
			sensorExport.GET("/export", exportLimiter, sensorHandler.ExportSensorHistory)
		}

		// Laporan Tiket Insiden & Kondisi Sensor (Super Admin dan IT Support)
		reportRoles := []string{model.RoleSuperAdmin, model.RoleITSupport}
		report := secure.Group("/report")
		report.Use(middleware.RoleMiddleware(reportRoles...))
		{
			report.GET("/statistics", reportHandler.GetReportStatistics)
			report.GET("/summary", reportHandler.GetReportStatistics) // Alias fleksibel
			report.GET("/export", exportLimiter, reportHandler.ExportReport)
		}

		// 3. Alarm
		// Endpoint popup alarm kritis aktif (dapat diakses seluruh role yang terautentikasi, mendukung GET & POST)
		secure.GET("/alarm/active-critical", sensorHandler.GetActiveCriticalAlarm)
		secure.POST("/alarm/active-critical", sensorHandler.GetActiveCriticalAlarm)
		secure.GET("/alarm/popup", sensorHandler.GetActiveCriticalAlarm)
		secure.POST("/alarm/popup", sensorHandler.GetActiveCriticalAlarm)
		secure.POST("/alarm/:id/acknowledge", middleware.RoleMiddleware(model.RoleSuperAdmin, model.RoleITSupport), sensorHandler.AcknowledgeCriticalAlarm)

		alarmRoles := []string{
			model.RoleSuperAdmin, model.RoleITSupport, model.RoleSecurity,
			model.RoleEngineering, model.RoleManajemen,
		}
		alarmGroup := secure.Group("/alarm")
		alarmGroup.Use(middleware.RoleMiddleware(alarmRoles...))
		{
			alarmGroup.GET("/list", sensorHandler.GetAlarms)
			alarmGroup.GET("/status", sensorHandler.GetAlarms)
			alarmGroup.GET("/history", sensorHandler.GetAlarms)
		}

		// 4. Manajemen User
		userViewRoles := []string{model.RoleSuperAdmin, model.RoleITSupport}
		userView := secure.Group("/users")
		userView.Use(middleware.RoleMiddleware(userViewRoles...))
		{
			userView.GET("", userHandler.GetUsers)
			userView.GET("/options", userHandler.GetUserOptions)
			userView.GET("/:id", userHandler.GetUserDetail)
		}

		userAdminRoles := []string{model.RoleSuperAdmin}
		userAdmin := secure.Group("/users")
		userAdmin.Use(middleware.RoleMiddleware(userAdminRoles...))
		{
			userAdmin.POST("", userCreateLimiter, userHandler.CreateUser)
			userAdmin.PUT("/:id", userModifyLimiter, userHandler.UpdateUser)
			userAdmin.DELETE("/:id", userModifyLimiter, userHandler.DeleteUser)
			userAdmin.POST("/:id/signature", userModifyLimiter, userHandler.UploadSignature)
		}

		// 5. Helpdesk
		helpdeskViewUpdateRoles := []string{
			model.RoleSuperAdmin, model.RoleITSupport, model.RoleSecurity,
			model.RoleEngineering, model.RoleManajemen,
		}
		helpdesk := secure.Group("/helpdesk")
		helpdesk.Use(middleware.RoleMiddleware(helpdeskViewUpdateRoles...))
		{
			helpdesk.GET("/pic-options", helpdeskHandler.GetPICCandidates)
			helpdesk.GET("/my-pending-assignment", helpdeskHandler.GetPendingAssignment)
			helpdesk.GET("/tickets", helpdeskHandler.GetTickets)
			helpdesk.GET("/tickets/:id", helpdeskHandler.GetTicketDetail)
			helpdesk.POST("/tickets/:id/work", helpdeskHandler.StartWorkingTicket)
			helpdesk.PUT("/tickets/:id/work", helpdeskHandler.StartWorkingTicket)
			helpdesk.POST("/tickets/:id/feedback", helpdeskHandler.SubmitFeedback)
			helpdesk.PUT("/tickets/:id/feedback", helpdeskHandler.SubmitFeedback)
		}

		helpdeskManageRoles := []string{
			model.RoleSuperAdmin, model.RoleITSupport,
		}
		helpdeskManage := secure.Group("/helpdesk")
		helpdeskManage.Use(middleware.RoleMiddleware(helpdeskManageRoles...))
		{
			helpdeskManage.GET("/my-ticket-feedback", helpdeskHandler.GetMyTicketFeedback)
			helpdeskManage.POST("/tickets/:id/assign", helpdeskHandler.AssignTicket)
			helpdeskManage.PUT("/tickets/:id/assign", helpdeskHandler.AssignTicket)
			helpdeskManage.POST("/tickets", helpdeskHandler.CreateTicket)
			helpdeskManage.POST("/tickets/:id/resolve", helpdeskHandler.ResolveTicket)
			helpdeskManage.PUT("/tickets/:id/resolve", helpdeskHandler.ResolveTicket)
			helpdeskManage.GET("/export", exportLimiter, helpdeskHandler.ExportTickets)
		}

		// 6. Audit Log (Khusus Super Admin - Murni Read-Only Tanpa Export/Import)
		auditLogRoles := []string{model.RoleSuperAdmin}
		auditGroup := secure.Group("/audit")
		auditGroup.Use(middleware.RoleMiddleware(auditLogRoles...))
		{
			auditGroup.GET("/logs", auditLogHandler.GetAuditLogs)
		}

		// 7. Server Access - Input Tujuan (Semua Role kecuali Guest)
		serverAccessInputRoles := []string{
			model.RoleSuperAdmin, model.RoleITSupport, model.RoleEngineering,
			model.RoleSecurity, model.RoleManajemen,
		}
		serverAccessGroup := secure.Group("/server-access")
		serverAccessGroup.Use(middleware.RoleMiddleware(serverAccessInputRoles...))
		{
			serverAccessGroup.GET("/options", serverAccessHandler.GetPurposeOptions)
			serverAccessGroup.GET("/active", serverAccessHandler.GetActiveAccess)
			serverAccessGroup.POST("/purpose", serverAccessHandler.SubmitPurpose)
			serverAccessGroup.PUT("/purpose", serverAccessHandler.SubmitPurpose)
			serverAccessGroup.PUT("/:id/purpose", serverAccessHandler.SubmitPurpose)
		}

		// Khusus Super Admin: Riwayat Akses Ruang Server
		serverAccessHistoryRoles := []string{model.RoleSuperAdmin}
		serverAccessAdminGroup := secure.Group("/server-access")
		serverAccessAdminGroup.Use(middleware.RoleMiddleware(serverAccessHistoryRoles...))
		{
			serverAccessAdminGroup.GET("/history", serverAccessHandler.GetAccessHistory)
			serverAccessAdminGroup.GET("/export", exportLimiter, serverAccessHandler.ExportAccessHistory)
		}

		// 8. Restore Database - Khusus Super Admin (Full SQL Backup & Disaster Recovery)
		restoreAdminGroup := secure.Group("/restore")
		restoreAdminGroup.Use(middleware.RoleMiddleware(model.RoleSuperAdmin))
		{
			restoreAdminGroup.GET("/history", restoreHandler.GetRestoreHistory)
			restoreAdminGroup.GET("/export", exportLimiter, restoreHandler.ExportDatabase)
			restoreAdminGroup.POST("/import", exportLimiter, restoreHandler.ImportDatabase)
		}

		// 9. Notifikasi Web (Semua 6 role terautentikasi; visibilitas ticket vs general difilter otomatis sesuai role)
		notifGroup := secure.Group("/notifications")
		{
			notifGroup.GET("", notificationHandler.GetNotifications)
			notifGroup.GET("/unread-count", notificationHandler.GetUnreadCount)
			notifGroup.PATCH("/read-all", notificationHandler.MarkAllAsRead)
			notifGroup.PATCH("/:id/read", notificationHandler.MarkAsRead)
		}
	}

	return r
}

func splitCSV(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
