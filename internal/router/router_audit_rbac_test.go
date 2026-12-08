package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"server-room-auth/internal/config"
	"server-room-auth/internal/handler"
	"server-room-auth/internal/model"
	"server-room-auth/internal/service"
	"server-room-auth/pkg/jwt"

	"github.com/gin-gonic/gin"
)

func TestAuditLogsRBAC_SuperAdminOnly(t *testing.T) {
	gin.SetMode(gin.TestMode)

	origSecret := append([]byte(nil), jwt.JWTSecret...)
	t.Cleanup(func() {
		jwt.JWTSecret = origSecret
	})
	jwt.InitJWTSecret("test-secret-router-audit-rbac-0123456789")

	r := SetupRouter(nil, nil, nil)

	cases := []struct {
		role       string
		wantStatus int
	}{
		{role: model.RoleSuperAdmin, wantStatus: http.StatusOK},
		{role: model.RoleITSupport, wantStatus: http.StatusForbidden},
		{role: model.RoleSecurity, wantStatus: http.StatusForbidden},
		{role: model.RoleEngineering, wantStatus: http.StatusForbidden},
		{role: model.RoleManajemen, wantStatus: http.StatusForbidden},
		{role: model.RoleGuest, wantStatus: http.StatusForbidden},
	}

	for _, tc := range cases {
		t.Run(tc.role, func(t *testing.T) {
			token, err := jwt.GenerateJWT("10001", tc.role)
			if err != nil {
				t.Fatalf("gagal generate JWT untuk role %q: %v", tc.role, err)
			}

			req := httptest.NewRequest(http.MethodGet, "/api/secure/audit/logs", nil)
			req.Header.Set("Authorization", "Bearer "+token)
			req.RemoteAddr = "127.0.0.1:12345"

			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)

			if w.Code != tc.wantStatus {
				t.Fatalf("GET /api/secure/audit/logs untuk role %q = HTTP %d, diharapkan %d (body: %s)",
					tc.role, w.Code, tc.wantStatus, w.Body.String())
			}

			if tc.wantStatus == http.StatusForbidden {
				var body map[string]any
				if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
					t.Fatalf("gagal decode body 403: %v", err)
				}
				if body["error_code"] != "ERR_FORBIDDEN" {
					t.Errorf("error_code diharapkan ERR_FORBIDDEN, didapat %v", body["error_code"])
				}
			}
		})
	}
}

func TestServerAccessMonitorRoutes_IPAndStandby(t *testing.T) {
	gin.SetMode(gin.TestMode)

	origIPs := config.AppConfig.ServerAccessMonitorAllowedIPs
	t.Cleanup(func() {
		config.AppConfig.ServerAccessMonitorAllowedIPs = origIPs
	})

	config.AppConfig.ServerAccessMonitorAllowedIPs = "127.0.0.1"

	svc := service.NewServerAccessService(nil)
	saHandler := handler.NewServerAccessHandler(svc)
	r := SetupRouter(nil, nil, nil, saHandler)

	// 1. IP di luar allowlist -> 403
	reqBadIP := httptest.NewRequest(http.MethodGet, "/api/server-access/monitor/pending", nil)
	reqBadIP.RemoteAddr = "192.168.10.99:12345"
	wBadIP := httptest.NewRecorder()
	r.ServeHTTP(wBadIP, reqBadIP)
	if wBadIP.Code != http.StatusForbidden {
		t.Fatalf("IP di luar allowlist diharapkan 403, didapat %d", wBadIP.Code)
	}

	// 2. GET /options dari IP diizinkan -> 200 + 10 pilihan tujuan (tanpa header kunci)
	reqOpt := httptest.NewRequest(http.MethodGet, "/api/server-access/monitor/options", nil)
	reqOpt.RemoteAddr = "127.0.0.1:12345"
	wOpt := httptest.NewRecorder()
	r.ServeHTTP(wOpt, reqOpt)
	if wOpt.Code != http.StatusOK || !strings.Contains(wOpt.Body.String(), "purposes") {
		t.Fatalf("GET /options diharapkan 200 dengan purposes, didapat %d: %s", wOpt.Code, wOpt.Body.String())
	}

	// 3. GET /pending standby -> 200 dengan data.pending=nil dan data.recent_exit=nil
	reqPending := httptest.NewRequest(http.MethodGet, "/api/server-access/monitor/pending", nil)
	reqPending.RemoteAddr = "127.0.0.1:12345"
	wPending := httptest.NewRecorder()
	r.ServeHTTP(wPending, reqPending)
	if wPending.Code != http.StatusOK {
		t.Fatalf("GET /pending standby diharapkan 200, didapat %d: %s", wPending.Code, wPending.Body.String())
	}
	var pendingBody map[string]any
	if err := json.Unmarshal(wPending.Body.Bytes(), &pendingBody); err != nil {
		t.Fatalf("gagal decode body /pending: %v", err)
	}
	dataMap, _ := pendingBody["data"].(map[string]any)
	if pendingBody["success"] != true || dataMap == nil || dataMap["pending"] != nil || dataMap["recent_exit"] != nil {
		t.Fatalf("GET /pending standby diharapkan success=true dengan pending=nil & recent_exit=nil, didapat: %v", pendingBody)
	}
}
