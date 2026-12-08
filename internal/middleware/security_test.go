package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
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
	if w.Header().Get("Retry-After") == "" {
		t.Fatalf("expected Retry-After header on 429 response")
	}

	var body map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("gagal decode body 429: %v", err)
	}
	if body["error_code"] != "ERR_RATE_LIMIT_EXCEEDED" || body["message"] == "" {
		t.Fatalf("payload 429 harus mengikuti Uniform Envelope SIGMA, didapat: %v", body)
	}
}

func TestTrustedProxies_ReadsRealClientIPFromDockerProxyAndBlocksSpoofing(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()

	var proxies []string
	for _, p := range strings.Split(config.DefaultTrustedProxies, ",") {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			proxies = append(proxies, trimmed)
		}
	}
	if err := r.SetTrustedProxies(proxies); err != nil {
		t.Fatalf("gagal menyetel DefaultTrustedProxies: %v", err)
	}

	r.GET("/ip", func(c *gin.Context) {
		c.String(http.StatusOK, c.ClientIP())
	})

	// 1. Request lewat Nginx Docker (172.21.0.5) wajib membaca IP asli user dari X-Forwarded-For
	reqProxy := httptest.NewRequest(http.MethodGet, "/ip", nil)
	reqProxy.RemoteAddr = "172.21.0.5:54321"
	reqProxy.Header.Set("X-Forwarded-For", "192.168.10.45")
	wProxy := httptest.NewRecorder()
	r.ServeHTTP(wProxy, reqProxy)
	if got := strings.TrimSpace(wProxy.Body.String()); got != "192.168.10.45" {
		t.Fatalf("dari proxy Docker 172.21.0.5 diharapkan IP asli 192.168.10.45, didapat %q", got)
	}

	// 2. Request langsung dari LAN (192.168.10.45) yang memalsukan X-Forwarded-For wajib ditolak spoofing-nya
	reqSpoof := httptest.NewRequest(http.MethodGet, "/ip", nil)
	reqSpoof.RemoteAddr = "192.168.10.45:54321"
	reqSpoof.Header.Set("X-Forwarded-For", "1.2.3.4")
	wSpoof := httptest.NewRecorder()
	r.ServeHTTP(wSpoof, reqSpoof)
	if got := strings.TrimSpace(wSpoof.Body.String()); got != "192.168.10.45" {
		t.Fatalf("spoofing X-Forwarded-For dari LAN wajib diabaikan (harus 192.168.10.45), didapat %q", got)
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

func TestServerAccessMonitorIPMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	origIPs := config.AppConfig.ServerAccessMonitorAllowedIPs
	t.Cleanup(func() {
		config.AppConfig.ServerAccessMonitorAllowedIPs = origIPs
	})

	r := gin.New()
	r.GET("/monitor", ServerAccessMonitorIPMiddleware(), func(c *gin.Context) { c.Status(http.StatusOK) })

	// 1. Jika allowlist kosong -> izinkan akses langsung
	config.AppConfig.ServerAccessMonitorAllowedIPs = ""
	reqOpen := httptest.NewRequest(http.MethodGet, "/monitor", nil)
	reqOpen.RemoteAddr = "192.168.10.99:4000"
	wOpen := httptest.NewRecorder()
	r.ServeHTTP(wOpen, reqOpen)
	if wOpen.Code != http.StatusOK {
		t.Fatalf("expected 200 when monitor allowlist is empty, got %d", wOpen.Code)
	}

	// 2. Jika allowlist diisi -> tolak IP di luar daftar (403), izinkan exact IP & CIDR (200)
	config.AppConfig.ServerAccessMonitorAllowedIPs = "192.168.10.50, 10.20.0.0/24"

	reqBadIP := httptest.NewRequest(http.MethodGet, "/monitor", nil)
	reqBadIP.RemoteAddr = "192.168.10.99:4000"
	wBadIP := httptest.NewRecorder()
	r.ServeHTTP(wBadIP, reqBadIP)
	if wBadIP.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for disallowed IP, got %d", wBadIP.Code)
	}

	reqExactOK := httptest.NewRequest(http.MethodGet, "/monitor", nil)
	reqExactOK.RemoteAddr = "192.168.10.50:4000"
	wExactOK := httptest.NewRecorder()
	r.ServeHTTP(wExactOK, reqExactOK)
	if wExactOK.Code != http.StatusOK {
		t.Fatalf("expected 200 for exact allowed IP, got %d", wExactOK.Code)
	}

	reqCIDROK := httptest.NewRequest(http.MethodGet, "/monitor", nil)
	reqCIDROK.RemoteAddr = "10.20.0.15:4000"
	wCIDROK := httptest.NewRecorder()
	r.ServeHTTP(wCIDROK, reqCIDROK)
	if wCIDROK.Code != http.StatusOK {
		t.Fatalf("expected 200 for CIDR allowed IP, got %d", wCIDROK.Code)
	}
}
