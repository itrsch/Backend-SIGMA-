package middleware

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"server-room-auth/internal/config"
	"server-room-auth/pkg/jwt"
	"server-room-auth/pkg/response"

	"github.com/gin-gonic/gin"
)

// SessionChecker mendefinisikan kontrak pemeriksaan status sesi
type SessionChecker interface {
	IsSessionClosed(sessionJTI string) (bool, error)
}

// Validasi token JWT dan status keaktifan sesi pengguna
func AuthMiddleware(checker ...SessionChecker) gin.HandlerFunc {
	var sessionChecker SessionChecker
	if len(checker) > 0 && checker[0] != nil {
		sessionChecker = checker[0]
	}

	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			response.Error(c, http.StatusUnauthorized, "Token Authorization tidak ditemukan", "ERR_MISSING_TOKEN", "")
			c.Abort()
			return
		}

		parts := strings.Split(authHeader, " ")
		if len(parts) != 2 || parts[0] != "Bearer" {
			response.Error(c, http.StatusUnauthorized, "Format Authorization header tidak valid (gunakan Bearer)", "ERR_INVALID_AUTH_HEADER", "")
			c.Abort()
			return
		}

		tokenString := parts[1]
		claims, err := jwt.ParseAndVerify(tokenString)
		if err != nil {
			response.Error(c, http.StatusUnauthorized, err.Error(), "ERR_INVALID_TOKEN", "")
			c.Abort()
			return
		}

		if userID, ok := claims["user_id"].(string); ok {
			c.Set("user_id", userID)
		}
		c.Set("nik", claims["nik"])
		c.Set("role", claims["role"])

		jti, _ := claims["jti"].(string)
		if jti != "" {
			c.Set("jti", jti)
		}

		// Pengecualian idempoten: endpoint logout diizinkan lewat meskipun sesi sudah ditutup
		if strings.HasSuffix(c.Request.URL.Path, "/logout") {
			c.Next()
			return
		}

		// Validasi status sesi aktif jika jti tersedia
		if jti != "" && sessionChecker != nil {
			isClosed, err := sessionChecker.IsSessionClosed(jti)
			if err == nil && isClosed {
				response.Error(c, http.StatusUnauthorized, "Sesi anda telah berakhir atau ditutup", "ERR_SESSION_CLOSED", "")
				c.Abort()
				return
			}
		}

		c.Next()
	}
}

// Filter hak akses berdasarkan role
func RoleMiddleware(allowedRoles ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		userRole, exists := c.Get("role")
		if !exists {
			response.Error(c, http.StatusForbidden, "Akses ditolak: role tidak terdefinisi", "ERR_FORBIDDEN", "")
			c.Abort()
			return
		}

		userRoleStr, _ := userRole.(string)

		isAllowed := false
		for _, role := range allowedRoles {
			if userRoleStr == role {
				isAllowed = true
				break
			}
		}

		if !isAllowed {
			response.Error(c, http.StatusForbidden, "Akses ditolak: hak akses tidak mencukupi", "ERR_FORBIDDEN", "")
			c.Abort()
			return
		}

		c.Next()
	}
}

// HikvisionAuthMiddleware membatasi endpoint webhook Hikvision berdasarkan IP yang diizinkan atau token rahasia (jika dikonfigurasi).
func HikvisionAuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		allowedIPsRaw := strings.TrimSpace(config.AppConfig.HikvisionAllowedIPs)
		if allowedIPsRaw != "" {
			clientIP := c.ClientIP()
			allowed := false
			for _, item := range strings.Split(allowedIPsRaw, ",") {
				if strings.TrimSpace(item) == clientIP {
					allowed = true
					break
				}
			}
			if !allowed {
				response.Error(c, http.StatusForbidden, "Akses webhook Hikvision ditolak untuk IP ini", "ERR_FORBIDDEN_IP", "")
				c.Abort()
				return
			}
		}

		secret := strings.TrimSpace(config.AppConfig.HikvisionWebhookSecret)
		if secret != "" {
			provided := strings.TrimSpace(c.GetHeader("X-Webhook-Secret"))
			if provided == "" {
				provided = strings.TrimSpace(c.Query("token"))
			}
			if subtle.ConstantTimeCompare([]byte(provided), []byte(secret)) != 1 {
				response.Error(c, http.StatusUnauthorized, "Token webhook Hikvision tidak valid", "ERR_INVALID_WEBHOOK_SECRET", "")
				c.Abort()
				return
			}
		}

		c.Next()
	}
}
