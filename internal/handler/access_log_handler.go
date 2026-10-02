package handler

import (
	"net/http"
	"strconv"

	"server-room-auth/internal/service"

	"github.com/gin-gonic/gin"
)

type AccessLogHandler struct {
	accessLogService *service.AccessLogService
}

func NewAccessLogHandler(service *service.AccessLogService) *AccessLogHandler {
	return &AccessLogHandler{accessLogService: service}
}

// GetAccessLogs mengembalikan daftar riwayat akses pintu (Fingerprint & Exit Button)
func (h *AccessLogHandler) GetAccessLogs(c *gin.Context) {
	if h.accessLogService == nil {
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "Data riwayat log akses ruangan (fingerprint & exit button) berhasil dimuat",
			"data":    []any{},
		})
		return
	}

	limitStr := c.DefaultQuery("limit", "50")
	limit, _ := strconv.Atoi(limitStr)

	logs, err := h.accessLogService.GetAccessLogs(limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal mengambil riwayat akses pintu"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Data riwayat log akses ruangan (fingerprint & exit button) berhasil dimuat",
		"data":    logs,
	})
}
