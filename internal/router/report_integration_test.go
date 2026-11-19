package router_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"server-room-auth/internal/config"
	"server-room-auth/internal/handler"
	"server-room-auth/internal/repository"
	"server-room-auth/internal/router"
	"server-room-auth/internal/service"
	"server-room-auth/pkg/database"
	"server-room-auth/pkg/jwt"

	"github.com/gin-gonic/gin"
)

func initReportIntegrationEnv(t *testing.T) *gin.Engine {
	gin.SetMode(gin.TestMode)
	config.LoadConfig()
	jwt.InitJWTSecret("test-secret-key-1234567890123456")
	database.InitDB()
	if database.DB == nil {
		t.Skip("Database tidak tersedia, lewati pengujian integrasi report")
	}

	userRepo := repository.NewUserRepository()
	auditLogRepo := repository.NewAuditLogRepository(database.DB)
	auditLogService := service.NewAuditLogService(auditLogRepo, userRepo)
	auditLogHandler := handler.NewAuditLogHandler(auditLogService)
	authService := service.NewAuthService(userRepo)
	authHandler := handler.NewAuthHandler(authService, auditLogService)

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

	reportRepo := repository.NewReportRepository(database.DB)
	reportService := service.NewReportService(reportRepo, sensorService)
	reportHandler := handler.NewReportHandler(reportService)

	r := router.SetupRouter(authHandler, sensorHandler, accessLogHandler, userHandler, helpdeskHandler, auditLogHandler, auditLogService, reportHandler)
	return r
}

func TestReportAPI_IntegrationStatistics(t *testing.T) {
	r := initReportIntegrationEnv(t)
	authHeader := getAuthHeader("Super Admin")

	req, _ := http.NewRequest(http.MethodGet, "/api/secure/report/statistics", nil)
	req.Header.Set("Authorization", authHeader)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/secure/report/statistics status code salah: %d, body: %s", w.Code, w.Body.String())
	}

	var res struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
		Data    struct {
			TicketDistribution struct {
				TotalTickets int64                                 `json:"total_tickets"`
				Items        []repository.IncidentDistributionItem `json:"items"`
			} `json:"ticket_distribution"`
			ConditionDistribution struct {
				TotalRecords int64                                  `json:"total_records"`
				Items        []repository.ConditionDistributionItem `json:"items"`
			} `json:"condition_distribution"`
		} `json:"data"`
	}

	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("Gagal unmarshal response JSON: %v", err)
	}

	if !res.Success {
		t.Errorf("Response success harus true, didapat: %v", res.Success)
	}

	if len(res.Data.TicketDistribution.Items) != 9 {
		t.Errorf("Jumlah sensor di distribusi tiket harus 9, didapat: %d", len(res.Data.TicketDistribution.Items))
	}

	if len(res.Data.ConditionDistribution.Items) != 4 {
		t.Errorf("Jumlah kategori kondisi sensor harus 4, didapat: %d", len(res.Data.ConditionDistribution.Items))
	}
}

func TestReportAPI_IntegrationExportPNGOnly(t *testing.T) {
	r := initReportIntegrationEnv(t)
	authHeader := getAuthHeader("IT Support")

	// 1. Ekspor PNG (Wajib Berhasil)
	reqPng, _ := http.NewRequest(http.MethodGet, "/api/secure/report/export?format=png", nil)
	reqPng.Header.Set("Authorization", authHeader)
	wPng := httptest.NewRecorder()
	r.ServeHTTP(wPng, reqPng)

	if wPng.Code != http.StatusOK {
		t.Errorf("Ekspor PNG gagal dengan status %d", wPng.Code)
	}
	if wPng.Header().Get("Content-Type") != "image/png" {
		t.Errorf("Content-Type PNG salah: %s", wPng.Header().Get("Content-Type"))
	}

	// 2. Ekspor XLSX & PDF (Wajib Ditolak 400 Bad Request)
	for _, invalidFmt := range []string{"xlsx", "pdf"} {
		reqInv, _ := http.NewRequest(http.MethodGet, "/api/secure/report/export?format="+invalidFmt, nil)
		reqInv.Header.Set("Authorization", authHeader)
		wInv := httptest.NewRecorder()
		r.ServeHTTP(wInv, reqInv)
		if wInv.Code != http.StatusBadRequest {
			t.Errorf("Ekspor Report format %s wajib ditolak 400, didapat %d", invalidFmt, wInv.Code)
		}
	}
}
