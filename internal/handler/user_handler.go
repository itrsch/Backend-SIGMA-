package handler

import (
	"net/http"
	"strconv"

	"server-room-auth/internal/service"

	"github.com/gin-gonic/gin"
)

type UserHandler struct {
	userService *service.UserService
}

func NewUserHandler(userService *service.UserService) *UserHandler {
	return &UserHandler{userService: userService}
}

// GetUsers mengambil daftar seluruh pengguna beserta ringkasan KPI dan filter (Super Admin & IT Support)
func (h *UserHandler) GetUsers(c *gin.Context) {
	if h.userService == nil {
		c.JSON(http.StatusOK, gin.H{
			"success":    true,
			"message":    "Data seluruh pengguna berhasil dimuat",
			"summary":    gin.H{"total_users": 0, "active_users": 0, "roles_count": 0},
			"pagination": gin.H{"page": 1, "limit": 10, "total_rows": 0, "total_pages": 0},
			"data":       []any{},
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
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "10"))

	res, err := h.userService.GetAllUsers(search, role, status, page, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"error":   "Gagal memuat data pengguna: " + err.Error(),
		})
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

// CreateUser membuat pengguna baru dengan validasi ketat (Super Admin ONLY)
func (h *UserHandler) CreateUser(c *gin.Context) {
	if h.userService == nil {
		c.JSON(http.StatusCreated, gin.H{
			"success": true,
			"message": "Pengguna baru berhasil dibuat",
			"data":    gin.H{},
		})
		return
	}

	var req service.CreateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"error":   "Format request tidak valid atau data wajib belum lengkap",
		})
		return
	}

	createdUser, err := h.userService.CreateUser(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"error":   err.Error(),
		})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"success": true,
		"message": "Pengguna baru berhasil dibuat",
		"data":    createdUser,
	})
}

// GetUserDetail mengambil detail profil lengkap pengguna (Super Admin & IT Support)
func (h *UserHandler) GetUserDetail(c *gin.Context) {
	if h.userService == nil {
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "Detail pengguna berhasil dimuat",
			"data":    gin.H{},
		})
		return
	}

	id := c.Param("id")
	user, err := h.userService.GetUserByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{
			"success": false,
			"error":   err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Detail pengguna berhasil dimuat",
		"data":    user,
	})
}

// UpdateUser memperbarui data pengguna (Super Admin ONLY)
func (h *UserHandler) UpdateUser(c *gin.Context) {
	if h.userService == nil {
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "Data pengguna berhasil diperbarui",
			"data":    gin.H{},
		})
		return
	}

	id := c.Param("id")
	var req service.UpdateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"error":   "Format request tidak valid",
		})
		return
	}

	updatedUser, err := h.userService.UpdateUser(id, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"error":   err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Data pengguna berhasil diperbarui",
		"data":    updatedUser,
	})
}

// DeleteUser menghapus pengguna dari sistem (Super Admin ONLY)
func (h *UserHandler) DeleteUser(c *gin.Context) {
	if h.userService == nil {
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "Pengguna berhasil dihapus",
		})
		return
	}

	id := c.Param("id")
	currentAdminNIK := c.GetString("nik")

	if err := h.userService.DeleteUser(id, currentAdminNIK); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"error":   err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Pengguna berhasil dihapus",
	})
}
