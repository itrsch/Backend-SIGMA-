package handler

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"server-room-auth/internal/model"
	"server-room-auth/internal/service"
	"server-room-auth/pkg/response"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type ServerAccessHandler struct {
	service *service.ServerAccessService
}

func NewServerAccessHandler(svc *service.ServerAccessService) *ServerAccessHandler {
	return &ServerAccessHandler{service: svc}
}

type SubmitPurposeRequest struct {
	ID       string `json:"id"`
	AccessID string `json:"access_id"`
	Purpose  string `json:"purpose" binding:"required"`
}

type MonitorSubmitPurposeRequest struct {
	Purpose string `json:"purpose" binding:"required"`
}

// ReceiveHikvisionEvent menangkap event autentikasi (Masuk/Keluar) dari mesin HIKVision atau iVMS-4200
func (h *ServerAccessHandler) ReceiveHikvisionEvent(c *gin.Context) {
	if h.service == nil {
		response.Error(c, http.StatusInternalServerError, "Layanan akses ruang server belum diinisialisasi", "ERR_SERVICE_UNAVAILABLE", "")
		return
	}

	var rawBytes []byte
	contentType := strings.ToLower(c.GetHeader("Content-Type"))

	// Mesin HIKVision sering mengirimkan HTTP Listening via multipart/form-data (field: event_log / AccessControllerEvent)
	if strings.Contains(contentType, "multipart/form-data") {
		for _, fieldName := range []string{"event_log", "AccessControllerEvent", "event", "data"} {
			if val := strings.TrimSpace(c.PostForm(fieldName)); val != "" {
				rawBytes = []byte(val)
				break
			}
			if fileHeader, errFile := c.FormFile(fieldName); errFile == nil && fileHeader != nil {
				if f, errOpen := fileHeader.Open(); errOpen == nil {
					rawBytes, _ = io.ReadAll(f)
					_ = f.Close()
					if len(rawBytes) > 0 {
						break
					}
				}
			}
		}
	}

	if len(rawBytes) == 0 {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20)
		bodyBytes, err := io.ReadAll(c.Request.Body)
		if err != nil {
			response.Error(c, http.StatusBadRequest, "Gagal membaca payload event mesin HIKVision", "ERR_READ_PAYLOAD_FAILED", err.Error())
			return
		}
		rawBytes = bodyBytes
	}

	dto, actionType, err := h.service.ProcessHikvisionRawEvent(rawBytes)
	if err != nil {
		if errors.Is(err, service.ErrUserNotRegisteredHIK) {
			response.Error(c, http.StatusNotFound, "Pengguna pada mesin HIKVision belum terdaftar di SIGMA", "ERR_HIK_USER_NOT_FOUND", err.Error())
			return
		}
		response.Error(c, http.StatusBadRequest, "Gagal memproses event akses ruang server", "ERR_PROCESS_HIK_EVENT_FAILED", err.Error())
		return
	}

	msg := "Event autentikasi mesin HIKVision berhasil diproses"
	switch actionType {
	case "ENTRY":
		msg = "Autentikasi masuk ruang server berhasil dicatat"
	case "EXIT":
		msg = "Autentikasi keluar ruang server berhasil dicatat"
	case "DUPLICATE_IGNORED":
		msg = "Event autentikasi ganda dalam rentang singkat diabaikan"
	case "HEARTBEAT_IGNORED":
		msg = "Event heartbeat perangkat diabaikan"
	}

	response.Success(c, http.StatusOK, msg, gin.H{
		"action_type": actionType,
		"access":      dto,
	})
}

// GetPurposeOptions mengembalikan daftar 10 pilihan tujuan kunjungan resmi
func (h *ServerAccessHandler) GetPurposeOptions(c *gin.Context) {
	options := model.ServerAccessPurposesList
	if h.service != nil {
		options = h.service.GetPurposeOptions()
	}

	response.Success(c, http.StatusOK, "Daftar pilihan tujuan kunjungan berhasil dimuat", gin.H{
		"purposes": options,
	})
}

// GetActiveAccess memuat data akses aktif milik pengguna yang sedang login untuk tab Input Tujuan
func (h *ServerAccessHandler) GetActiveAccess(c *gin.Context) {
	if h.service == nil {
		response.Success(c, http.StatusOK, "Belum ada sesi akses ruang server aktif", nil)
		return
	}

	userIDStr := c.GetString("user_id")
	userID, err := uuid.Parse(strings.TrimSpace(userIDStr))
	if err != nil {
		response.Error(c, http.StatusUnauthorized, "Identitas sesi pengguna tidak valid", "ERR_UNAUTHORIZED", "")
		return
	}

	res, err := h.service.GetActiveAccessForUser(userID)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal memuat data akses aktif", "ERR_FETCH_ACTIVE_ACCESS_FAILED", err.Error())
		return
	}

	if res == nil {
		response.Success(c, http.StatusOK, "Belum ada sesi akses ruang server aktif", nil)
		return
	}

	response.Success(c, http.StatusOK, "Data akses ruang server aktif berhasil dimuat", res)
}

// SubmitPurpose memperbarui tujuan kunjungan ruang server oleh pengguna
func (h *ServerAccessHandler) SubmitPurpose(c *gin.Context) {
	if h.service == nil {
		response.Error(c, http.StatusInternalServerError, "Layanan akses ruang server belum diinisialisasi", "ERR_SERVICE_UNAVAILABLE", "")
		return
	}

	userIDStr := c.GetString("user_id")
	userID, err := uuid.Parse(strings.TrimSpace(userIDStr))
	if err != nil {
		response.Error(c, http.StatusUnauthorized, "Identitas sesi pengguna tidak valid", "ERR_UNAUTHORIZED", "")
		return
	}
	userRole := c.GetString("role")

	var req SubmitPurposeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "Tujuan kunjungan wajib dipilih", "ERR_INVALID_PAYLOAD", err.Error())
		return
	}

	targetID := strings.TrimSpace(c.Param("id"))
	if targetID == "" {
		targetID = strings.TrimSpace(req.AccessID)
	}
	if targetID == "" {
		targetID = strings.TrimSpace(req.ID)
	}

	updated, err := h.service.SubmitAccessPurpose(targetID, userID, userRole, req.Purpose)
	if err != nil {
		if errors.Is(err, service.ErrInvalidAccessPurpose) {
			response.Error(c, http.StatusBadRequest, err.Error(), "ERR_INVALID_ACCESS_PURPOSE", "")
			return
		}
		if errors.Is(err, service.ErrPurposeAlreadyLocked) {
			response.Error(c, http.StatusConflict, err.Error(), "ERR_PURPOSE_ALREADY_LOCKED", "")
			return
		}
		if errors.Is(err, service.ErrNoActiveAccessFound) {
			response.Error(c, http.StatusNotFound, err.Error(), "ERR_NO_ACTIVE_ACCESS", "")
			return
		}
		response.Error(c, http.StatusBadRequest, "Gagal menyimpan tujuan kunjungan", "ERR_UPDATE_PURPOSE_FAILED", err.Error())
		return
	}

	response.Success(c, http.StatusOK, "Tujuan kunjungan ruang server berhasil disimpan", updated)
}

// GetMonitorPendingAccess memuat sesi masuk terbaru tanpa tujuan serta event keluar terbaru untuk monitor ruang server
func (h *ServerAccessHandler) GetMonitorPendingAccess(c *gin.Context) {
	if h.service == nil {
		response.Success(c, http.StatusOK, "Menunggu autentikasi fingerprint masuk", service.ServerAccessMonitorStateDTO{})
		return
	}

	res, err := h.service.GetMonitorPendingAccess()
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal memuat sesi akses pada monitor ruang server", "ERR_FETCH_MONITOR_PENDING_FAILED", err.Error())
		return
	}

	if res == nil || res.Pending == nil {
		response.Success(c, http.StatusOK, "Menunggu autentikasi fingerprint masuk", res)
		return
	}

	response.Success(c, http.StatusOK, "Data sesi akses berhasil dimuat", res)
}

// SubmitMonitorPurpose menyimpan tujuan kunjungan tepat 1x untuk sesi akses aktif dari monitor ruang server
func (h *ServerAccessHandler) SubmitMonitorPurpose(c *gin.Context) {
	if h.service == nil {
		response.Error(c, http.StatusInternalServerError, "Layanan akses ruang server belum diinisialisasi", "ERR_SERVICE_UNAVAILABLE", "")
		return
	}

	accessID := strings.TrimSpace(c.Param("id"))
	var req MonitorSubmitPurposeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "Tujuan kunjungan wajib dipilih", "ERR_INVALID_PAYLOAD", err.Error())
		return
	}

	updated, err := h.service.SubmitMonitorPurpose(accessID, req.Purpose)
	if err != nil {
		if errors.Is(err, service.ErrInvalidAccessID) {
			response.Error(c, http.StatusBadRequest, err.Error(), "ERR_INVALID_ACCESS_ID", "")
			return
		}
		if errors.Is(err, service.ErrInvalidAccessPurpose) {
			response.Error(c, http.StatusBadRequest, err.Error(), "ERR_INVALID_ACCESS_PURPOSE", "")
			return
		}
		if errors.Is(err, service.ErrNoActiveAccessFound) {
			response.Error(c, http.StatusNotFound, err.Error(), "ERR_NO_ACTIVE_ACCESS", "")
			return
		}
		if errors.Is(err, service.ErrAccessSessionClosed) {
			response.Error(c, http.StatusConflict, err.Error(), "ERR_ACCESS_SESSION_CLOSED", "")
			return
		}
		if errors.Is(err, service.ErrPurposeAlreadyLocked) {
			response.Error(c, http.StatusConflict, err.Error(), "ERR_PURPOSE_ALREADY_LOCKED", "")
			return
		}
		response.Error(c, http.StatusBadRequest, "Gagal menyimpan tujuan kunjungan", "ERR_UPDATE_PURPOSE_FAILED", err.Error())
		return
	}

	response.Success(c, http.StatusOK, "Tujuan kunjungan ruang server berhasil disimpan", updated)
}

// GetAccessHistory mengambil riwayat akses ruang server (Khusus Super Admin)
func (h *ServerAccessHandler) GetAccessHistory(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "10"))
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 10
	}

	if h.service == nil {
		response.SuccessWithPagination(c, http.StatusOK, "Daftar riwayat akses ruang server berhasil dimuat", []any{}, response.PaginationMeta{
			CurrentPage:  page,
			PerPage:      limit,
			TotalRecords: 0,
			TotalPages:   0,
		})
		return
	}

	search := strings.TrimSpace(c.Query("search"))
	if search == "" {
		search = strings.TrimSpace(c.Query("q"))
	}
	startDate := strings.TrimSpace(c.Query("start_date"))
	endDate := strings.TrimSpace(c.Query("end_date"))

	items, pageMap, err := h.service.GetAccessHistory(page, limit, search, startDate, endDate)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal memuat riwayat akses ruang server", "ERR_FETCH_ACCESS_HISTORY_FAILED", err.Error())
		return
	}

	totalRecords, _ := pageMap["total_records"].(int64)
	totalPages, _ := pageMap["total_pages"].(int)

	response.SuccessWithPagination(c, http.StatusOK, "Daftar riwayat akses ruang server berhasil dimuat", items, response.PaginationMeta{
		CurrentPage:  page,
		PerPage:      limit,
		TotalRecords: totalRecords,
		TotalPages:   totalPages,
	})
}

// ExportAccessHistory mengekspor laporan riwayat akses ruang server ke berkas Excel (.xlsx) resmi (Khusus Super Admin)
func (h *ServerAccessHandler) ExportAccessHistory(c *gin.Context) {
	format := strings.ToLower(strings.TrimSpace(c.DefaultQuery("format", "xlsx")))
	if format != "xlsx" {
		response.Error(c, http.StatusBadRequest, "Format ekspor tidak didukung, riwayat akses ruang server hanya mendukung format berkas Excel (.xlsx)", "ERR_UNSUPPORTED_EXPORT_FORMAT", "")
		return
	}

	if h.service == nil {
		contentType := "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
		c.Header("Content-Disposition", "attachment; filename=\"Riwayat Akses Server (Semua Periode).xlsx\"")
		c.Data(http.StatusOK, contentType, []byte{})
		return
	}

	search := strings.TrimSpace(c.Query("search"))
	if search == "" {
		search = strings.TrimSpace(c.Query("q"))
	}
	startDate := strings.TrimSpace(c.Query("start_date"))
	endDate := strings.TrimSpace(c.Query("end_date"))

	actorID, _ := uuid.Parse(strings.TrimSpace(c.GetString("user_id")))
	fileBytes, filename, err := h.service.ExportAccessHistory(startDate, endDate, search, format, actorID)
	if err != nil {
		if errors.Is(err, service.ErrServerAccessExportXlsxOnly) {
			response.Error(c, http.StatusBadRequest, err.Error(), "ERR_UNSUPPORTED_EXPORT_FORMAT", "")
			return
		}
		response.Error(c, http.StatusInternalServerError, "Gagal mengekspor laporan riwayat akses ruang server", "ERR_EXPORT_ACCESS_HISTORY_FAILED", err.Error())
		return
	}

	contentType := "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	c.Header("Content-Description", "File Transfer")
	c.Header("Content-Transfer-Encoding", "binary")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", filename))
	c.Header("Content-Type", contentType)
	c.Header("Content-Length", strconv.Itoa(len(fileBytes)))
	c.Data(http.StatusOK, contentType, fileBytes)
}

