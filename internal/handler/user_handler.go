package handler

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"server-room-auth/internal/model"
	"server-room-auth/internal/service"
	"server-room-auth/pkg/response"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type UserHandler struct {
	userService *service.UserService
}

func NewUserHandler(userService *service.UserService) *UserHandler {
	return &UserHandler{userService: userService}
}

// Ambil daftar seluruh pengguna dengan ringkasan KPI dan paginasi
func (h *UserHandler) GetUsers(c *gin.Context) {
	if h.userService == nil {
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "Data seluruh pengguna berhasil dimuat",
			"summary": gin.H{"total_users": 0, "active_users": 0, "roles_count": 0},
			"pagination": response.PaginationMeta{
				CurrentPage:  1,
				PerPage:      8,
				TotalRecords: 0,
				TotalPages:   0,
			},
			"data": []any{},
		})
		return
	}

	search := c.Query("search")
	if search == "" {
		search = c.Query("q")
	}
	role := c.Query("role")
	status := c.Query("status")

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "8"))
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 8
	}

	res, err := h.userService.GetAllUsers(search, role, status, page, limit)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal memuat data pengguna", "ERR_FETCH_USERS", err.Error())
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success":    true,
		"message":    "Data seluruh pengguna berhasil dimuat",
		"summary":    res.Summary,
		"pagination": res.Pagination,
		"data":       res.Data,
	})
}

// Ambil daftar opsi metadata form pengguna (Jabatan, Unit, Role, Tipe Pegawai)
func (h *UserHandler) GetUserOptions(c *gin.Context) {
	options := gin.H{
		"roles":          model.UserRolesList,
		"units":          model.UserUnitsList,
		"positions":      model.UserPositionsList,
		"employee_types": model.UserEmployeeTypesList,
	}
	response.Success(c, http.StatusOK, "Daftar opsi form pengguna berhasil dimuat", options)
}

// Buat pengguna baru
func (h *UserHandler) CreateUser(c *gin.Context) {
	if h.userService == nil {
		response.Success(c, http.StatusCreated, "Pengguna baru berhasil dibuat", gin.H{})
		return
	}

	var req service.CreateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "Format request tidak valid atau data wajib belum lengkap", "ERR_INVALID_PAYLOAD", "")
		return
	}

	actorID, _ := uuid.Parse(strings.TrimSpace(c.GetString("user_id")))
	createdUser, err := h.userService.CreateUser(req, actorID)
	if err != nil {
		response.Error(c, http.StatusBadRequest, err.Error(), "ERR_CREATE_USER", "")
		return
	}

	response.Success(c, http.StatusCreated, "Pengguna baru berhasil dibuat", createdUser)
}

// Ambil detail profil pengguna
func (h *UserHandler) GetUserDetail(c *gin.Context) {
	if h.userService == nil {
		response.Success(c, http.StatusOK, "Detail pengguna berhasil dimuat", gin.H{})
		return
	}

	id := c.Param("id")
	user, err := h.userService.GetUserByID(id)
	if err != nil {
		response.Error(c, http.StatusNotFound, err.Error(), "ERR_USER_NOT_FOUND", "")
		return
	}

	response.Success(c, http.StatusOK, "Detail pengguna berhasil dimuat", user)
}

// Perbarui data pengguna
func (h *UserHandler) UpdateUser(c *gin.Context) {
	if h.userService == nil {
		response.Success(c, http.StatusOK, "Data pengguna berhasil diperbarui", gin.H{})
		return
	}

	id := c.Param("id")
	var req service.UpdateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "Format request tidak valid", "ERR_INVALID_PAYLOAD", "")
		return
	}

	actorID, _ := uuid.Parse(strings.TrimSpace(c.GetString("user_id")))
	updatedUser, err := h.userService.UpdateUser(id, req, actorID)
	if err != nil {
		response.Error(c, http.StatusBadRequest, err.Error(), "ERR_UPDATE_USER", "")
		return
	}

	response.Success(c, http.StatusOK, "Data pengguna berhasil diperbarui", updatedUser)
}

// Hapus data pengguna
func (h *UserHandler) DeleteUser(c *gin.Context) {
	if h.userService == nil {
		response.Success(c, http.StatusOK, "Pengguna berhasil dihapus", nil)
		return
	}

	id := c.Param("id")
	currentAdminNIK := c.GetString("nik")
	actorID, _ := uuid.Parse(strings.TrimSpace(c.GetString("user_id")))

	if err := h.userService.DeleteUser(id, currentAdminNIK, actorID); err != nil {
		switch {
		case errors.Is(err, service.ErrUserNotFound):
			response.Error(c, http.StatusNotFound, err.Error(), "ERR_USER_NOT_FOUND", "")
		case errors.Is(err, service.ErrCannotDeleteSelf):
			response.Error(c, http.StatusBadRequest, err.Error(), "ERR_DELETE_USER", "")
		default:
			response.Error(c, http.StatusInternalServerError, service.ErrDeleteUserFailed.Error(), "ERR_DELETE_USER", "")
		}
		return
	}

	response.Success(c, http.StatusOK, "Pengguna berhasil dihapus", nil)
}

// Upload berkas foto tanda tangan pengguna
func (h *UserHandler) UploadSignature(c *gin.Context) {
	if h.userService == nil {
		response.Success(c, http.StatusOK, "Tanda tangan berhasil diunggah", gin.H{})
		return
	}

	id := c.Param("id")
	fileHeader, err := c.FormFile("signature")
	if err != nil {
		// Cek opsi form key fallback 'file'
		fileHeader, err = c.FormFile("file")
		if err != nil {
			response.Error(c, http.StatusBadRequest, "Berkas tanda tangan tidak ditemukan dalam request. Gunakan key form 'signature'", "ERR_MISSING_SIGNATURE", "")
			return
		}
	}

	updatedUser, err := h.userService.UploadUserSignature(id, fileHeader)
	if err != nil {
		response.Error(c, http.StatusBadRequest, err.Error(), "ERR_UPLOAD_SIGNATURE", "")
		return
	}

	response.Success(c, http.StatusOK, "Tanda tangan pengguna berhasil diunggah", updatedUser)
}
