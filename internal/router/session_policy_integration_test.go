package router_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"server-room-auth/internal/config"
	"server-room-auth/internal/handler"
	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"
	"server-room-auth/internal/router"
	"server-room-auth/internal/service"
	"server-room-auth/pkg/database"
	"server-room-auth/pkg/jwt"
	"server-room-auth/pkg/utils"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func initSessionIntegrationEnv(t *testing.T) (*gin.Engine, *gorm.DB, *service.AuditLogService, *repository.AuditLogRepository) {
	gin.SetMode(gin.TestMode)
	config.LoadConfig()
	jwt.InitJWTSecret("test-secret-key-1234567890123456")
	database.InitDB()
	if database.DB == nil {
		t.Skip("Database tidak tersedia, lewati pengujian integrasi sesi")
	}

	userRepo := repository.NewUserRepository()
	auditLogRepo := repository.NewAuditLogRepository(database.DB)
	auditLogService := service.NewAuditLogService(auditLogRepo, userRepo)
	authService := service.NewAuthService(userRepo)
	authHandler := handler.NewAuthHandler(authService, auditLogService)

	sensorRepo := repository.NewSensorRepository(database.DB)
	sensorService := service.NewSensorService(sensorRepo)
	sensorHandler := handler.NewSensorHandler(sensorService)

	accessLogRepo := repository.NewAccessLogRepository(database.DB)
	accessLogService := service.NewAccessLogService(accessLogRepo)
	accessLogHandler := handler.NewAccessLogHandler(accessLogService)

	userService := service.NewUserService(userRepo)
	userHandler := handler.NewUserHandler(userService)

	r := router.SetupRouter(authHandler, sensorHandler, accessLogHandler, userHandler, auditLogService)
	return r, database.DB, auditLogService, auditLogRepo
}

func createTestUser(t *testing.T, db *gorm.DB, nik, password, role string) model.User {
	db.Where("nik = ?", nik).Delete(&model.User{})

	hash, err := utils.HashPassword(password)
	if err != nil {
		t.Fatalf("Gagal hash password: %v", err)
	}

	u := model.User{
		ID:           uuid.New(),
		NIK:          nik,
		Nama:         "Test User " + nik,
		Role:         role,
		PasswordHash: hash,
		IsActive:     true,
	}
	if err := db.Create(&u).Error; err != nil {
		t.Fatalf("Gagal membuat user test: %v", err)
	}
	return u
}

func cleanupTestUser(db *gorm.DB, userID uuid.UUID, nik string) {
	db.Where("user_id = ?", userID).Delete(&model.AuditLog{})
	db.Where("nik = ?", nik).Delete(&model.User{})
}

func performLogin(r *gin.Engine, nik, password, ip string) (int, string, string, map[string]interface{}) {
	payload, _ := json.Marshal(map[string]string{
		"nik":      nik,
		"password": password,
	})
	req, _ := http.NewRequest(http.MethodPost, "/api/login", bytes.NewBuffer(payload))
	req.Header.Set("Content-Type", "application/json")
	if ip != "" {
		req.Header.Set("X-Forwarded-For", ip)
		req.RemoteAddr = ip + ":12345"
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	var res map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &res)

	token := ""
	if data, ok := res["data"].(map[string]interface{}); ok {
		if t, ok := data["token"].(string); ok {
			token = t
		}
	}
	errorCode, _ := res["error_code"].(string)

	return w.Code, token, errorCode, res
}

func performAuthRequest(r *gin.Engine, method, path, token, ip string, body interface{}) (int, map[string]interface{}) {
	var bodyBuf *bytes.Buffer
	if body != nil {
		b, _ := json.Marshal(body)
		bodyBuf = bytes.NewBuffer(b)
	} else {
		bodyBuf = bytes.NewBuffer(nil)
	}

	req, _ := http.NewRequest(method, path, bodyBuf)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if ip != "" {
		req.Header.Set("X-Forwarded-For", ip)
		req.RemoteAddr = ip + ":12345"
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	var res map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &res)
	return w.Code, res
}

// 1. Login A lalu login B pada akun sama: token A mendapat 401 ERR_SESSION_CLOSED, token B tetap diterima.
func TestSingleActiveSession_LoginAThenLoginB(t *testing.T) {
	r, db, _, _ := initSessionIntegrationEnv(t)
	user := createTestUser(t, db, "test.session.seq", "Password123!", model.RoleITSupport)
	defer cleanupTestUser(db, user.ID, user.NIK)

	// Login A
	codeA, tokenA, _, _ := performLogin(r, user.NIK, "Password123!", "192.168.10.1")
	if codeA != http.StatusOK || tokenA == "" {
		t.Fatalf("Login A gagal: code=%d", codeA)
	}

	// Token A harus dapat mengakses rute terproteksi
	codeCheckA, _ := performAuthRequest(r, http.MethodGet, "/api/secure/dashboard/status", tokenA, "192.168.10.1", nil)
	if codeCheckA != http.StatusOK {
		t.Fatalf("Token A seharusnya dapat mengakses rute, didapat: %d", codeCheckA)
	}

	// Login B (incognito / tab baru dengan sesi baru)
	codeB, tokenB, _, _ := performLogin(r, user.NIK, "Password123!", "192.168.10.2")
	if codeB != http.StatusOK || tokenB == "" {
		t.Fatalf("Login B gagal: code=%d", codeB)
	}

	// Token A sekarang HARUS ditolak dengan 401 ERR_SESSION_CLOSED
	codeRecheckA, resA := performAuthRequest(r, http.MethodGet, "/api/secure/dashboard/status", tokenA, "192.168.10.1", nil)
	if codeRecheckA != http.StatusUnauthorized {
		t.Errorf("Token A harus ditolak HTTP 401 setelah Login B, didapat: %d", codeRecheckA)
	}
	if resA["error_code"] != "ERR_SESSION_CLOSED" {
		t.Errorf("Token A harus mengembalikan error_code ERR_SESSION_CLOSED, didapat: %v", resA["error_code"])
	}

	// Token B tetap valid dan diterima
	codeCheckB, _ := performAuthRequest(r, http.MethodGet, "/api/secure/dashboard/status", tokenB, "192.168.10.2", nil)
	if codeCheckB != http.StatusOK {
		t.Errorf("Token B harus tetap diterima HTTP 200, didapat: %d", codeCheckB)
	}

	// Verifikasi di database: hanya ada 1 sesi aktif (logout_at IS NULL)
	var activeCount int64
	db.Model(&model.AuditLog{}).Where("user_id = ? AND logout_at IS NULL", user.ID).Count(&activeCount)
	if activeCount != 1 {
		t.Errorf("Database harus memiliki tepat 1 sesi aktif, ditemukan: %d", activeCount)
	}

	// Sesi sebelumnya harus memiliki logout_at
	var closedCount int64
	db.Model(&model.AuditLog{}).Where("user_id = ? AND logout_at IS NOT NULL", user.ID).Count(&closedCount)
	if closedCount < 1 {
		t.Errorf("Sesi sebelumnya harus sudah ditutup (logout_at IS NOT NULL), ditemukan: %d", closedCount)
	}
}

// 2. Login bersamaan pada akun sama: hanya satu sesi aktif tersisa.
func TestSingleActiveSession_ConcurrentLogins(t *testing.T) {
	r, db, _, _ := initSessionIntegrationEnv(t)
	user := createTestUser(t, db, "test.session.concurrent", "Password123!", model.RoleSuperAdmin)
	defer cleanupTestUser(db, user.ID, user.NIK)

	concurrency := 10
	var wg sync.WaitGroup
	tokens := make([]string, concurrency)
	statusCodes := make([]int, concurrency)

	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			ip := fmt.Sprintf("192.168.20.%d", 10+idx)
			code, tok, _, _ := performLogin(r, user.NIK, "Password123!", ip)
			tokens[idx] = tok
			statusCodes[idx] = code
		}(i)
	}
	wg.Wait()

	// Seluruh request login harus berhasil secara serial/transaksional
	for i, code := range statusCodes {
		if code != http.StatusOK {
			t.Errorf("Login paralel idx %d gagal dengan status: %d", i, code)
		}
	}

	// Database HARUS TEPAT memiliki 1 sesi aktif
	var activeCount int64
	db.Model(&model.AuditLog{}).Where("user_id = ? AND logout_at IS NULL", user.ID).Count(&activeCount)
	if activeCount != 1 {
		t.Fatalf("Setelah %d login bersamaan, tepat 1 sesi aktif harus tersisa di DB! Ditemukan: %d", concurrency, activeCount)
	}

	// Cari tahu berapa token yang masih valid vs ditutup
	var validCount, closedCount int
	for _, tok := range tokens {
		if tok == "" {
			continue
		}
		code, res := performAuthRequest(r, http.MethodGet, "/api/secure/dashboard/status", tok, "", nil)
		if code == http.StatusOK {
			validCount++
		} else if code == http.StatusUnauthorized && res["error_code"] == "ERR_SESSION_CLOSED" {
			closedCount++
		}
	}

	if validCount != 1 {
		t.Errorf("Tepat 1 token login terakhir yang harus valid, didapat: %d valid", validCount)
	}
	if closedCount != concurrency-1 {
		t.Errorf("Tepat %d token sebelumnya harus ditolak ERR_SESSION_CLOSED, didapat: %d", concurrency-1, closedCount)
	}
}

// 3. Login akun berbeda tidak saling menutup sesi.
func TestSingleActiveSession_DifferentUsersDoNotInterfere(t *testing.T) {
	r, db, _, _ := initSessionIntegrationEnv(t)
	user1 := createTestUser(t, db, "test.session.diff1", "Password123!", model.RoleITSupport)
	defer cleanupTestUser(db, user1.ID, user1.NIK)
	user2 := createTestUser(t, db, "test.session.diff2", "Password123!", model.RoleEngineering)
	defer cleanupTestUser(db, user2.ID, user2.NIK)

	code1, token1, _, _ := performLogin(r, user1.NIK, "Password123!", "192.168.30.1")
	code2, token2, _, _ := performLogin(r, user2.NIK, "Password123!", "192.168.30.2")

	if code1 != http.StatusOK || code2 != http.StatusOK {
		t.Fatalf("Login gagal: user1=%d, user2=%d", code1, code2)
	}

	// Kedua token harus tetap dapat mengakses API tanpa saling menutup
	c1, _ := performAuthRequest(r, http.MethodGet, "/api/secure/dashboard/status", token1, "192.168.30.1", nil)
	c2, _ := performAuthRequest(r, http.MethodGet, "/api/secure/dashboard/status", token2, "192.168.30.2", nil)

	if c1 != http.StatusOK {
		t.Errorf("Token user 1 harus tetap aktif (200 OK), didapat: %d", c1)
	}
	if c2 != http.StatusOK {
		t.Errorf("Token user 2 harus tetap aktif (200 OK), didapat: %d", c2)
	}
}

// 4. Password salah tidak menutup sesi aktif.
func TestSingleActiveSession_WrongPasswordDoesNotCloseActiveSession(t *testing.T) {
	r, db, _, _ := initSessionIntegrationEnv(t)
	user := createTestUser(t, db, "test.session.wrongpass", "Password123!", model.RoleSecurity)
	defer cleanupTestUser(db, user.ID, user.NIK)

	// Login valid awal
	codeInit, tokenInit, _, _ := performLogin(r, user.NIK, "Password123!", "192.168.40.1")
	if codeInit != http.StatusOK {
		t.Fatalf("Login awal gagal: %d", codeInit)
	}

	// Percobaan login dengan password salah
	codeFailed, _, errCode, _ := performLogin(r, user.NIK, "WrongPassword999!", "192.168.40.99")
	if codeFailed != http.StatusUnauthorized {
		t.Errorf("Password salah harus ditolak 401, didapat: %d", codeFailed)
	}
	if errCode != "ERR_AUTH_FAILED" {
		t.Errorf("Error code harus ERR_AUTH_FAILED, didapat: %s", errCode)
	}

	// Sesi token awal HARUS TETAP AKTIF dan tidak tertutup
	codeCheck, _ := performAuthRequest(r, http.MethodGet, "/api/secure/dashboard/status", tokenInit, "192.168.40.1", nil)
	if codeCheck != http.StatusOK {
		t.Errorf("Sesi awal harus tetap aktif setelah ada percobaan password salah, didapat: %d", codeCheck)
	}

	var activeCount int64
	db.Model(&model.AuditLog{}).Where("user_id = ? AND logout_at IS NULL", user.ID).Count(&activeCount)
	if activeCount != 1 {
		t.Errorf("Sesi aktif harus tetap 1 di database, ditemukan: %d", activeCount)
	}
}

// 5. Beberapa tab dengan token sama tetap diterima (Heartbeat & F5 Refresh).
func TestSingleActiveSession_MultipleTabsWithSameToken(t *testing.T) {
	r, db, _, _ := initSessionIntegrationEnv(t)
	user := createTestUser(t, db, "test.session.multitab", "Password123!", model.RoleManajemen)
	defer cleanupTestUser(db, user.ID, user.NIK)

	_, token, _, _ := performLogin(r, user.NIK, "Password123!", "192.168.50.1")

	tab1 := uuid.New().String()
	tab2 := uuid.New().String()

	// Tab 1 mengirim heartbeat ping
	codePing1, resPing1 := performAuthRequest(r, http.MethodPost, "/api/secure/ping", token, "192.168.50.1", map[string]string{
		"tab_id": tab1,
	})
	if codePing1 != http.StatusOK || resPing1["message"] != "pong" {
		t.Errorf("Heartbeat Tab 1 gagal: code=%d, res=%v", codePing1, resPing1)
	}

	// Tab 2 mengirim heartbeat ping dengan token yang sama
	codePing2, resPing2 := performAuthRequest(r, http.MethodPost, "/api/secure/ping", token, "192.168.50.1", map[string]string{
		"tab_id": tab2,
	})
	if codePing2 != http.StatusOK || resPing2["message"] != "pong" {
		t.Errorf("Heartbeat Tab 2 gagal: code=%d, res=%v", codePing2, resPing2)
	}

	// Tab 1 melakukan F5 refresh (ping ulang)
	codePing1Refresh, _ := performAuthRequest(r, http.MethodPost, "/api/secure/ping", token, "192.168.50.1", map[string]string{
		"tab_id": tab1,
	})
	if codePing1Refresh != http.StatusOK {
		t.Errorf("Tab 1 setelah refresh harus tetap diterima, didapat: %d", codePing1Refresh)
	}

	// Rute biasa tetap diterima untuk kedua tab
	codeDash, _ := performAuthRequest(r, http.MethodGet, "/api/secure/dashboard/status", token, "192.168.50.1", nil)
	if codeDash != http.StatusOK {
		t.Errorf("Rute dashboard tetap dapat diakses: %d", codeDash)
	}
}

// 6. Heartbeat sesi lama tidak mengaktifkan kembali sesi yang sudah ditutup.
func TestSingleActiveSession_OldSessionHeartbeatCannotReactivate(t *testing.T) {
	r, db, _, _ := initSessionIntegrationEnv(t)
	user := createTestUser(t, db, "test.session.norevive", "Password123!", model.RoleITSupport)
	defer cleanupTestUser(db, user.ID, user.NIK)

	// Sesi A
	_, tokenA, _, _ := performLogin(r, user.NIK, "Password123!", "192.168.60.1")
	tabA := uuid.New().String()

	// Heartbeat sesi A awal -> berhasil
	codePingA, _ := performAuthRequest(r, http.MethodPost, "/api/secure/ping", tokenA, "192.168.60.1", map[string]string{
		"tab_id": tabA,
	})
	if codePingA != http.StatusOK {
		t.Fatalf("Heartbeat awal sesi A gagal: %d", codePingA)
	}

	// Sesi B login (menutup sesi A)
	_, tokenB, _, _ := performLogin(r, user.NIK, "Password123!", "192.168.60.2")
	if tokenB == "" {
		t.Fatalf("Login sesi B gagal")
	}

	// Sesi A mengirim heartbeat lagi -> HARUS DITOLAK 401 ERR_SESSION_CLOSED
	codePingAAfter, resPingA := performAuthRequest(r, http.MethodPost, "/api/secure/ping", tokenA, "192.168.60.1", map[string]string{
		"tab_id": tabA,
	})
	if codePingAAfter != http.StatusUnauthorized {
		t.Errorf("Heartbeat sesi lama harus ditolak 401, didapat: %d", codePingAAfter)
	}
	if resPingA["error_code"] != "ERR_SESSION_CLOSED" {
		t.Errorf("Error code heartbeat sesi lama harus ERR_SESSION_CLOSED, didapat: %v", resPingA["error_code"])
	}

	// Verifikasi di database: sesi A tetap tertutup (logout_at IS NOT NULL)
	claimsA, _ := jwt.ParseAndVerify(tokenA)
	jtiA, _ := claimsA["jti"].(string)

	var logA model.AuditLog
	if err := db.Where("session_jti = ?", jtiA).First(&logA).Error; err != nil {
		t.Fatalf("Gagal mencari audit log sesi A: %v", err)
	}
	if logA.LogoutAt == nil {
		t.Errorf("Sesi A tidak boleh dihidupkan kembali (logout_at wajib terisi), tetapi nil!")
	}
}

// 7. Kegagalan transaksi tidak meninggalkan perubahan sesi parsial (Atomicity).
func TestSingleActiveSession_TxFailureNoPartialChanges(t *testing.T) {
	_, db, _, repo := initSessionIntegrationEnv(t)
	user := createTestUser(t, db, "test.session.rollback", "Password123!", model.RoleITSupport)
	defer cleanupTestUser(db, user.ID, user.NIK)

	// Buat 1 sesi aktif yang sudah ada
	existingJTI := uuid.New().String()
	now := time.Now().Add(-10 * time.Minute)
	existingLog := model.AuditLog{
		ID:         uuid.New(),
		UserID:     &user.ID,
		SessionJTI: &existingJTI,
		Name:       user.Nama,
		NIK:        user.NIK,
		Role:       user.Role,
		IPAddress:  "192.168.70.1",
		LoginAt:    now,
		LogoutAt:   nil,
	}
	if err := db.Create(&existingLog).Error; err != nil {
		t.Fatalf("Gagal membuat sesi aktif existing: %v", err)
	}

	// Catat last_login awal pada user
	db.Model(&model.User{}).Where("id = ?", user.ID).Update("last_login", now)

	// Buat request login baru yang AKAN GAGAL transaksi (misal: ID duplikat yang melanggar primary key)
	newFailJTI := uuid.New().String()
	failingLog := &model.AuditLog{
		ID:         existingLog.ID, // DUPLIKAT PRIMARY KEY -> Pasti menyebabkan SQL Error di tx.Create!
		UserID:     &user.ID,
		SessionJTI: &newFailJTI,
		Name:       user.Nama,
		NIK:        user.NIK,
		Role:       user.Role,
		IPAddress:  "192.168.70.2",
	}

	loginTime := time.Now()
	err := repo.ReplaceActiveSessionTx(user.ID, failingLog, loginTime)
	if err == nil {
		t.Fatalf("ReplaceActiveSessionTx harus gagal karena primary key duplikat!")
	}

	// VERIFIKASI ROLLBACK MUTLAK:
	// 1. Sesi lama TIDAK BOLEH berubah (logout_at tetap NULL)
	var reloadedOldLog model.AuditLog
	db.Where("id = ?", existingLog.ID).First(&reloadedOldLog)
	if reloadedOldLog.LogoutAt != nil {
		t.Errorf("Sesi lama tidak boleh tertutup jika transaksi gagal (harus rollback), didapat logout_at: %v", reloadedOldLog.LogoutAt)
	}

	// 2. User last_login TIDAK BOLEH berubah ke loginTime baru
	var reloadedUser model.User
	db.Where("id = ?", user.ID).First(&reloadedUser)
	if reloadedUser.LastLogin != nil && reloadedUser.LastLogin.Equal(loginTime) {
		t.Errorf("last_login user tidak boleh berubah jika transaksi rollback!")
	}
}

// 8. Logout berulang tetap idempoten (HTTP 200 OK tanpa error).
func TestSingleActiveSession_RepeatedLogoutIsIdempotent(t *testing.T) {
	r, db, _, _ := initSessionIntegrationEnv(t)
	user := createTestUser(t, db, "test.session.idempotent", "Password123!", model.RoleGuest)
	defer cleanupTestUser(db, user.ID, user.NIK)

	_, token, _, _ := performLogin(r, user.NIK, "Password123!", "192.168.80.1")

	// Panggilan logout ke-1
	code1, res1 := performAuthRequest(r, http.MethodPost, "/api/secure/logout", token, "192.168.80.1", nil)
	if code1 != http.StatusOK {
		t.Errorf("Logout ke-1 harus berhasil (200 OK), didapat: %d", code1)
	}
	if res1["message"] != "Logout berhasil." {
		t.Errorf("Pesan logout ke-1 salah: %v", res1["message"])
	}

	// Panggilan logout ke-2 (idempoten)
	code2, res2 := performAuthRequest(r, http.MethodPost, "/api/secure/logout", token, "192.168.80.1", nil)
	if code2 != http.StatusOK {
		t.Errorf("Logout ke-2 harus tetap idempoten (200 OK), didapat: %d", code2)
	}
	if res2["message"] != "Logout berhasil." {
		t.Errorf("Pesan logout ke-2 salah: %v", res2["message"])
	}

	// Panggilan logout ke-3 (idempoten)
	code3, res3 := performAuthRequest(r, http.MethodPost, "/api/secure/logout", token, "192.168.80.1", nil)
	if code3 != http.StatusOK {
		t.Errorf("Logout ke-3 harus tetap idempoten (200 OK), didapat: %d", code3)
	}
	if res3["message"] != "Logout berhasil." {
		t.Errorf("Pesan logout ke-3 salah: %v", res3["message"])
	}

	// Namun rute reguler selain logout tetap ditolak dengan ERR_SESSION_CLOSED
	codeDash, resDash := performAuthRequest(r, http.MethodGet, "/api/secure/dashboard/status", token, "192.168.80.1", nil)
	if codeDash != http.StatusUnauthorized {
		t.Errorf("Setelah logout, akses endpoint lain harus ditolak 401, didapat: %d", codeDash)
	}
	if resDash["error_code"] != "ERR_SESSION_CLOSED" {
		t.Errorf("Error code harus ERR_SESSION_CLOSED, didapat: %v", resDash["error_code"])
	}
}
