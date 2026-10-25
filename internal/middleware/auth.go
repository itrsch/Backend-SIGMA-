package middleware

import (
	"net/http"
	"strings"

	"server-room-auth/pkg/jwt"

	"github.com/gin-gonic/gin"
)

// Validasi token JWT
func AuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.JSON(http.StatusUnauthorized, gin.H{
				"success": false,
				"error":   "Token Authorization tidak ditemukan",
			})
			c.Abort()
			return
		}

		parts := strings.Split(authHeader, " ")
		if len(parts) != 2 || parts[0] != "Bearer" {
			c.JSON(http.StatusUnauthorized, gin.H{
				"success": false,
				"error":   "Format Authorization header tidak valid (gunakan Bearer)",
			})
			c.Abort()
			return
		}

		tokenString := parts[1]
		claims, err := jwt.ParseAndVerify(tokenString)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{
				"success": false,
				"error":   err.Error(),
			})
			c.Abort()
			return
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
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"error":   "Akses ditolak: role tidak terdefinisi",
			})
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
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"error":   "Akses ditolak: hak akses tidak mencukupi (Privilege Escalation Blocked)",
			})
			c.Abort()
			return
		}

		c.Next()
	}
}
