package handler

import (
	"net/http"
	"strconv"

	"server-room-auth/internal/service"
	"server-room-auth/pkg/response"

	"github.com/gin-gonic/gin"
)

type AccessLogHandler struct {
	accessLogService *service.AccessLogService
}

func NewAccessLogHandler(service *service.AccessLogService) *AccessLogHandler {
	return &AccessLogHandler{accessLogService: service}
}

// Ambil daftar riwayat akses pintu
func (h *AccessLogHandler) GetAccessLogs(c *gin.Context) {
	if h.accessLogService == nil {
		response.Success(c, http.StatusOK, "Data riwayat log akses ruangan (fingerprint & exit button) berhasil dimuat", []any{})
		return
	}

	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))

	logs, err := h.accessLogService.GetAccessLogs(limit)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal mengambil riwayat akses pintu", "ERR_FETCH_ACCESS_LOGS", err.Error())
		return
	}

	response.Success(c, http.StatusOK, "Data riwayat log akses ruangan (fingerprint & exit button) berhasil dimuat", logs)
}

// Ambil daftar audit log aktivitas sistem
func (h *AccessLogHandler) GetAuditLogs(c *gin.Context) {
	if h.accessLogService == nil {
		response.Success(c, http.StatusOK, "Audit log aktivitas sistem berhasil dimuat", []any{})
		return
	}

	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))

	logs, err := h.accessLogService.GetAuditLogs(limit)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal mengambil audit log aktivitas sistem", "ERR_FETCH_AUDIT_LOGS", err.Error())
		return
	}

	response.Success(c, http.StatusOK, "Audit log aktivitas sistem berhasil dimuat", logs)
}
