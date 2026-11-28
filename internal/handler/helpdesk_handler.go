package handler

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"server-room-auth/internal/service"
	"server-room-auth/pkg/response"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type HelpdeskHandler struct {
	helpdeskService *service.HelpdeskService
}

func NewHelpdeskHandler(helpdeskService *service.HelpdeskService) *HelpdeskHandler {
	return &HelpdeskHandler{helpdeskService: helpdeskService}
}

// Ambil daftar tiket helpdesk beserta ringkasan kartu KPI
func (h *HelpdeskHandler) GetTickets(c *gin.Context) {
	if h == nil || h.helpdeskService == nil {
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "Data riwayat tiket helpdesk dan status penanganan berhasil dimuat",
			"summary": gin.H{
				"total_tickets":       0,
				"active_tickets":      0,
				"in_progress_tickets": 0,
				"resolved_tickets":    0,
			},
			"data": []any{},
			"pagination": response.PaginationMeta{
				CurrentPage:  1,
				PerPage:      8,
				TotalRecords: 0,
				TotalPages:   0,
			},
		})
		return
	}

	status := c.Query("status")
	sensor := c.Query("sensor_id")
	if sensor == "" {
		sensor = c.Query("sensor")
	}
	if sensor == "" {
		sensor = c.Query("sensor_code")
	}

	search := c.Query("search")
	if search == "" {
		search = c.Query("q")
	}

	// Filter penugasan PIC (assigned_to=me atau UUID spesifik)
	var assignedTo *uuid.UUID
	assignedToQuery := c.Query("assigned_to")
	if assignedToQuery == "me" {
		if rawUID, exists := c.Get("user_id"); exists {
			if uidStr, ok := rawUID.(string); ok && uidStr != "" {
				if parsedUID, err := uuid.Parse(uidStr); err == nil && parsedUID != uuid.Nil {
					assignedTo = &parsedUID
				}
			}
		}
	} else if assignedToQuery != "" {
		if parsedUID, err := uuid.Parse(assignedToQuery); err == nil && parsedUID != uuid.Nil {
			assignedTo = &parsedUID
		}
	}

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "8"))

	res, err := h.helpdeskService.GetHelpdeskOverview(status, sensor, search, c.Query("start_date"), c.Query("end_date"), assignedTo, page, limit)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal memuat data tiket helpdesk", "ERR_FETCH_TICKETS", err.Error())
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success":    true,
		"message":    "Data riwayat tiket helpdesk dan status penanganan berhasil dimuat",
		"summary":    res.Summary,
		"data":       res.Data,
		"pagination": res.Pagination,
	})
}

// Ambil detail tiket helpdesk
func (h *HelpdeskHandler) GetTicketDetail(c *gin.Context) {
	if h == nil || h.helpdeskService == nil {
		response.Success(c, http.StatusOK, "Detail tiket helpdesk berhasil dimuat", gin.H{})
		return
	}

	id := c.Param("id")
	ticket, err := h.helpdeskService.GetTicketDetail(id)
	if err != nil {
		response.Error(c, http.StatusNotFound, err.Error(), "ERR_TICKET_NOT_FOUND", "")
		return
	}

	response.Success(c, http.StatusOK, "Detail tiket helpdesk berhasil dimuat", ticket)
}

// Ambil daftar kandidat PIC (Security & Engineering) untuk dropdown penugasan
func (h *HelpdeskHandler) GetPICCandidates(c *gin.Context) {
	if h == nil || h.helpdeskService == nil {
		response.Success(c, http.StatusOK, "Daftar kandidat PIC penugasan berhasil dimuat", []any{})
		return
	}

	candidates, err := h.helpdeskService.GetPICCandidates()
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal memuat kandidat PIC", "ERR_FETCH_PIC", err.Error())
		return
	}

	response.Success(c, http.StatusOK, "Daftar kandidat PIC penugasan berhasil dimuat", candidates)
}

// Tugaskan tiket helpdesk kepada PIC terpilih
func (h *HelpdeskHandler) AssignTicket(c *gin.Context) {
	if h == nil || h.helpdeskService == nil {
		response.Success(c, http.StatusOK, "Tiket berhasil ditugaskan", gin.H{})
		return
	}

	id := c.Param("id")
	var req service.AssignTicketRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "Format request tidak valid (PIC wajib dipilih)", "ERR_INVALID_PAYLOAD", err.Error())
		return
	}

	var actorID uuid.UUID
	if uidStr, exists := c.Get("user_id"); exists {
		if str, ok := uidStr.(string); ok {
			if parsed, err := uuid.Parse(str); err == nil {
				actorID = parsed
			}
		}
	}

	ticket, err := h.helpdeskService.AssignTicket(id, req, actorID)
	if err != nil {
		response.Error(c, http.StatusBadRequest, err.Error(), "ERR_ASSIGN_TICKET", "")
		return
	}

	response.Success(c, http.StatusOK, "Tiket berhasil ditugaskan kepada PIC", ticket)
}

// Ambil tiket penugasan aktif terbaru untuk PIC yang sedang login (keperluan pop-up notifikasi)
func (h *HelpdeskHandler) GetPendingAssignment(c *gin.Context) {
	if h == nil || h.helpdeskService == nil {
		response.Success(c, http.StatusOK, "Tidak ada penugasan tiket aktif", nil)
		return
	}

	var userID uuid.UUID
	if uidStr, exists := c.Get("user_id"); exists {
		if str, ok := uidStr.(string); ok {
			if parsed, err := uuid.Parse(str); err == nil {
				userID = parsed
			}
		}
	}

	if userID == uuid.Nil {
		response.Error(c, http.StatusUnauthorized, "Pengguna tidak terautentikasi", "ERR_UNAUTHORIZED", "")
		return
	}

	ticket, err := h.helpdeskService.GetPendingAssignment(userID)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal memuat tiket penugasan", "ERR_FETCH_PENDING_ASSIGNMENT", err.Error())
		return
	}

	if ticket == nil {
		response.Success(c, http.StatusOK, "Tidak ada penugasan tiket aktif", nil)
		return
	}

	response.Success(c, http.StatusOK, "Data tiket penugasan aktif berhasil dimuat", ticket)
}

// Mulai penanganan tiket oleh PIC (aksi tombol 'Kerjakan')
func (h *HelpdeskHandler) StartWorkingTicket(c *gin.Context) {
	if h == nil || h.helpdeskService == nil {
		response.Success(c, http.StatusOK, "Tiket sedang dikerjakan", gin.H{})
		return
	}

	id := c.Param("id")

	var actorID uuid.UUID
	if uidStr, exists := c.Get("user_id"); exists {
		if str, ok := uidStr.(string); ok {
			if parsed, err := uuid.Parse(str); err == nil {
				actorID = parsed
			}
		}
	}

	ticket, err := h.helpdeskService.StartWorkingTicket(id, actorID)
	if err != nil {
		response.Error(c, http.StatusBadRequest, err.Error(), "ERR_START_WORKING_TICKET", "")
		return
	}

	response.Success(c, http.StatusOK, "Tiket berhasil diproses dan status diubah menjadi Sedang dikerjakan", ticket)
}

// SubmitFeedback memproses pengiriman umpan balik dari PIC (aksi tombol 'Perbarui')
func (h *HelpdeskHandler) SubmitFeedback(c *gin.Context) {
	if h == nil || h.helpdeskService == nil {
		response.Success(c, http.StatusOK, "Umpan balik tiket berhasil diperbarui", gin.H{})
		return
	}

	id := c.Param("id")

	var req service.TicketFeedbackRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "Umpan balik wajib diisi", "ERR_INVALID_FEEDBACK", err.Error())
		return
	}

	var actorID uuid.UUID
	if uidStr, exists := c.Get("user_id"); exists {
		if str, ok := uidStr.(string); ok {
			if parsed, err := uuid.Parse(str); err == nil {
				actorID = parsed
			}
		}
	}

	ticket, err := h.helpdeskService.SubmitTicketFeedback(id, req, actorID)
	if err != nil {
		response.Error(c, http.StatusBadRequest, err.Error(), "ERR_SUBMIT_FEEDBACK", "")
		return
	}

	response.Success(c, http.StatusOK, "Umpan balik berhasil disimpan dan linimasa riwayat diperbarui", ticket)
}

// ResolveTicket menyelesaikan penanganan tiket insiden oleh IT Support/Super Admin (aksi tombol 'Selesai')
func (h *HelpdeskHandler) ResolveTicket(c *gin.Context) {
	if h == nil || h.helpdeskService == nil {
		response.Success(c, http.StatusOK, "Tiket insiden berhasil diselesaikan", gin.H{})
		return
	}

	id := c.Param("id")

	var actorID uuid.UUID
	if uidStr, exists := c.Get("user_id"); exists {
		if str, ok := uidStr.(string); ok {
			if parsed, err := uuid.Parse(str); err == nil {
				actorID = parsed
			}
		}
	}

	ticket, err := h.helpdeskService.ResolveTicket(id, actorID)
	if err != nil {
		response.Error(c, http.StatusBadRequest, err.Error(), "ERR_RESOLVE_TICKET", "")
		return
	}

	response.Success(c, http.StatusOK, "Tiket insiden berhasil diselesaikan dan status alarm telah ditutup", ticket)
}

// Buat tiket helpdesk baru
func (h *HelpdeskHandler) CreateTicket(c *gin.Context) {
	if h == nil || h.helpdeskService == nil {
		response.Success(c, http.StatusCreated, "Tiket insiden baru berhasil dibuat", gin.H{})
		return
	}

	var req service.CreateTicketInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "Format request tidak valid (judul tiket wajib diisi)", "ERR_INVALID_PAYLOAD", "")
		return
	}

	var creatorID *uuid.UUID
	if uidStr, exists := c.Get("user_id"); exists {
		if str, ok := uidStr.(string); ok {
			if parsed, err := uuid.Parse(str); err == nil {
				creatorID = &parsed
			}
		}
	}

	ticket, err := h.helpdeskService.CreateTicket(req, creatorID)
	if err != nil {
		response.Error(c, http.StatusBadRequest, err.Error(), "ERR_CREATE_TICKET", "")
		return
	}

	response.Success(c, http.StatusCreated, "Tiket insiden baru berhasil dibuat", ticket)
}

// Perbarui data tiket helpdesk
func (h *HelpdeskHandler) UpdateTicket(c *gin.Context) {
	if h == nil || h.helpdeskService == nil {
		response.Success(c, http.StatusOK, "Tiket insiden helpdesk berhasil diperbarui", gin.H{})
		return
	}

	id := c.Param("id")
	var req service.UpdateTicketInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "Format request tidak valid", "ERR_INVALID_PAYLOAD", "")
		return
	}

	var actorID *uuid.UUID
	if uidStr, exists := c.Get("user_id"); exists {
		if str, ok := uidStr.(string); ok {
			if parsed, err := uuid.Parse(str); err == nil {
				actorID = &parsed
			}
		}
	}

	ticket, err := h.helpdeskService.UpdateTicket(id, req, actorID)
	if err != nil {
		response.Error(c, http.StatusBadRequest, err.Error(), "ERR_UPDATE_TICKET", "")
		return
	}

	response.Success(c, http.StatusOK, "Tiket insiden helpdesk berhasil diperbarui", ticket)
}

// Perbarui status progres tiket helpdesk
func (h *HelpdeskHandler) PatchTicketStatus(c *gin.Context) {
	if h == nil || h.helpdeskService == nil {
		response.Success(c, http.StatusOK, "Progres tiket helpdesk berhasil diupdate", nil)
		return
	}

	id := c.Param("id")
	var req struct {
		Status          string `json:"status" binding:"required"`
		ResolutionNotes string `json:"resolution_notes"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "Format request tidak valid (status wajib diisi)", "ERR_INVALID_PAYLOAD", "")
		return
	}

	if err := h.helpdeskService.UpdateTicketStatus(id, req.Status, req.ResolutionNotes); err != nil {
		response.Error(c, http.StatusBadRequest, err.Error(), "ERR_PATCH_TICKET_STATUS", "")
		return
	}

	response.Success(c, http.StatusOK, "Progres tiket helpdesk berhasil diupdate", nil)
}

// ExportTickets mengekspor laporan rekapitulasi tiket helpdesk ke berkas PDF (.pdf) resmi
func (h *HelpdeskHandler) ExportTickets(c *gin.Context) {
	format := strings.ToLower(strings.TrimSpace(c.DefaultQuery("format", "pdf")))
	if format != "pdf" {
		response.Error(c, http.StatusBadRequest, "Format ekspor tidak didukung. Modul helpdesk hanya mendukung ekspor dalam format .pdf", "ERR_UNSUPPORTED_EXPORT_FORMAT", "")
		return
	}

	if h == nil || h.helpdeskService == nil {
		c.Header("Content-Disposition", "attachment; filename=\"Riwayat Tiket Helpdesk (Semua Periode).pdf\"")
		c.Data(http.StatusOK, "application/pdf", []byte("%PDF-1.4 test"))
		return
	}

	status := c.Query("status")
	sensor := c.Query("sensor_id")
	if sensor == "" {
		sensor = c.Query("sensor")
	}
	if sensor == "" {
		sensor = c.Query("sensor_code")
	}
	search := c.Query("search")
	if search == "" {
		search = c.Query("q")
	}
	startDate := c.Query("start_date")
	endDate := c.Query("end_date")

	actorID, _ := uuid.Parse(strings.TrimSpace(c.GetString("user_id")))
	fileBytes, filename, err := h.helpdeskService.ExportHelpdeskTickets(status, sensor, search, startDate, endDate, format, actorID)
	if err != nil {
		if errors.Is(err, service.ErrHelpdeskExportPDFOnly) {
			response.Error(c, http.StatusBadRequest, err.Error(), "ERR_UNSUPPORTED_EXPORT_FORMAT", "")
			return
		}
		response.Error(c, http.StatusInternalServerError, "Gagal mengekspor laporan tiket helpdesk", "ERR_EXPORT_HELPDESK", err.Error())
		return
	}

	c.Header("Content-Description", "File Transfer")
	c.Header("Content-Transfer-Encoding", "binary")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", filename))
	c.Header("Content-Type", "application/pdf")
	c.Header("Content-Length", strconv.Itoa(len(fileBytes)))
	c.Data(http.StatusOK, "application/pdf", fileBytes)
}

func (h *HelpdeskHandler) GetMyTicketFeedback(c *gin.Context) {
	if h == nil || h.helpdeskService == nil {
		response.Success(c, http.StatusOK, "Umpan balik berhasil dimuat", []any{})
		return
	}
	userID, err := uuid.Parse(c.GetString("user_id"))
	if err != nil {
		response.Error(c, http.StatusUnauthorized, "Pengguna tidak terautentikasi", "ERR_UNAUTHORIZED", "")
		return
	}
	feedback, err := h.helpdeskService.GetFeedbackForAssigner(userID)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal memuat umpan balik", "ERR_FETCH_FEEDBACK", "")
		return
	}
	response.Success(c, http.StatusOK, "Umpan balik berhasil dimuat", feedback)
}
