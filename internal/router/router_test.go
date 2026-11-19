package router_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"server-room-auth/internal/handler"
	"server-room-auth/internal/router"
	"server-room-auth/internal/service"
	"server-room-auth/pkg/jwt"

	"github.com/gin-gonic/gin"
)

func setupTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	jwt.InitJWTSecret("test-secret-key-1234567890123456")
	reportService := service.NewReportService(nil, nil)
	reportHandler := handler.NewReportHandler(reportService)
	return router.SetupRouter(&handler.AuthHandler{}, &handler.SensorHandler{}, &handler.AccessLogHandler{}, &handler.UserHandler{}, reportHandler)
}

func getAuthHeader(role string) string {
	token, _ := jwt.GenerateJWT("test-nik", role)
	return "Bearer " + token
}

func TestRBACMatrix(t *testing.T) {
	r := setupTestRouter()

	tests := []struct {
		name           string
		method         string
		path           string
		role           string
		expectedStatus int
	}{
		// 1. Dashboard (All 6 roles)
		{"Dashboard Super Admin", "GET", "/api/secure/dashboard/status", "Super Admin", http.StatusOK},
		{"Dashboard IT Support", "GET", "/api/secure/dashboard/status", "IT Support", http.StatusOK},
		{"Dashboard Engineering", "GET", "/api/secure/dashboard/status", "Engineering", http.StatusOK},
		{"Dashboard Security", "GET", "/api/secure/dashboard/status", "Security", http.StatusOK},
		{"Dashboard Manajemen", "GET", "/api/secure/dashboard/status", "Manajemen", http.StatusOK},
		{"Dashboard Guest", "GET", "/api/secure/dashboard/status", "Guest", http.StatusOK},

		// 2. Sensor Read (Super Admin, IT Support, Engineering, Guest - Security & Manajemen Forbidden)
		{"Sensor Read Super Admin", "GET", "/api/secure/sensor/history", "Super Admin", http.StatusOK},
		{"Sensor Read IT Support", "GET", "/api/secure/sensor/history", "IT Support", http.StatusOK},
		{"Sensor Read Engineering", "GET", "/api/secure/sensor/history", "Engineering", http.StatusOK},
		{"Sensor Read Guest", "GET", "/api/secure/sensor/history", "Guest", http.StatusOK},
		{"Sensor Read Security Forbidden", "GET", "/api/secure/sensor/history", "Security", http.StatusForbidden},
		{"Sensor Read Manajemen Forbidden", "GET", "/api/secure/sensor/history", "Manajemen", http.StatusForbidden},

		// 2b. Sensor Management Read (Super Admin, IT Support, Engineering, Guest)
		{"Sensor Management Super Admin", "GET", "/api/secure/sensor/management", "Super Admin", http.StatusOK},
		{"Sensor Management IT Support", "GET", "/api/secure/sensor/management", "IT Support", http.StatusOK},
		{"Sensor Management Engineering", "GET", "/api/secure/sensor/management", "Engineering", http.StatusOK},
		{"Sensor Management Guest", "GET", "/api/secure/sensor/management", "Guest", http.StatusOK},
		{"Sensor Management Security Forbidden", "GET", "/api/secure/sensor/management", "Security", http.StatusForbidden},
		{"Sensor Management Manajemen Forbidden", "GET", "/api/secure/sensor/management", "Manajemen", http.StatusForbidden},

		// 3. Sensor Threshold / Config (Only Super Admin & IT Support - Engineering Forbidden)
		{"Sensor Config Super Admin", "POST", "/api/secure/sensor/threshold", "Super Admin", http.StatusOK},
		{"Sensor Config IT Support", "POST", "/api/secure/sensor/threshold", "IT Support", http.StatusOK},
		{"Sensor Config Engineering Forbidden", "POST", "/api/secure/sensor/threshold", "Engineering", http.StatusForbidden},
		{"Sensor Config Guest Forbidden", "POST", "/api/secure/sensor/threshold", "Guest", http.StatusForbidden},

		// 4. Alarm (Super Admin, IT Support, Security, Engineering, Manajemen - Guest Forbidden)
		{"Alarm Super Admin", "GET", "/api/secure/alarm/list", "Super Admin", http.StatusOK},
		{"Alarm Security", "GET", "/api/secure/alarm/list", "Security", http.StatusOK},
		{"Alarm Engineering", "GET", "/api/secure/alarm/list", "Engineering", http.StatusOK},
		{"Alarm Manajemen", "GET", "/api/secure/alarm/list", "Manajemen", http.StatusOK},
		{"Alarm Guest Forbidden", "GET", "/api/secure/alarm/list", "Guest", http.StatusForbidden},

		// 4b. Popup Alarm Kritis (Terbuka untuk seluruh role termasuk Guest)
		{"Alarm Popup Super Admin", "GET", "/api/secure/alarm/active-critical", "Super Admin", http.StatusOK},
		{"Alarm Popup IT Support", "GET", "/api/secure/alarm/active-critical", "IT Support", http.StatusOK},
		{"Alarm Popup Security", "GET", "/api/secure/alarm/active-critical", "Security", http.StatusOK},
		{"Alarm Popup Engineering", "GET", "/api/secure/alarm/active-critical", "Engineering", http.StatusOK},
		{"Alarm Popup Manajemen", "GET", "/api/secure/alarm/active-critical", "Manajemen", http.StatusOK},
		{"Alarm Popup Guest", "GET", "/api/secure/alarm/active-critical", "Guest", http.StatusOK},

		// 5. User Management:
		// - Melihat Data Pengguna & Detail (GET): Super Admin & IT Support
		// - Membuat, Mengubah, Menghapus Pengguna (POST, PUT, DELETE): Super Admin ONLY
		{"User View Super Admin", "GET", "/api/secure/users", "Super Admin", http.StatusOK},
		{"User View IT Support", "GET", "/api/secure/users", "IT Support", http.StatusOK},
		{"User View Engineering Forbidden", "GET", "/api/secure/users", "Engineering", http.StatusForbidden},
		{"User View Guest Forbidden", "GET", "/api/secure/users", "Guest", http.StatusForbidden},
		{"User Detail Super Admin", "GET", "/api/secure/users/test-id", "Super Admin", http.StatusOK},
		{"User Detail IT Support", "GET", "/api/secure/users/test-id", "IT Support", http.StatusOK},
		{"User Detail Guest Forbidden", "GET", "/api/secure/users/test-id", "Guest", http.StatusForbidden},
		{"User Create Super Admin", "POST", "/api/secure/users", "Super Admin", http.StatusCreated},
		{"User Create IT Support Forbidden", "POST", "/api/secure/users", "IT Support", http.StatusForbidden},
		{"User Create Security Forbidden", "POST", "/api/secure/users", "Security", http.StatusForbidden},
		{"User Create Guest Forbidden", "POST", "/api/secure/users", "Guest", http.StatusForbidden},
		{"User Update Super Admin", "PUT", "/api/secure/users/test-id", "Super Admin", http.StatusOK},
		{"User Update IT Support Forbidden", "PUT", "/api/secure/users/test-id", "IT Support", http.StatusForbidden},
		{"User Update Guest Forbidden", "PUT", "/api/secure/users/test-id", "Guest", http.StatusForbidden},
		{"User Delete Super Admin", "DELETE", "/api/secure/users/test-id", "Super Admin", http.StatusOK},
		{"User Delete IT Support Forbidden", "DELETE", "/api/secure/users/test-id", "IT Support", http.StatusForbidden},
		{"User Delete Guest Forbidden", "DELETE", "/api/secure/users/test-id", "Guest", http.StatusForbidden},

		// 6. Helpdesk View (Super Admin, IT Support, Security, Engineering, Manajemen - Guest Forbidden)
		{"Helpdesk View Manajemen", "GET", "/api/secure/helpdesk/tickets", "Manajemen", http.StatusOK},
		{"Helpdesk View Security", "GET", "/api/secure/helpdesk/tickets", "Security", http.StatusOK},
		{"Helpdesk View Guest Forbidden", "GET", "/api/secure/helpdesk/tickets", "Guest", http.StatusForbidden},

		// 7. Helpdesk Create (Super Admin, IT Support - Security & Engineering Forbidden)
		{"Helpdesk Create IT Support", "POST", "/api/secure/helpdesk/tickets", "IT Support", http.StatusCreated},
		{"Helpdesk Create Security Forbidden", "POST", "/api/secure/helpdesk/tickets", "Security", http.StatusForbidden},

		// 8. Helpdesk Feedback (Security, Engineering, Super Admin, IT Support - Guest Forbidden)
		{"Helpdesk Feedback Security Allowed", "POST", "/api/secure/helpdesk/tickets/test-id/feedback", "Security", http.StatusOK},
		{"Helpdesk Feedback Guest Forbidden", "POST", "/api/secure/helpdesk/tickets/test-id/feedback", "Guest", http.StatusForbidden},

		// 9. Helpdesk Resolve (Super Admin, IT Support - Security & Engineering Forbidden)
		{"Helpdesk Resolve IT Support Allowed", "POST", "/api/secure/helpdesk/tickets/test-id/resolve", "IT Support", http.StatusOK},
		{"Helpdesk Resolve Security Forbidden", "POST", "/api/secure/helpdesk/tickets/test-id/resolve", "Security", http.StatusForbidden},

		// 10. Audit Log (Super Admin, IT Support - Security & Engineering Forbidden)
		{"Audit Log Super Admin", "GET", "/api/secure/audit/logs", "Super Admin", http.StatusOK},
		{"Audit Log IT Support", "GET", "/api/secure/audit/logs", "IT Support", http.StatusOK},
		{"Audit Log Security Forbidden", "GET", "/api/secure/audit/logs", "Security", http.StatusForbidden},
		{"Audit Log Engineering Forbidden", "GET", "/api/secure/audit/logs", "Engineering", http.StatusForbidden},

		// 11. Zero-Import Policy & Audit Log Export Decommissioned (All return 404 Not Found)
		{"Audit Log Export Removed (404)", "GET", "/api/secure/audit/export", "Super Admin", http.StatusNotFound},
		{"Audit Log Import Removed (404)", "POST", "/api/secure/audit/import", "Super Admin", http.StatusNotFound},
		{"Sensor Import Removed (404)", "POST", "/api/secure/sensor/import", "Super Admin", http.StatusNotFound},
		{"Report Import Removed (404)", "POST", "/api/secure/report/import", "Super Admin", http.StatusNotFound},
		{"Helpdesk Import Removed (404)", "POST", "/api/secure/helpdesk/import", "Super Admin", http.StatusNotFound},

		// 12. Sensor Export Strict Format (ONLY pdf allowed; xlsx & excel rejected)
		{"Sensor Export Default PDF Super Admin", "GET", "/api/secure/sensor/export", "Super Admin", http.StatusOK},
		{"Sensor Export PDF Super Admin", "GET", "/api/secure/sensor/export?format=pdf", "Super Admin", http.StatusOK},
		{"Sensor Export XLSX Rejected", "GET", "/api/secure/sensor/export?format=xlsx", "Super Admin", http.StatusBadRequest},
		{"Sensor Export Invalid Format Rejected", "GET", "/api/secure/sensor/export?format=excel", "Super Admin", http.StatusBadRequest},

		// 12b. Helpdesk Export Strict Format (ONLY pdf allowed for Super Admin & IT Support)
		{"Helpdesk Export Default PDF Super Admin", "GET", "/api/secure/helpdesk/export", "Super Admin", http.StatusOK},
		{"Helpdesk Export PDF IT Support", "GET", "/api/secure/helpdesk/export?format=pdf", "IT Support", http.StatusOK},
		{"Helpdesk Export XLSX Rejected", "GET", "/api/secure/helpdesk/export?format=xlsx", "Super Admin", http.StatusBadRequest},
		{"Helpdesk Export Security Forbidden", "GET", "/api/secure/helpdesk/export", "Security", http.StatusForbidden},
		{"Helpdesk Export Guest Forbidden", "GET", "/api/secure/helpdesk/export", "Guest", http.StatusForbidden},

		// 13. Strict Role Matching: Invalid/old role must be rejected with 403
		{"Old Role Facility/Engineering is now strictly Rejected", "GET", "/api/secure/sensor/history", "Facility/Engineering", http.StatusForbidden},

		// 14. Session Lifecycle: Logout & Ping Keep-Alive Heartbeat
		{"Session Logout Super Admin", "POST", "/api/secure/logout", "Super Admin", http.StatusOK},
		{"Session Ping GET IT Support", "GET", "/api/secure/ping", "IT Support", http.StatusOK},
		{"Session Ping POST Security", "POST", "/api/secure/ping", "Security", http.StatusOK},

		// 15. Report Module (Hanya Super Admin & IT Support; Export HANYA PNG)
		{"Report Statistics Super Admin", "GET", "/api/secure/report/statistics", "Super Admin", http.StatusOK},
		{"Report Statistics IT Support", "GET", "/api/secure/report/statistics", "IT Support", http.StatusOK},
		{"Report Statistics Security Forbidden", "GET", "/api/secure/report/statistics", "Security", http.StatusForbidden},
		{"Report Statistics Engineering Forbidden", "GET", "/api/secure/report/statistics", "Engineering", http.StatusForbidden},
		{"Report Statistics Manajemen Forbidden", "GET", "/api/secure/report/statistics", "Manajemen", http.StatusForbidden},
		{"Report Statistics Guest Forbidden", "GET", "/api/secure/report/statistics", "Guest", http.StatusForbidden},

		{"Report Export Default PNG Super Admin", "GET", "/api/secure/report/export", "Super Admin", http.StatusOK},
		{"Report Export PNG IT Support", "GET", "/api/secure/report/export?format=png", "IT Support", http.StatusOK},
		{"Report Export XLSX Rejected", "GET", "/api/secure/report/export?format=xlsx", "Super Admin", http.StatusBadRequest},
		{"Report Export PDF Rejected", "GET", "/api/secure/report/export?format=pdf", "IT Support", http.StatusBadRequest},
		{"Report Export Security Forbidden", "GET", "/api/secure/report/export?format=png", "Security", http.StatusForbidden},
		{"Report Export Engineering Forbidden", "GET", "/api/secure/report/export?format=png", "Engineering", http.StatusForbidden},
		{"Report Export Manajemen Forbidden", "GET", "/api/secure/report/export?format=png", "Manajemen", http.StatusForbidden},
		{"Report Export Guest Forbidden", "GET", "/api/secure/report/export?format=png", "Guest", http.StatusForbidden},

		// 16. Server Access Module (History & Export: Super Admin ONLY; Active/Purpose: All except Guest)
		{"Server Access History Super Admin Allowed", "GET", "/api/secure/server-access/history", "Super Admin", http.StatusOK},
		{"Server Access History IT Support Forbidden", "GET", "/api/secure/server-access/history", "IT Support", http.StatusForbidden},
		{"Server Access History Engineering Forbidden", "GET", "/api/secure/server-access/history", "Engineering", http.StatusForbidden},
		{"Server Access History Security Forbidden", "GET", "/api/secure/server-access/history", "Security", http.StatusForbidden},
		{"Server Access History Manajemen Forbidden", "GET", "/api/secure/server-access/history", "Manajemen", http.StatusForbidden},
		{"Server Access History Guest Forbidden", "GET", "/api/secure/server-access/history", "Guest", http.StatusForbidden},

		{"Server Access Export Super Admin Allowed (XLSX)", "GET", "/api/secure/server-access/export?format=xlsx", "Super Admin", http.StatusOK},
		{"Server Access Export Super Admin Bad Format (PDF)", "GET", "/api/secure/server-access/export?format=pdf", "Super Admin", http.StatusBadRequest},
		{"Server Access Export IT Support Forbidden", "GET", "/api/secure/server-access/export?format=xlsx", "IT Support", http.StatusForbidden},
		{"Server Access Export Engineering Forbidden", "GET", "/api/secure/server-access/export?format=xlsx", "Engineering", http.StatusForbidden},
		{"Server Access Export Security Forbidden", "GET", "/api/secure/server-access/export?format=xlsx", "Security", http.StatusForbidden},
		{"Server Access Export Manajemen Forbidden", "GET", "/api/secure/server-access/export?format=xlsx", "Manajemen", http.StatusForbidden},
		{"Server Access Export Guest Forbidden", "GET", "/api/secure/server-access/export?format=xlsx", "Guest", http.StatusForbidden},

		{"Server Access Active Super Admin Allowed", "GET", "/api/secure/server-access/active", "Super Admin", http.StatusOK},
		{"Server Access Active IT Support Allowed", "GET", "/api/secure/server-access/active", "IT Support", http.StatusOK},
		{"Server Access Active Engineering Allowed", "GET", "/api/secure/server-access/active", "Engineering", http.StatusOK},
		{"Server Access Active Security Allowed", "GET", "/api/secure/server-access/active", "Security", http.StatusOK},
		{"Server Access Active Manajemen Allowed", "GET", "/api/secure/server-access/active", "Manajemen", http.StatusOK},
		{"Server Access Active Guest Forbidden", "GET", "/api/secure/server-access/active", "Guest", http.StatusForbidden},
		{"Server Access Purpose Guest Forbidden", "POST", "/api/secure/server-access/purpose", "Guest", http.StatusForbidden},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, _ := http.NewRequest(tt.method, tt.path, nil)
			req.Header.Set("Authorization", getAuthHeader(tt.role))

			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)

			if w.Code != tt.expectedStatus {
				t.Errorf("%s: Expected status %d, got %d", tt.name, tt.expectedStatus, w.Code)
			}
		})
	}
}

type mockSessionChecker struct {
	closedSessions map[string]bool
}

func (m *mockSessionChecker) IsSessionClosed(sessionJTI string) (bool, error) {
	if m == nil || m.closedSessions == nil {
		return false, nil
	}
	return m.closedSessions[sessionJTI], nil
}

func TestSessionPresenceAndLifecycleEndpoints(t *testing.T) {
	r := setupTestRouter()
	authHeader := getAuthHeader("Super Admin")

	// 1. POST /api/secure/ping dengan tab_id UUID valid -> 200 OK
	validBody := `{"tab_id":"550e8400-e29b-41d4-a716-446655440000"}`
	req, _ := http.NewRequest("POST", "/api/secure/ping", strings.NewReader(validBody))
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("POST /api/secure/ping valid tab_id expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// 2. POST /api/secure/ping dengan tab_id bukan UUID -> 400 Bad Request
	invalidBody := `{"tab_id":"bukan-uuid"}`
	req, _ = http.NewRequest("POST", "/api/secure/ping", strings.NewReader(invalidBody))
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("POST /api/secure/ping invalid tab_id expected 400, got %d: %s", w.Code, w.Body.String())
	}

	// 3. POST /api/secure/session/leave dengan tab_id UUID valid -> 200 OK
	req, _ = http.NewRequest("POST", "/api/secure/session/leave", strings.NewReader(validBody))
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("POST /api/secure/session/leave valid tab_id expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// 4. POST /api/secure/session/leave dengan tab_id bukan UUID -> 400 Bad Request
	req, _ = http.NewRequest("POST", "/api/secure/session/leave", strings.NewReader(invalidBody))
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("POST /api/secure/session/leave invalid tab_id expected 400, got %d: %s", w.Code, w.Body.String())
	}

	// 5. POST /api/secure/session/leave tanpa body -> 400 Bad Request
	req, _ = http.NewRequest("POST", "/api/secure/session/leave", strings.NewReader(`{}`))
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("POST /api/secure/session/leave empty body expected 400, got %d: %s", w.Code, w.Body.String())
	}

	// 6. POST /api/secure/logout idempoten (panggilan pertama & kedua tetap 200)
	for i := 1; i <= 2; i++ {
		req, _ = http.NewRequest("POST", "/api/secure/logout", nil)
		req.Header.Set("Authorization", authHeader)
		w = httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Errorf("POST /api/secure/logout iteration %d expected 200, got %d: %s", i, w.Code, w.Body.String())
		}
	}
}

func TestClosedSessionRejection(t *testing.T) {
	jwt.InitJWTSecret("test-secret-key-1234567890123456")
	closedJTI := "session-closed-123"
	token, err := jwt.GenerateJWTWithCustomJTI("12345", "Super Admin", closedJTI)
	if err != nil {
		t.Fatalf("failed to generate jwt: %v", err)
	}
	closedAuthHeader := "Bearer " + token

	checker := &mockSessionChecker{
		closedSessions: map[string]bool{
			closedJTI: true,
		},
	}

	r := router.SetupRouter(&handler.AuthHandler{}, &handler.SensorHandler{}, &handler.AccessLogHandler{}, &handler.UserHandler{}, checker)

	// 1. GET Dashboard pada sesi tertutup -> Wajib 401 Unauthorized
	req, _ := http.NewRequest("GET", "/api/secure/dashboard/status", nil)
	req.Header.Set("Authorization", closedAuthHeader)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("Closed session dashboard expected 401, got %d: %s", w.Code, w.Body.String())
	}

	// 2. POST Ping pada sesi tertutup -> Wajib 401 Unauthorized
	req, _ = http.NewRequest("POST", "/api/secure/ping", strings.NewReader(`{"tab_id":"550e8400-e29b-41d4-a716-446655440000"}`))
	req.Header.Set("Authorization", closedAuthHeader)
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("Closed session ping expected 401, got %d: %s", w.Code, w.Body.String())
	}

	// 3. POST Leave pada sesi tertutup -> Wajib 401 Unauthorized
	req, _ = http.NewRequest("POST", "/api/secure/session/leave", strings.NewReader(`{"tab_id":"550e8400-e29b-41d4-a716-446655440000"}`))
	req.Header.Set("Authorization", closedAuthHeader)
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("Closed session leave expected 401, got %d: %s", w.Code, w.Body.String())
	}

	// 4. POST Logout pada sesi tertutup -> Pengecualian Idempoten (Tetap 200 OK)
	req, _ = http.NewRequest("POST", "/api/secure/logout", nil)
	req.Header.Set("Authorization", closedAuthHeader)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("Closed session logout exception expected 200, got %d: %s", w.Code, w.Body.String())
	}
}
