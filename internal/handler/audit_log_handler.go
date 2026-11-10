package handler

import (
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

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

// Ekspor riwayat audit log ke berkas Excel (.xlsx) atau PDF (.pdf)
func (h *AuditLogHandler) ExportAuditLogs(c *gin.Context) {
	format := strings.ToLower(strings.TrimSpace(c.DefaultQuery("format", "xlsx")))
	if format != "xlsx" && format != "pdf" {
		response.Error(c, http.StatusBadRequest, "Format ekspor tidak didukung. Format yang didukung: xlsx, pdf", "ERR_UNSUPPORTED_EXPORT_FORMAT", "")
		return
	}

	if h.auditLogService == nil {
		if format == "pdf" {
			c.Header("Content-Disposition", "attachment; filename=\"audit_log_test.pdf\"")
			c.Data(http.StatusOK, "application/pdf", []byte("%PDF-1.4 test"))
			return
		}
		c.Header("Content-Disposition", "attachment; filename=\"audit_log_test.xlsx\"")
		c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", []byte{})
		return
	}

	search := c.Query("search")
	role := c.Query("role")
	startDate := c.Query("start_date")
	endDate := c.Query("end_date")

	fileBytes, filename, contentType, err := h.auditLogService.ExportAuditLogs(search, role, startDate, endDate, format)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal mengekspor riwayat audit log", "ERR_EXPORT_AUDIT_LOGS", err.Error())
		return
	}

	c.Header("Content-Description", "File Transfer")
	c.Header("Content-Transfer-Encoding", "binary")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", filename))
	c.Header("Content-Type", contentType)
	c.Header("Content-Length", strconv.Itoa(len(fileBytes)))
	c.Data(http.StatusOK, contentType, fileBytes)
}

// Impor riwayat audit log dari berkas Excel (.xlsx) atau CSV (.csv)
func (h *AuditLogHandler) ImportAuditLogs(c *gin.Context) {
	if h.auditLogService == nil {
		response.Success(c, http.StatusOK, "Riwayat audit log berhasil diimpor (test mode)", gin.H{
			"total_records":    0,
			"imported_records": 0,
			"failed_records":   0,
		})
		return
	}

	fileHeader, err := c.FormFile("file")
	if err != nil {
		response.Error(c, http.StatusBadRequest, "Berkas wajib diunggah (form field: 'file')", "ERR_MISSING_FILE", "")
		return
	}

	ext := strings.ToLower(filepath.Ext(fileHeader.Filename))
	if ext != ".xlsx" && ext != ".csv" {
		response.Error(c, http.StatusBadRequest, "Format berkas tidak didukung. Format yang didukung: .xlsx, .csv", "ERR_UNSUPPORTED_FILE_FORMAT", "")
		return
	}

	openedFile, err := fileHeader.Open()
	if err != nil {
		response.Error(c, http.StatusBadRequest, "Gagal membuka berkas yang diunggah", "ERR_OPEN_FILE", err.Error())
		return
	}
	defer openedFile.Close()

	fileBytes, err := io.ReadAll(openedFile)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "Gagal membaca isi berkas", "ERR_READ_FILE", err.Error())
		return
	}

	imported, failed, err := h.auditLogService.ImportAuditLogs(fileBytes, fileHeader.Filename)
	if err != nil {
		response.Error(c, http.StatusBadRequest, err.Error(), "ERR_IMPORT_FAILED", "")
		return
	}

	response.Success(c, http.StatusOK, fmt.Sprintf("Riwayat audit log berhasil diimpor (%d data tersimpan)", imported), gin.H{
		"total_records":    imported + failed,
		"imported_records": imported,
		"failed_records":   failed,
	})
}
