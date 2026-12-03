package middleware

import (
	"net/http"
	"strconv"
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
		// Bersihkan entri kedaluwarsa secara berkala agar memori tidak membengkak
		if len(ipBans) > 1000 {
			now := time.Now()
			for k, v := range ipBans {
				if v.FailCount == 0 && now.After(v.BannedUntil) {
					delete(ipBans, k)
				}
			}
		}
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
			c.Header("Retry-After", strconv.Itoa(remainingSeconds))
			c.JSON(http.StatusTooManyRequests, gin.H{
				"success":             false,
				"message":             "Terlalu banyak percobaan gagal dari IP ini. Silakan coba lagi nanti.",
				"error_code":          "ERR_LOGIN_RATE_LIMIT",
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

type rateWindow struct {
	Count     int
	ResetAt   time.Time
}

// APIRateLimiter membatasi jumlah request per IP dalam satu jendela waktu untuk mencegah DoS.
func APIRateLimiter(limit int, window time.Duration) gin.HandlerFunc {
	var mu sync.Mutex
	buckets := make(map[string]*rateWindow)

	return func(c *gin.Context) {
		if limit <= 0 || window <= 0 {
			c.Next()
			return
		}

		ip := c.ClientIP()
		now := time.Now()

		mu.Lock()
		if len(buckets) > 2000 {
			for k, b := range buckets {
				if now.After(b.ResetAt) {
					delete(buckets, k)
				}
			}
		}

		bucket, exists := buckets[ip]
		if !exists || now.After(bucket.ResetAt) {
			buckets[ip] = &rateWindow{Count: 1, ResetAt: now.Add(window)}
			mu.Unlock()
			c.Next()
			return
		}

		if bucket.Count >= limit {
			retryAfter := int(time.Until(bucket.ResetAt).Seconds())
			if retryAfter < 1 {
				retryAfter = 1
			}
			mu.Unlock()
			c.Header("Retry-After", strconv.Itoa(retryAfter))
			c.JSON(http.StatusTooManyRequests, gin.H{
				"success":             false,
				"message":             "Terlalu banyak permintaan dari IP ini. Silakan coba lagi nanti.",
				"error_code":          "ERR_RATE_LIMIT_EXCEEDED",
				"retry_after_seconds": retryAfter,
			})
			c.Abort()
			return
		}

		bucket.Count++
		mu.Unlock()
		c.Next()
	}
}
