package handler

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"server-room-auth/internal/service"
	"server-room-auth/pkg/response"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type NotificationHandler struct {
	service *service.NotificationService
}

func NewNotificationHandler(svc *service.NotificationService) *NotificationHandler {
	return &NotificationHandler{service: svc}
}

// GET /api/secure/notifications?category=all|ticket|general&limit=6|all&unread_only=false
func (h *NotificationHandler) GetNotifications(c *gin.Context) {
	if h == nil || h.service == nil {
		response.Error(c, http.StatusServiceUnavailable, "Layanan notifikasi belum siap", "ERR_NOTIFICATION_UNAVAILABLE", "")
		return
	}

	userID, err := uuid.Parse(strings.TrimSpace(c.GetString("user_id")))
	if err != nil || userID == uuid.Nil {
		response.Error(c, http.StatusUnauthorized, "Sesi pengguna tidak valid", "ERR_UNAUTHORIZED", "")
		return
	}
	role := c.GetString("role")

	category := c.DefaultQuery("category", "all")

	limit := 6
	if lStr := strings.TrimSpace(c.Query("limit")); lStr != "" {
		if strings.EqualFold(lStr, "all") || lStr == "0" {
			limit = 0
		} else {
			l, err := strconv.Atoi(lStr)
			if err != nil || l < 1 || l > 500 {
				response.Error(c, http.StatusBadRequest, "Parameter limit harus berupa angka (1-500) atau 'all'", "ERR_INVALID_LIMIT", "")
				return
			}
			limit = l
		}
	}

	unreadOnly := strings.EqualFold(strings.TrimSpace(c.Query("unread_only")), "true")

	data, err := h.service.GetNotifications(userID, role, category, unreadOnly, limit)
	if err != nil {
		if errors.Is(err, service.ErrInvalidNotificationCategory) {
			response.Error(c, http.StatusBadRequest, err.Error(), "ERR_INVALID_NOTIFICATION_CATEGORY", "")
			return
		}
		response.Error(c, http.StatusInternalServerError, "Gagal memuat daftar notifikasi", "ERR_NOTIFICATION_FETCH", err.Error())
		return
	}

	response.Success(c, http.StatusOK, "Daftar notifikasi berhasil dimuat", data)
}

// GET /api/secure/notifications/unread-count
func (h *NotificationHandler) GetUnreadCount(c *gin.Context) {
	if h == nil || h.service == nil {
		response.Error(c, http.StatusServiceUnavailable, "Layanan notifikasi belum siap", "ERR_NOTIFICATION_UNAVAILABLE", "")
		return
	}

	userID, err := uuid.Parse(strings.TrimSpace(c.GetString("user_id")))
	if err != nil || userID == uuid.Nil {
		response.Error(c, http.StatusUnauthorized, "Sesi pengguna tidak valid", "ERR_UNAUTHORIZED", "")
		return
	}
	role := c.GetString("role")

	summary, err := h.service.GetUnreadCount(userID, role)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal memuat ringkasan notifikasi belum dibaca", "ERR_NOTIFICATION_SUMMARY", err.Error())
		return
	}

	response.Success(c, http.StatusOK, "Ringkasan notifikasi belum dibaca berhasil dimuat", summary)
}

// PATCH /api/secure/notifications/:id/read
func (h *NotificationHandler) MarkAsRead(c *gin.Context) {
	if h == nil || h.service == nil {
		response.Error(c, http.StatusServiceUnavailable, "Layanan notifikasi belum siap", "ERR_NOTIFICATION_UNAVAILABLE", "")
		return
	}

	userID, err := uuid.Parse(strings.TrimSpace(c.GetString("user_id")))
	if err != nil || userID == uuid.Nil {
		response.Error(c, http.StatusUnauthorized, "Sesi pengguna tidak valid", "ERR_UNAUTHORIZED", "")
		return
	}
	role := c.GetString("role")

	notifID, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil || notifID == uuid.Nil {
		response.Error(c, http.StatusBadRequest, "Format ID notifikasi tidak valid", "ERR_INVALID_NOTIFICATION_ID", "")
		return
	}

	result, err := h.service.MarkAsRead(userID, role, notifID)
	if err != nil {
		if errors.Is(err, service.ErrNotificationNotFound) {
			response.Error(c, http.StatusNotFound, err.Error(), "ERR_NOTIFICATION_NOT_FOUND", "")
			return
		}
		response.Error(c, http.StatusInternalServerError, "Gagal menandai notifikasi sebagai dibaca", "ERR_NOTIFICATION_READ", err.Error())
		return
	}

	response.Success(c, http.StatusOK, "Notifikasi ditandai telah dibaca", result)
}

// PATCH /api/secure/notifications/read-all?category=all|ticket|general
func (h *NotificationHandler) MarkAllAsRead(c *gin.Context) {
	if h == nil || h.service == nil {
		response.Error(c, http.StatusServiceUnavailable, "Layanan notifikasi belum siap", "ERR_NOTIFICATION_UNAVAILABLE", "")
		return
	}

	userID, err := uuid.Parse(strings.TrimSpace(c.GetString("user_id")))
	if err != nil || userID == uuid.Nil {
		response.Error(c, http.StatusUnauthorized, "Sesi pengguna tidak valid", "ERR_UNAUTHORIZED", "")
		return
	}
	role := c.GetString("role")
	category := c.DefaultQuery("category", "all")

	result, err := h.service.MarkAllAsRead(userID, role, category)
	if err != nil {
		if errors.Is(err, service.ErrInvalidNotificationCategory) {
			response.Error(c, http.StatusBadRequest, err.Error(), "ERR_INVALID_NOTIFICATION_CATEGORY", "")
			return
		}
		response.Error(c, http.StatusInternalServerError, "Gagal menandai semua notifikasi sebagai dibaca", "ERR_NOTIFICATION_READ_ALL", err.Error())
		return
	}

	response.Success(c, http.StatusOK, "Semua notifikasi ditandai telah dibaca", result)
}
