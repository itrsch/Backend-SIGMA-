package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"server-room-auth/internal/model"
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
