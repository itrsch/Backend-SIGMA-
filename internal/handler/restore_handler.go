package handler

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"server-room-auth/internal/service"
	"server-room-auth/pkg/response"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type RestoreHandler struct {
	restoreService *service.RestoreService
}

func NewRestoreHandler(restoreService *service.RestoreService) *RestoreHandler {
	return &RestoreHandler{restoreService: restoreService}
}

// GetRestoreHistory mengambil daftar riwayat aktivitas export dan import database secara terpaginasi
func (h *RestoreHandler) GetRestoreHistory(c *gin.Context) {
	if h.restoreService == nil {
		response.SuccessWithPagination(c, http.StatusOK, "Riwayat restore database berhasil dimuat", []any{}, response.PaginationMeta{
			CurrentPage:  1,
			PerPage:      8,
			TotalRecords: 0,
			TotalPages:   0,
		})
		return
	}

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "8"))

	res, err := h.restoreService.GetRestoreHistory(page, limit)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal memuat riwayat restore database", "ERR_FETCH_RESTORE_HISTORY", err.Error())
		return
	}

	response.SuccessWithPagination(c, http.StatusOK, "Riwayat restore database berhasil dimuat", res.Data, res.Pagination)
}

// ExportDatabase mengekspor seluruh database operasional ke dalam berkas .sql resmi
func (h *RestoreHandler) ExportDatabase(c *gin.Context) {
	if h.restoreService == nil {
		response.Error(c, http.StatusInternalServerError, "Layanan restore database belum diinisialisasi", "ERR_SERVICE_UNAVAILABLE", "")
		return
	}

	userID, _ := uuid.Parse(strings.TrimSpace(c.GetString("user_id")))

	sqlBytes, filename, err := h.restoreService.ExportDatabaseSQL(userID)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal mengekspor cadangan database", "ERR_EXPORT_DATABASE_FAILED", err.Error())
		return
	}

	contentType := "application/sql; charset=utf-8"
	c.Header("Content-Disposition", `attachment; filename="`+filename+`"`)
	c.Header("Content-Type", contentType)
	c.Data(http.StatusOK, contentType, sqlBytes)
}

// ImportDatabase memulihkan seluruh database operasional dari berkas .sql unggahan Super Admin
func (h *RestoreHandler) ImportDatabase(c *gin.Context) {
	if h.restoreService == nil {
		response.Error(c, http.StatusInternalServerError, "Layanan restore database belum diinisialisasi", "ERR_SERVICE_UNAVAILABLE", "")
		return
	}

	fileHeader, err := c.FormFile("file")
	if err != nil || fileHeader == nil {
		response.Error(c, http.StatusBadRequest, "Berkas .sql wajib diunggah pada field 'file'", "ERR_MISSING_RESTORE_FILE", "")
		return
	}

	if fileHeader.Size > service.MaxRestoreFileSizeBytes {
		response.Error(c, http.StatusRequestEntityTooLarge, service.ErrRestoreFileTooLarge.Error(), "ERR_RESTORE_FILE_TOO_LARGE", "")
		return
	}

	f, err := fileHeader.Open()
	if err != nil {
		response.Error(c, http.StatusBadRequest, "Gagal membaca berkas unggahan", "ERR_READ_RESTORE_FILE_FAILED", err.Error())
		return
	}
	defer func() { _ = f.Close() }()

	// Batasi pembacaan memori maksimal +1 byte untuk mendeteksi overflow ukuran
	limitedReader := io.LimitReader(f, service.MaxRestoreFileSizeBytes+1)
	sqlBytes, err := io.ReadAll(limitedReader)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "Gagal membaca isi berkas .sql", "ERR_READ_RESTORE_FILE_FAILED", err.Error())
		return
	}

	userID, _ := uuid.Parse(strings.TrimSpace(c.GetString("user_id")))

	dto, err := h.restoreService.ImportDatabaseSQL(userID, fileHeader.Filename, sqlBytes)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrRestoreInProgress):
			response.Error(c, http.StatusConflict, err.Error(), "ERR_RESTORE_IN_PROGRESS", "")
		case errors.Is(err, service.ErrRestoreFileTooLarge):
			response.Error(c, http.StatusRequestEntityTooLarge, err.Error(), "ERR_RESTORE_FILE_TOO_LARGE", "")
		case errors.Is(err, service.ErrInvalidRestoreFile),
			errors.Is(err, service.ErrRestoreEmptyFile),
			errors.Is(err, service.ErrRestoreUnsafeSQL):
			response.Error(c, http.StatusBadRequest, err.Error(), "ERR_INVALID_RESTORE_FILE", "")
		default:
			response.Error(c, http.StatusInternalServerError, "Gagal memulihkan database dari berkas .sql (seluruh perubahan telah di-rollback)", "ERR_IMPORT_DATABASE_FAILED", err.Error())
		}
		return
	}

	response.Success(c, http.StatusOK, "Database berhasil dipulihkan dari berkas .sql", dto)
}
