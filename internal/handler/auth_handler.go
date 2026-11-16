package handler

import (
	"log"
	"net/http"

	"server-room-auth/internal/service"
	"server-room-auth/pkg/response"

	"github.com/gin-gonic/gin"
)

type AuthHandler struct {
	authService     *service.AuthService
	auditLogService *service.AuditLogService
}

func NewAuthHandler(authService *service.AuthService, auditLogService ...*service.AuditLogService) *AuthHandler {
	var as *service.AuditLogService
	if len(auditLogService) > 0 && auditLogService[0] != nil {
		as = auditLogService[0]
	}
	return &AuthHandler{
		authService:     authService,
		auditLogService: as,
	}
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

	token, sessionJTI, user, err := h.authService.Login(req.NIK, req.Password)
	if err != nil {
		response.Error(c, http.StatusUnauthorized, err.Error(), "ERR_AUTH_FAILED", "")
		return
	}

	// Catat aktivitas login ke audit log (wajib sukses sebelum menerbitkan token)
	if h.auditLogService != nil {
		recordLog, err := h.auditLogService.RecordLogin(&user.ID, user.Nama, user.GetNIK(), user.Role, c.ClientIP(), sessionJTI)
		if err != nil {
			log.Printf("[AUDIT LOG ERROR] Gagal mencatat riwayat login: %v", err)
			response.Error(c, http.StatusInternalServerError, "Gagal menginisialisasi sesi login", "ERR_AUDIT_LOG_FAILED", "")
			return
		}
		if recordLog != nil {
			user.LastLogin = &recordLog.LoginAt
		}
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
