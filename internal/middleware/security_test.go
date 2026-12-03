package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"server-room-auth/internal/config"

	"github.com/gin-gonic/gin"
)

func TestAPIRateLimiter_BlocksExcessRequests(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(APIRateLimiter(2, time.Minute))
	r.GET("/ping", func(c *gin.Context) { c.Status(http.StatusOK) })

	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/ping", nil)
		req.RemoteAddr = "10.0.0.5:12345"
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("request %d expected 200, got %d", i+1, w.Code)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/ping", nil)
	req.RemoteAddr = "10.0.0.5:12345"
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("3rd request expected 429, got %d", w.Code)
	}
}

func TestSecurityHeaders_HSTSOnlyOnHTTPS(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(SecurityHeaders())
	r.GET("/check", func(c *gin.Context) { c.Status(http.StatusOK) })

	reqHTTP := httptest.NewRequest(http.MethodGet, "/check", nil)
	wHTTP := httptest.NewRecorder()
	r.ServeHTTP(wHTTP, reqHTTP)
	if hsts := wHTTP.Header().Get("Strict-Transport-Security"); hsts != "" {
		t.Fatalf("expected no HSTS on plain HTTP, got %q", hsts)
	}

	reqHTTPS := httptest.NewRequest(http.MethodGet, "/check", nil)
	reqHTTPS.Header.Set("X-Forwarded-Proto", "https")
	wHTTPS := httptest.NewRecorder()
	r.ServeHTTP(wHTTPS, reqHTTPS)
	if hsts := wHTTPS.Header().Get("Strict-Transport-Security"); hsts == "" {
		t.Fatal("expected HSTS header on HTTPS forwarded request")
	}
}

func TestHikvisionAuthMiddleware_IPAndSecret(t *testing.T) {
	gin.SetMode(gin.TestMode)
	origIPs := config.AppConfig.HikvisionAllowedIPs
	origSecret := config.AppConfig.HikvisionWebhookSecret
	t.Cleanup(func() {
		config.AppConfig.HikvisionAllowedIPs = origIPs
		config.AppConfig.HikvisionWebhookSecret = origSecret
	})

	config.AppConfig.HikvisionAllowedIPs = "192.168.10.197"
	config.AppConfig.HikvisionWebhookSecret = "secret-123"

	r := gin.New()
	r.POST("/hik", HikvisionAuthMiddleware(), func(c *gin.Context) { c.Status(http.StatusOK) })

	// 1. Disallowed IP
	req1 := httptest.NewRequest(http.MethodPost, "/hik", nil)
	req1.RemoteAddr = "192.168.10.99:5000"
	req1.Header.Set("X-Webhook-Secret", "secret-123")
	w1 := httptest.NewRecorder()
	r.ServeHTTP(w1, req1)
	if w1.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for disallowed IP, got %d", w1.Code)
	}

	// 2. Allowed IP, wrong secret
	req2 := httptest.NewRequest(http.MethodPost, "/hik", nil)
	req2.RemoteAddr = "192.168.10.197:5000"
	req2.Header.Set("X-Webhook-Secret", "wrong")
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req2)
	if w2.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong secret, got %d", w2.Code)
	}

	// 3. Allowed IP, valid secret
	req3 := httptest.NewRequest(http.MethodPost, "/hik", nil)
	req3.RemoteAddr = "192.168.10.197:5000"
	req3.Header.Set("X-Webhook-Secret", "secret-123")
	w3 := httptest.NewRecorder()
	r.ServeHTTP(w3, req3)
	if w3.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid IP and secret, got %d", w3.Code)
	}
}
