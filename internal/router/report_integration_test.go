package router_test

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"server-room-auth/internal/config"
	"server-room-auth/internal/handler"
	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"
	"server-room-auth/internal/router"
	"server-room-auth/internal/service"
	"server-room-auth/pkg/database"
	"server-room-auth/pkg/jwt"

	"github.com/gin-gonic/gin"
	"github.com/xuri/excelize/v2"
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
		Success bool `json:"success"`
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

	// Database memiliki 16 tiket seeded
	if res.Data.TicketDistribution.TotalTickets < 16 {
		t.Errorf("Total tiket insiden di database minimal 16, didapat: %d", res.Data.TicketDistribution.TotalTickets)
	}

	// 9 sensor harus hadir di items
	if len(res.Data.TicketDistribution.Items) != 9 {
		t.Errorf("Jumlah sensor di distribusi tiket harus 9, didapat: %d", len(res.Data.TicketDistribution.Items))
	}

	// Distribusi kondisi sensor harus memuat 4 kategori
	if len(res.Data.ConditionDistribution.Items) != 4 {
		t.Errorf("Jumlah kategori kondisi sensor harus 4, didapat: %d", len(res.Data.ConditionDistribution.Items))
	}
}

func TestReportAPI_IntegrationExportXlsxAndPdf(t *testing.T) {
	r := initReportIntegrationEnv(t)
	authHeader := getAuthHeader("IT Support")

	// 1. Ekspor XLSX
	reqXlsx, _ := http.NewRequest(http.MethodGet, "/api/secure/report/export?format=xlsx", nil)
	reqXlsx.Header.Set("Authorization", authHeader)
	wXlsx := httptest.NewRecorder()
	r.ServeHTTP(wXlsx, reqXlsx)

	if wXlsx.Code != http.StatusOK {
		t.Errorf("Ekspor XLSX gagal dengan status %d", wXlsx.Code)
	}
	if !strings.Contains(wXlsx.Header().Get("Content-Type"), "spreadsheetml") {
		t.Errorf("Content-Type XLSX salah: %s", wXlsx.Header().Get("Content-Type"))
	}

	// 2. Ekspor PDF
	reqPdf, _ := http.NewRequest(http.MethodGet, "/api/secure/report/export?format=pdf", nil)
	reqPdf.Header.Set("Authorization", authHeader)
	wPdf := httptest.NewRecorder()
	r.ServeHTTP(wPdf, reqPdf)

	if wPdf.Code != http.StatusOK {
		t.Errorf("Ekspor PDF gagal dengan status %d", wPdf.Code)
	}
	if wPdf.Header().Get("Content-Type") != "application/pdf" {
		t.Errorf("Content-Type PDF salah: %s", wPdf.Header().Get("Content-Type"))
	}
}

func TestReportAPI_IntegrationImportRoundtrip(t *testing.T) {
	r := initReportIntegrationEnv(t)
	authHeader := getAuthHeader("Super Admin")

	// Buat berkas excel simulasi upload
	f := excelize.NewFile()
	sheet := "Rincian Tiket Insiden"
	f.SetSheetName("Sheet1", sheet)

	headers := []string{"No", "Nomor Tiket", "Waktu Insiden", "Kode Sensor", "Nama Sensor", "Tingkat Bahaya", "Status", "Keterangan"}
	for i, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 15)
		f.SetCellValue(sheet, cell, h)
	}

	testTicketNo := "TKT-TEST-INTEG-99"
	// Hapus jika sudah ada sebelumnya
	database.DB.Where("ticket_number = ?", testTicketNo).Delete(&model.HelpdeskTicket{})
	defer database.DB.Where("ticket_number = ?", testTicketNo).Delete(&model.HelpdeskTicket{})

	f.SetCellValue(sheet, "A16", 1)
	f.SetCellValue(sheet, "B16", testTicketNo)
	f.SetCellValue(sheet, "C16", "16/11/2026 12:00:00")
	f.SetCellValue(sheet, "D16", "SHU-01")
	f.SetCellValue(sheet, "E16", "Suhu Ruang Server")
	f.SetCellValue(sheet, "F16", "Kritis")
	f.SetCellValue(sheet, "G16", "Selesai")
	f.SetCellValue(sheet, "H16", "Perbaikan AC integrasi report")

	buf, _ := f.WriteToBuffer()

	// 1. Upload pertama -> harus imported = 1
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, _ := writer.CreateFormFile("file", "laporan_insiden.xlsx")
	_, _ = part.Write(buf.Bytes())
	_ = writer.Close()

	req, _ := http.NewRequest(http.MethodPost, "/api/secure/report/import", &body)
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", writer.FormDataContentType())

	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("POST /api/secure/report/import gagal status %d: %s", w.Code, w.Body.String())
	}

	var res struct {
		Success bool `json:"success"`
		Data    struct {
			TotalRecords    int64 `json:"total_records"`
			ImportedRecords int64 `json:"imported_records"`
			SkippedRecords  int64 `json:"skipped_records"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &res)

	if res.Data.ImportedRecords != 1 {
		t.Errorf("Imported records pertama harus 1, didapat: %d", res.Data.ImportedRecords)
	}

	// 2. Upload kedua dengan berkas yang sama -> harus idempotent (skipped = 1, imported = 0)
	var body2 bytes.Buffer
	writer2 := multipart.NewWriter(&body2)
	part2, _ := writer2.CreateFormFile("file", "laporan_insiden.xlsx")
	_, _ = part2.Write(buf.Bytes())
	_ = writer2.Close()

	req2, _ := http.NewRequest(http.MethodPost, "/api/secure/report/import", &body2)
	req2.Header.Set("Authorization", authHeader)
	req2.Header.Set("Content-Type", writer2.FormDataContentType())

	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req2)

	var res2 struct {
		Success bool `json:"success"`
		Data    struct {
			TotalRecords    int64 `json:"total_records"`
			ImportedRecords int64 `json:"imported_records"`
			SkippedRecords  int64 `json:"skipped_records"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w2.Body.Bytes(), &res2)

	if res2.Data.SkippedRecords != 1 {
		t.Errorf("Upload kedua harus skip tiket duplikat (skipped=1), didapat: %d", res2.Data.SkippedRecords)
	}
	if res2.Data.ImportedRecords != 0 {
		t.Errorf("Upload kedua tidak boleh mengimpor ulang (imported=0), didapat: %d", res2.Data.ImportedRecords)
	}
}
