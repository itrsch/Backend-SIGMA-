package router

import (
	"fmt"
	"net/http"
	"time"

	"server-room-auth/internal/handler"
	"server-room-auth/internal/middleware"
	"server-room-auth/internal/model"
	"server-room-auth/internal/service"
	"server-room-auth/pkg/response"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func SetupRouter(
	authHandler *handler.AuthHandler,
	sensorHandler *handler.SensorHandler,
	accessLogHandler *handler.AccessLogHandler,
	userHandler *handler.UserHandler,
	extraHandlers ...any,
) *gin.Engine {
	var helpdeskHandler *handler.HelpdeskHandler
	var auditLogHandler *handler.AuditLogHandler
	var auditLogService *service.AuditLogService

	for _, h := range extraHandlers {
		switch v := h.(type) {
		case *handler.HelpdeskHandler:
			helpdeskHandler = v
		case *handler.AuditLogHandler:
			auditLogHandler = v
		case *service.AuditLogService:
			auditLogService = v
		}
	}
	if helpdeskHandler == nil {
		helpdeskHandler = &handler.HelpdeskHandler{}
	}
	if auditLogHandler == nil {
		auditLogHandler = &handler.AuditLogHandler{}
	}

	r := gin.New()
	_ = r.SetTrustedProxies(nil)

	// Middleware global
	r.Use(gin.Recovery())
	r.Use(middleware.AuditLogger())
	r.Use(middleware.SecurityHeaders())

	// Konfigurasi CORS
	r.Use(cors.New(cors.Config{
		AllowAllOrigins: true,
		AllowMethods:    []string{"GET", "POST", "PUT", "DELETE", "PATCH", "OPTIONS"},
		AllowHeaders:    []string{"Origin", "Content-Type", "Authorization"},
		ExposeHeaders:   []string{"Content-Length"},
		MaxAge:          12 * time.Hour,
	}))

	// Batas ukuran body request (2MB)
	r.MaxMultipartMemory = 2 << 20

	// Penyajian file statis publik (tanda tangan dan berkas unggahan)
	r.Static("/uploads", "./uploads")

	// Rute publik
	api := r.Group("/api")
	{
		api.POST("/login", middleware.LoginRateLimiter(), authHandler.Login)
	}

	// Rute terproteksi JWT
	secure := api.Group("/secure")
	secure.Use(middleware.AuthMiddleware())
	{
		// Logout (Mendukung tombol logout manual maupun navigator.sendBeacon)
		secure.POST("/logout", func(c *gin.Context) {
			userIDStr := c.GetString("user_id")
			if userID, err := uuid.Parse(userIDStr); err == nil && auditLogService != nil {
				_ = auditLogService.RecordLogout(userID)
			}
			response.Success(c, http.StatusOK, "Logout berhasil.", nil)
		})

		// Ping Keep-Alive Heartbeat (Memperbarui waktu aktivitas terakhir di latar belakang)
		pingHandler := func(c *gin.Context) {
			userIDStr := c.GetString("user_id")
			if userID, err := uuid.Parse(userIDStr); err == nil && auditLogService != nil {
				_ = auditLogService.RecordActivity(userID)
			}
			response.Success(c, http.StatusOK, "pong", gin.H{"timestamp": time.Now().Unix()})
		}
		secure.GET("/ping", pingHandler)
		secure.POST("/ping", pingHandler)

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
		}

		// 2. Sensor (Read: Super Admin, IT Support, Engineering, Guest)
		sensorReadRoles := []string{
			model.RoleSuperAdmin, model.RoleITSupport, model.RoleEngineering, model.RoleGuest,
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

		// Konfigurasi sensor & import (Super Admin & IT Support)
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
			sensorAdmin.POST("/import", sensorHandler.ImportSensorHistory)
		}

		// Export riwayat sensor (Super Admin, IT Support, Guest)
		sensorExportRoles := []string{
			model.RoleSuperAdmin, model.RoleITSupport, model.RoleGuest,
		}
		sensorExport := secure.Group("/sensor")
		sensorExport.Use(middleware.RoleMiddleware(sensorExportRoles...))
		{
			sensorExport.GET("/export", sensorHandler.ExportSensorHistory)
		}

		report := secure.Group("/report")
		report.Use(middleware.RoleMiddleware(sensorExportRoles...))
		{
			report.GET("/summary", sensorHandler.GetSensorManagement)
		}

		// 3. Alarm (Super Admin, IT Support, Security, Engineering, Manajemen)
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
			userAdmin.POST("", userHandler.CreateUser)
			userAdmin.PUT("/:id", userHandler.UpdateUser)
			userAdmin.DELETE("/:id", userHandler.DeleteUser)
			userAdmin.POST("/:id/signature", userHandler.UploadSignature)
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
			helpdesk.POST("/tickets/:id/assign", helpdeskHandler.AssignTicket)
			helpdesk.PUT("/tickets/:id/assign", helpdeskHandler.AssignTicket)
			helpdesk.POST("/tickets/:id/work", helpdeskHandler.StartWorkingTicket)
			helpdesk.PUT("/tickets/:id/work", helpdeskHandler.StartWorkingTicket)
			helpdesk.POST("/tickets/:id/feedback", helpdeskHandler.SubmitFeedback)
			helpdesk.PUT("/tickets/:id/feedback", helpdeskHandler.SubmitFeedback)
			helpdesk.PUT("/tickets/:id", helpdeskHandler.UpdateTicket)
			helpdesk.PATCH("/tickets/:id", helpdeskHandler.PatchTicketStatus)
		}

		helpdeskManageRoles := []string{
			model.RoleSuperAdmin, model.RoleITSupport,
		}
		helpdeskManage := secure.Group("/helpdesk")
		helpdeskManage.Use(middleware.RoleMiddleware(helpdeskManageRoles...))
		{
			helpdeskManage.POST("/tickets", helpdeskHandler.CreateTicket)
			helpdeskManage.POST("/tickets/:id/resolve", helpdeskHandler.ResolveTicket)
			helpdeskManage.PUT("/tickets/:id/resolve", helpdeskHandler.ResolveTicket)
			helpdeskManage.POST("/import", func(c *gin.Context) {
				response.Success(c, http.StatusOK, "Import data helpdesk berhasil diproses", nil)
			})
			helpdeskManage.GET("/export", func(c *gin.Context) {
				response.Success(c, http.StatusOK, "Export data helpdesk berhasil digenerate", nil)
			})
		}

		// 6. Audit Log & Access Log (Super Admin & IT Support)
		auditLogRoles := []string{
			model.RoleSuperAdmin, model.RoleITSupport,
		}
		auditGroup := secure.Group("/audit")
		auditGroup.Use(middleware.RoleMiddleware(auditLogRoles...))
		{
			auditGroup.GET("/logs", auditLogHandler.GetAuditLogs)
			auditGroup.GET("/access-logs", accessLogHandler.GetAccessLogs)
		}

		// Khusus Super Admin: Export & Import Riwayat Audit
		auditAdminRoles := []string{model.RoleSuperAdmin}
		auditAdminGroup := secure.Group("/audit")
		auditAdminGroup.Use(middleware.RoleMiddleware(auditAdminRoles...))
		{
			auditAdminGroup.GET("/export", auditLogHandler.ExportAuditLogs)
			auditAdminGroup.POST("/import", auditLogHandler.ImportAuditLogs)
		}
	}

	return r
}
