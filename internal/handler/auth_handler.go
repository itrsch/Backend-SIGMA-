package handler

import (
	"net/http"

	"server-room-auth/internal/service"
	"server-room-auth/pkg/response"

	"github.com/gin-gonic/gin"
)

type AuthHandler struct {
	authService *service.AuthService
}

func NewAuthHandler(service *service.AuthService) *AuthHandler {
	return &AuthHandler{authService: service}
}

type LoginRequest struct {
	NIK      string `json:"nik" binding:"required"`
	Password string `json:"password" binding:"required"`
}

func (h *AuthHandler) Login(c *gin.Context) {
	var req LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "Format request tidak valid (nik dan password wajib diisi)", "ERR_INVALID_PAYLOAD", "")
		return
	}

	// Simpan NIK ke context untuk audit logger
	c.Set("attempted_nik", req.NIK)

	token, user, err := h.authService.Login(req.NIK, req.Password)
	if err != nil {
		response.Error(c, http.StatusUnauthorized, err.Error(), "ERR_AUTH_FAILED", "")
		return
	}

	response.Success(c, http.StatusOK, "Login berhasil", gin.H{
		"token": token,
		"user": gin.H{
			"id":                  user.ID,
			"nik":                 user.GetNIK(),
			"nama":                user.Nama,
			"role":                user.Role,
			"jabatan":             user.Jabatan,
			"unit":                user.Unit,
			"tipe_pegawai":        user.TipePegawai,
			"id_telegram":         user.IDTelegram,
			"is_telegram_enabled": user.IsTelegramEnabled,
			"last_login":          user.LastLogin,
		},
	})
}
