package handler

import (
	"net/http"
	"strconv"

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

// Ambil daftar tiket helpdesk
func (h *HelpdeskHandler) GetTickets(c *gin.Context) {
	if h == nil || h.helpdeskService == nil {
		response.SuccessWithPagination(c, http.StatusOK, "Data riwayat tiket helpdesk dan status penanganan berhasil dimuat", []any{}, response.PaginationMeta{
			CurrentPage:  1,
			PerPage:      20,
			TotalRecords: 0,
			TotalPages:   0,
		})
		return
	}

	status := c.Query("status")
	severity := c.Query("severity")
	search := c.Query("search")
	if search == "" {
		search = c.Query("q")
	}

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))

	tickets, pagination, err := h.helpdeskService.GetTickets(status, severity, search, page, limit)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal memuat data tiket helpdesk", "ERR_FETCH_TICKETS", err.Error())
		return
	}

	response.SuccessWithPagination(c, http.StatusOK, "Data riwayat tiket helpdesk dan status penanganan berhasil dimuat", tickets, pagination)
}

// Ambil detail tiket helpdesk
func (h *HelpdeskHandler) GetTicketDetail(c *gin.Context) {
	if h == nil || h.helpdeskService == nil {
		response.Success(c, http.StatusOK, "Detail tiket helpdesk berhasil dimuat", gin.H{})
		return
	}

	id := c.Param("id")
	ticket, err := h.helpdeskService.GetTicketByID(id)
	if err != nil {
		response.Error(c, http.StatusNotFound, err.Error(), "ERR_TICKET_NOT_FOUND", "")
		return
	}

	response.Success(c, http.StatusOK, "Detail tiket helpdesk berhasil dimuat", ticket)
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
