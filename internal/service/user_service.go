package service

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"
	"server-room-auth/pkg/response"
	"server-room-auth/pkg/utils"

	"github.com/google/uuid"
)

type UserService struct {
	userRepo *repository.UserRepository
}

func NewUserService(repo *repository.UserRepository) *UserService {
	return &UserService{userRepo: repo}
}

// Data pengguna untuk response API
type UserResponseItem struct {
	ID                uuid.UUID  `json:"id"`
	NIK               string     `json:"nik"`
	Nama              string     `json:"nama"`
	Role              string     `json:"role"`
	TipePegawai       string     `json:"tipe_pegawai"`
	IsActive          bool       `json:"is_active"`
	NoHP              string     `json:"no_hp"`
	IDTelegram        string     `json:"id_telegram"`
	IsTelegramEnabled bool       `json:"is_telegram_enabled"`
	Jabatan           string     `json:"jabatan"`
	Unit              string     `json:"unit"`
	LastLogin         *time.Time `json:"last_login,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

// Ringkasan jumlah pengguna
type UserSummary struct {
	TotalUsers  int64 `json:"total_users"`
	ActiveUsers int64 `json:"active_users"`
	RolesCount  int64 `json:"roles_count"`
}

type UserListResponse struct {
	Summary    UserSummary             `json:"summary"`
	Pagination response.PaginationMeta `json:"pagination"`
	Data       []UserResponseItem      `json:"data"`
}

// Request pembuatan pengguna baru
type CreateUserRequest struct {
	Nama               string `json:"nama"`
	NIK                string `json:"nik"`
	NoHP               string `json:"no_hp"`
	IDTelegram         string `json:"id_telegram"`
	IsTelegramEnabled  *bool  `json:"is_telegram_enabled"`
	Role               string `json:"role"`
	TipePegawai        string `json:"tipe_pegawai"`
	IsActive           *bool  `json:"is_active"`
	Jabatan            string `json:"jabatan"`
	Unit               string `json:"unit"`
	Password           string `json:"password"`
	KonfirmasiPassword string `json:"konfirmasi_password"`
}

// Request pembaruan data pengguna
type UpdateUserRequest struct {
	Nama               string `json:"nama"`
	NIK                string `json:"nik"`
	NoHP               string `json:"no_hp"`
	IDTelegram         string `json:"id_telegram"`
	IsTelegramEnabled  *bool  `json:"is_telegram_enabled"`
	Role               string `json:"role"`
	TipePegawai        string `json:"tipe_pegawai"`
	IsActive           *bool  `json:"is_active"`
	Jabatan            string `json:"jabatan"`
	Unit               string `json:"unit"`
	Password           string `json:"password"`
	KonfirmasiPassword string `json:"konfirmasi_password"`
}

// Normalisasi tipe pegawai ke konstanta resmi (Internal / Eksternal)
func normalizeEmployeeType(empType, nik, role string) (string, error) {
	clean := strings.TrimSpace(empType)
	if clean == "" {
		if strings.EqualFold(role, model.RoleGuest) || strings.EqualFold(nik, "guest") {
			return model.EmployeeTypeEksternal, nil
		}
		return model.EmployeeTypeInternal, nil
	}
	if strings.EqualFold(clean, "internal") {
		return model.EmployeeTypeInternal, nil
	}
	if strings.EqualFold(clean, "eksternal") || strings.EqualFold(clean, "external") {
		return model.EmployeeTypeEksternal, nil
	}
	return "", errors.New("Tipe pegawai tidak valid. Pilihan: Internal, Eksternal")
}

// Konversi model User ke UserResponseItem
func toUserResponseItem(u model.User) UserResponseItem {
	tipePegawai := u.TipePegawai
	if tipePegawai == "" || tipePegawai == "-" {
		if strings.EqualFold(u.Role, model.RoleGuest) || strings.EqualFold(u.NIK, "guest") {
			tipePegawai = model.EmployeeTypeEksternal
		} else {
			tipePegawai = model.EmployeeTypeInternal
		}
	}

	return UserResponseItem{
		ID:                u.ID,
		NIK:               u.NIK,
		Nama:              u.Nama,
		Role:              u.Role,
		TipePegawai:       tipePegawai,
		IsActive:          u.IsActive,
		NoHP:              u.NoHP,
		IDTelegram:        u.IDTelegram,
		IsTelegramEnabled: u.IsTelegramEnabled,
		Jabatan:           u.Jabatan,
		Unit:              u.Unit,
		LastLogin:         u.LastLogin,
		CreatedAt:         u.CreatedAt,
		UpdatedAt:         u.UpdatedAt,
	}
}

// Ambil seluruh data pengguna dengan filter dan paginasi
func (s *UserService) GetAllUsers(search, role, status string, page, limit int) (*UserListResponse, error) {
	users, total, err := s.userRepo.GetAllUsers(search, role, status, page, limit)
	if err != nil {
		return nil, err
	}

	tot, act, roles, _ := s.userRepo.GetUserSummary()

	if page <= 0 {
		page = 1
	}
	totalPages := 1
	if limit > 0 {
		totalPages = int((total + int64(limit) - 1) / int64(limit))
		if totalPages == 0 {
			totalPages = 1
		}
	} else {
		limit = int(total)
	}

	items := make([]UserResponseItem, 0, len(users))
	for _, u := range users {
		items = append(items, toUserResponseItem(u))
	}

	return &UserListResponse{
		Summary: UserSummary{
			TotalUsers:  tot,
			ActiveUsers: act,
			RolesCount:  roles,
		},
		Pagination: response.PaginationMeta{
			CurrentPage:  page,
			PerPage:      limit,
			TotalRecords: total,
			TotalPages:   totalPages,
		},
		Data: items,
	}, nil
}

// Buat data pengguna baru
func (s *UserService) CreateUser(req CreateUserRequest) (*UserResponseItem, error) {
	// Validasi seluruh field wajib
	if strings.TrimSpace(req.Nama) == "" {
		return nil, errors.New("Nama lengkap wajib diisi")
	}
	if strings.TrimSpace(req.NIK) == "" {
		return nil, errors.New("NIK wajib diisi")
	}
	if strings.TrimSpace(req.Jabatan) == "" {
		return nil, errors.New("Jabatan wajib diisi")
	}
	if strings.TrimSpace(req.Unit) == "" {
		return nil, errors.New("Unit kerja wajib diisi")
	}
	if strings.TrimSpace(req.NoHP) == "" {
		return nil, errors.New("Nomor HP wajib diisi")
	}
	if strings.TrimSpace(req.Password) == "" {
		return nil, errors.New("Password wajib diisi")
	}
	if len(req.Password) < 6 {
		return nil, errors.New("Password minimal terdiri dari 6 karakter")
	}
	if req.KonfirmasiPassword != "" && req.Password != req.KonfirmasiPassword {
		return nil, errors.New("Konfirmasi password tidak cocok dengan password")
	}

	// Validasi role
	cleanRole := strings.TrimSpace(req.Role)
	if cleanRole == "" {
		return nil, errors.New("Role wajib diisi")
	}
	if !model.IsValidRole(cleanRole) {
		return nil, errors.New("Role tidak valid. Pilihan role: Super Admin, IT Support, Engineering, Security, Manajemen, Guest")
	}

	// Validasi jabatan resmi
	cleanJabatan := strings.TrimSpace(req.Jabatan)
	if !model.IsValidPosition(cleanJabatan) {
		return nil, errors.New("Jabatan tidak valid. Pilihan: Penanggung Jawab Informasi dan Teknologi, IT Support, Koordinator-Security, Security, Ka. Unit-Umum RT, Umum RT, Umum RT-IPSRS, Direktur, Ka. Umum dan Keuangan, Ka. Bidang Yanmed, Ka. Bidang Jangmed, -")
	}

	// Validasi unit kerja resmi
	cleanUnit := strings.TrimSpace(req.Unit)
	if !model.IsValidUnit(cleanUnit) {
		return nil, errors.New("Unit kerja tidak valid. Pilihan: IT, Security, IPSRS, Umum RT, Direksi, Pelayanan Medik, Penunjang Medik, -")
	}

	// Validasi tipe pegawai
	if strings.TrimSpace(req.TipePegawai) == "" {
		return nil, errors.New("Tipe pegawai wajib diisi (Pilihan: Internal, Eksternal)")
	}
	cleanTipePegawai, err := normalizeEmployeeType(req.TipePegawai, req.NIK, cleanRole)
	if err != nil {
		return nil, err
	}

	// Validasi ID Telegram (wajib diisi, jika belum punya wajib diisi "-")
	cleanIDTelegram := strings.TrimSpace(req.IDTelegram)
	if cleanIDTelegram == "" {
		return nil, errors.New("ID Telegram wajib diisi (isi '-' jika belum memiliki akun Telegram)")
	}

	// Cek duplikasi NIK
	existingUser, err := s.userRepo.FindByNIK(strings.TrimSpace(req.NIK))
	if err == nil && existingUser != nil {
		return nil, errors.New("NIK sudah terdaftar dalam sistem")
	}

	isActive := true
	if req.IsActive != nil {
		isActive = *req.IsActive
	}

	isTelegramEnabled := false
	if cleanIDTelegram != "-" && isActive {
		if req.IsTelegramEnabled != nil {
			isTelegramEnabled = *req.IsTelegramEnabled
		} else {
			isTelegramEnabled = true
		}
	} else {
		isTelegramEnabled = false
	}

	hashedPass, err := utils.HashPassword(req.Password)
	if err != nil {
		return nil, errors.New("Gagal memproses enkripsi password")
	}

	now := time.Now()
	newUser := model.User{
		ID:                uuid.New(),
		NIK:               strings.TrimSpace(req.NIK),
		Nama:              strings.TrimSpace(req.Nama),
		Jabatan:           cleanJabatan,
		Unit:              cleanUnit,
		TipePegawai:       cleanTipePegawai,
		NoHP:              strings.TrimSpace(req.NoHP),
		IDTelegram:        cleanIDTelegram,
		IsTelegramEnabled: isTelegramEnabled,
		PasswordHash:      hashedPass,
		Role:              cleanRole,
		IsActive:          isActive,
		CreatedAt:         now,
		UpdatedAt:         now,
	}

	// Simpan ke database
	if err := s.userRepo.CreateUser(&newUser); err != nil {
		return nil, fmt.Errorf("gagal menyimpan pengguna ke database: %w", err)
	}

	item := toUserResponseItem(newUser)
	return &item, nil
}

// Ambil detail pengguna berdasarkan ID atau NIK
func (s *UserService) GetUserByID(id string) (*UserResponseItem, error) {
	user, err := s.userRepo.FindByID(strings.TrimSpace(id))
	if err != nil || user == nil {
		return nil, errors.New("Pengguna tidak ditemukan")
	}

	item := toUserResponseItem(*user)
	return &item, nil
}

// Perbarui data pengguna
func (s *UserService) UpdateUser(id string, req UpdateUserRequest) (*UserResponseItem, error) {
	user, err := s.userRepo.FindByID(strings.TrimSpace(id))
	if err != nil || user == nil {
		return nil, errors.New("Pengguna tidak ditemukan")
	}

	if strings.TrimSpace(req.Nama) != "" {
		user.Nama = strings.TrimSpace(req.Nama)
	}

	if cleanNIK := strings.TrimSpace(req.NIK); cleanNIK != "" && cleanNIK != user.NIK {
		existing, err := s.userRepo.FindByNIK(cleanNIK)
		if err == nil && existing != nil && existing.ID != user.ID {
			return nil, errors.New("NIK sudah terdaftar dalam sistem")
		}
		user.NIK = cleanNIK
	}

	if req.NoHP != "" {
		user.NoHP = strings.TrimSpace(req.NoHP)
	}
	if req.IDTelegram != "" {
		cleanIDTele := strings.TrimSpace(req.IDTelegram)
		user.IDTelegram = cleanIDTele
		if cleanIDTele == "-" || cleanIDTele == "" {
			user.IsTelegramEnabled = false
		}
	}
	if req.IsTelegramEnabled != nil {
		if user.IDTelegram != "-" && user.IDTelegram != "" {
			user.IsTelegramEnabled = *req.IsTelegramEnabled
		} else {
			user.IsTelegramEnabled = false
		}
	}
	if strings.TrimSpace(req.Jabatan) != "" {
		cleanJabatan := strings.TrimSpace(req.Jabatan)
		if !model.IsValidPosition(cleanJabatan) {
			return nil, errors.New("Jabatan tidak valid. Pilihan: Penanggung Jawab Informasi dan Teknologi, IT Support, Koordinator-Security, Security, Ka. Unit-Umum RT, Umum RT, Umum RT-IPSRS, Direktur, Ka. Umum dan Keuangan, Ka. Bidang Yanmed, Ka. Bidang Jangmed, -")
		}
		user.Jabatan = cleanJabatan
	}
	if strings.TrimSpace(req.Unit) != "" {
		cleanUnit := strings.TrimSpace(req.Unit)
		if !model.IsValidUnit(cleanUnit) {
			return nil, errors.New("Unit kerja tidak valid. Pilihan: IT, Security, IPSRS, Umum RT, Direksi, Pelayanan Medik, Penunjang Medik, -")
		}
		user.Unit = cleanUnit
	}
	if strings.TrimSpace(req.TipePegawai) != "" {
		cleanTipe, err := normalizeEmployeeType(req.TipePegawai, user.NIK, user.Role)
		if err != nil {
			return nil, err
		}
		user.TipePegawai = cleanTipe
	}

	if cleanRole := strings.TrimSpace(req.Role); cleanRole != "" {
		if !model.IsValidRole(cleanRole) {
			return nil, errors.New("Role tidak valid. Pilihan role: Super Admin, IT Support, Engineering, Security, Manajemen, Guest")
		}
		user.Role = cleanRole
	}

	if req.IsActive != nil {
		user.IsActive = *req.IsActive
	}

	// Apabila user nonaktif atau ID Telegram "-", matikan notifikasi Telegram
	if !user.IsActive || user.IDTelegram == "-" || user.IDTelegram == "" {
		user.IsTelegramEnabled = false
	}

	// Update password jika diisi
	newPass := strings.TrimSpace(req.Password)
	if newPass != "" {
		if len(newPass) < 6 {
			return nil, errors.New("Password baru minimal terdiri dari 6 karakter")
		}
		if req.KonfirmasiPassword != "" && newPass != strings.TrimSpace(req.KonfirmasiPassword) {
			return nil, errors.New("Konfirmasi password tidak cocok dengan password baru")
		}
		hashed, err := utils.HashPassword(newPass)
		if err != nil {
			return nil, errors.New("Gagal memproses enkripsi password baru")
		}
		user.PasswordHash = hashed
	}

	user.UpdatedAt = time.Now()
	if err := s.userRepo.UpdateUser(user); err != nil {
		return nil, fmt.Errorf("gagal memperbarui pengguna di database: %w", err)
	}

	item := toUserResponseItem(*user)
	return &item, nil
}

// Hapus data pengguna
func (s *UserService) DeleteUser(id string, currentAdminNIK string) error {
	user, err := s.userRepo.FindByID(strings.TrimSpace(id))
	if err != nil || user == nil {
		return errors.New("Pengguna tidak ditemukan")
	}

	// Cegah penghapusan akun yang sedang dipakai login
	if strings.TrimSpace(user.NIK) == strings.TrimSpace(currentAdminNIK) {
		return errors.New("Anda tidak diperbolehkan menghapus akun yang sedang aktif digunakan")
	}

	// Cegah penghapusan Super Admin terakhir
	if user.Role == model.RoleSuperAdmin {
		adminCount, err := s.userRepo.CountSuperAdmins()
		if err == nil && adminCount <= 1 {
			return errors.New("Tidak dapat menghapus satu-satunya akun Super Admin aktif di dalam sistem")
		}
	}

	return s.userRepo.DeleteUser(strings.TrimSpace(id))
}
