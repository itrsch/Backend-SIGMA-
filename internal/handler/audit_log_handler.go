package handler

import (
	"net/http"
	"strconv"

	"server-room-auth/internal/service"
	"server-room-auth/pkg/response"

	"github.com/gin-gonic/gin"
)

type AuditLogHandler struct {
	auditLogService *service.AuditLogService
}

func NewAuditLogHandler(service *service.AuditLogService) *AuditLogHandler {
	return &AuditLogHandler{auditLogService: service}
}

// Ambil daftar audit log aktivitas login & logout pengguna
func (h *AuditLogHandler) GetAuditLogs(c *gin.Context) {
	if h.auditLogService == nil {
		response.SuccessWithPagination(c, http.StatusOK, "Data audit log aktivitas berhasil dimuat", []any{}, response.PaginationMeta{
			CurrentPage:  1,
			PerPage:      8,
			TotalRecords: 0,
			TotalPages:   0,
		})
		return
	}

	search := c.Query("search")
	if search == "" {
		search = c.Query("q")
	}
	role := c.Query("role")
	startDate := c.Query("start_date")
	endDate := c.Query("end_date")

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "8"))

	res, err := h.auditLogService.GetAuditLogs(search, role, startDate, endDate, page, limit)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal memuat data audit log", "ERR_FETCH_AUDIT_LOGS", err.Error())
		return
	}

	response.SuccessWithPagination(c, http.StatusOK, "Data audit log aktivitas berhasil dimuat", res.Data, res.Pagination)
}
