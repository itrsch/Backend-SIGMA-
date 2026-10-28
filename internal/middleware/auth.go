package middleware

import (
	"net/http"
	"strings"

	"server-room-auth/pkg/jwt"
	"server-room-auth/pkg/response"

	"github.com/gin-gonic/gin"
)

// Validasi token JWT
func AuthMiddleware() gin.HandlerFunc {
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
