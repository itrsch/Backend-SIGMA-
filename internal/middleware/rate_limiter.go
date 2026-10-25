package middleware

import (
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

type IPBanState struct {
	FailCount   int
	BanCount    int
	BannedUntil time.Time
}

var (
	// ipBans sekarang menggunakan kombinasi "IP_NIK" sebagai key
	ipBans = make(map[string]*IPBanState)
	banMu  sync.Mutex
)

// Rate limiter untuk percobaan login gagal
func LoginRateLimiter() gin.HandlerFunc {
	return func(c *gin.Context) {
		ip := c.ClientIP()

		banMu.Lock()
		state, exists := ipBans[ip]
		if !exists {
			state = &IPBanState{}
			ipBans[ip] = state
		}

		if time.Now().Before(state.BannedUntil) {
			remainingSeconds := int(time.Until(state.BannedUntil).Seconds())
			banMu.Unlock()
			if remainingSeconds < 1 {
				remainingSeconds = 1
			}
			c.JSON(http.StatusTooManyRequests, gin.H{
				"success":             false,
				"error":               "Terlalu banyak percobaan gagal dari IP ini. Silakan coba lagi nanti.",
				"retry_after_seconds": remainingSeconds,
			})
			c.Abort()
			return
		}
		banMu.Unlock()

		c.Next()

		status := c.Writer.Status()

		banMu.Lock()
		defer banMu.Unlock()

		switch status {
		case http.StatusUnauthorized, http.StatusBadRequest:
			state.FailCount++

			if state.FailCount >= 3 {
				state.BanCount++

				// Hitung durasi ban eksponensial (1m, 2m, 4m, dst)
				multiplier := 1 << uint(state.BanCount-1)
				banDuration := time.Duration(1*multiplier) * time.Minute

				state.BannedUntil = time.Now().Add(banDuration)
				state.FailCount = 0
			}
		case http.StatusOK:
			delete(ipBans, ip)
		}
	}
}
