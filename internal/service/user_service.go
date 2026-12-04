package service

import (
	"errors"
	"fmt"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"time"

	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"
	"server-room-auth/pkg/response"
	"server-room-auth/pkg/utils"

	"github.com/google/uuid"
)

var (
	ErrUserNotFound     = errors.New("Pengguna tidak ditemukan")
	ErrCannotDeleteSelf = errors.New("Anda tidak diperbolehkan menghapus akun anda sendiri")
	ErrDeleteUserFailed = errors.New("Gagal menghapus data pengguna, silakan coba beberapa saat lagi")
)

type UserService struct {
	userRepo            *repository.UserRepository
	notificationService *NotificationService
}

func NewUserService(repo *repository.UserRepository) *UserService {
	return &UserService{userRepo: repo}
}

// Pasang layanan notifikasi web pada UserService
func (s *UserService) SetNotificationService(svc *NotificationService) {
	s.notificationService = svc
}

// Data pengguna untuk response API
type UserResponseItem struct {
	ID                uuid.UUID  `json:"id"`
	NIK               string     `json:"nik"`
	Name              string     `json:"name"`
	Role              string     `json:"role"`
	EmployeeType      string     `json:"employee_type"`
	IsActive          bool       `json:"is_active"`
	PhoneNumber       string     `json:"phone_number"`
	IDTelegram        string     `json:"id_telegram"`
	IsTelegramEnabled bool       `json:"is_telegram_enabled"`
	Position          string     `json:"position"`
	Unit              string     `json:"unit"`
	SignatureURL      string     `json:"signature_url"`
	LastLogin         *time.Time `json:"last_login"`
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
	Name               string `json:"name"`
	Nama               string `json:"nama"`
	NIK                string `json:"nik"`
	PhoneNumber        string `json:"phone_number"`
	NoHP               string `json:"no_hp"`
	IDTelegram         string `json:"id_telegram"`
	IsTelegramEnabled  *bool  `json:"is_telegram_enabled"`
	Role               string `json:"role"`
	EmployeeType       string `json:"employee_type"`
	TipePegawai        string `json:"tipe_pegawai"`
	IsActive           *bool  `json:"is_active"`
	Position           string `json:"position"`
	Jabatan            string `json:"jabatan"`
	Unit               string `json:"unit"`
	SignatureURL       string `json:"signature_url"`
	Password           string `json:"password"`
	ConfirmPassword    string `json:"confirm_password"`
	KonfirmasiPassword string `json:"konfirmasi_password"`
}

// Request pembaruan data pengguna
type UpdateUserRequest struct {
	Name               string `json:"name"`
	Nama               string `json:"nama"`
	NIK                string `json:"nik"`
	PhoneNumber        string `json:"phone_number"`
	NoHP               string `json:"no_hp"`
	IDTelegram         string `json:"id_telegram"`
	IsTelegramEnabled  *bool  `json:"is_telegram_enabled"`
	Role               string `json:"role"`
	EmployeeType       string `json:"employee_type"`
	TipePegawai        string `json:"tipe_pegawai"`
	IsActive           *bool  `json:"is_active"`
	Position           string `json:"position"`
	Jabatan            string `json:"jabatan"`
	Unit               string `json:"unit"`
	SignatureURL       string `json:"signature_url"`
	Password           string `json:"password"`
	ConfirmPassword    string `json:"confirm_password"`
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
	return "", errors.New("Tipe pegawai tidak valid")
}

// Cek apakah ID Telegram hanya berisi angka positif
func isValidTelegramID(id string) bool {
	if id == "" {
		return false
	}
	for _, r := range id {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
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
		Name:              u.Nama,
		Role:              u.Role,
		EmployeeType:      tipePegawai,
		IsActive:          u.IsActive,
		PhoneNumber:       u.NoHP,
		IDTelegram:        u.IDTelegram,
		IsTelegramEnabled: u.IsTelegramEnabled,
		Position:          u.Jabatan,
		Unit:              u.Unit,
		SignatureURL:      u.SignatureURL,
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
func (s *UserService) CreateUser(req CreateUserRequest, actorID ...uuid.UUID) (*UserResponseItem, error) {
	// Validasi seluruh field wajib
	rawName := req.Name
	if rawName == "" {
		rawName = req.Nama
	}
	if strings.TrimSpace(rawName) == "" {
		return nil, errors.New("Nama lengkap wajib diisi")
	}
	if strings.TrimSpace(req.NIK) == "" {
		return nil, errors.New("NIK wajib diisi")
	}
	rawPosition := req.Position
	if rawPosition == "" {
		rawPosition = req.Jabatan
	}
	if strings.TrimSpace(rawPosition) == "" {
		return nil, errors.New("Jabatan wajib diisi")
	}
	if strings.TrimSpace(req.Unit) == "" {
		return nil, errors.New("Unit kerja wajib diisi")
	}
	rawPhone := req.PhoneNumber
	if rawPhone == "" {
		rawPhone = req.NoHP
	}
	if strings.TrimSpace(rawPhone) == "" {
		return nil, errors.New("Nomor HP wajib diisi")
	}
	if strings.TrimSpace(req.Password) == "" {
		return nil, errors.New("Password wajib diisi")
	}
	if len(req.Password) < 6 {
		return nil, errors.New("Password minimal terdiri dari 6 karakter")
	}
	rawConfirmPass := req.ConfirmPassword
	if rawConfirmPass == "" {
		rawConfirmPass = req.KonfirmasiPassword
	}
	if rawConfirmPass != "" && req.Password != rawConfirmPass {
		return nil, errors.New("Konfirmasi password tidak cocok dengan password")
	}

	// Validasi role
	cleanRole := strings.TrimSpace(req.Role)
	if cleanRole == "" {
		return nil, errors.New("Role wajib diisi")
	}
	if !model.IsValidRole(cleanRole) {
		return nil, errors.New("Role tidak valid")
	}

	// Validasi jabatan resmi
	cleanJabatan := strings.TrimSpace(rawPosition)
	if !model.IsValidPosition(cleanJabatan) {
		return nil, errors.New("Jabatan tidak valid")
	}

	// Validasi unit kerja resmi
	cleanUnit := strings.TrimSpace(req.Unit)
	if !model.IsValidUnit(cleanUnit) {
		return nil, errors.New("Unit kerja tidak valid")
	}

	// Validasi tipe pegawai
	rawEmpType := req.EmployeeType
	if rawEmpType == "" {
		rawEmpType = req.TipePegawai
	}
	if strings.TrimSpace(rawEmpType) == "" {
		return nil, errors.New("Tipe pegawai wajib diisi")
	}
	cleanTipePegawai, err := normalizeEmployeeType(rawEmpType, req.NIK, cleanRole)
	if err != nil {
		return nil, err
	}

	// Validasi ID Telegram (wajib diisi dan hanya boleh berisi angka)
	cleanIDTelegram := strings.TrimSpace(req.IDTelegram)
	if cleanIDTelegram == "" {
		return nil, errors.New("ID Telegram wajib diisi")
	}
	if !isValidTelegramID(cleanIDTelegram) {
		return nil, errors.New("ID Telegram tidak valid.")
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
	if isActive {
		if req.IsTelegramEnabled != nil {
			isTelegramEnabled = *req.IsTelegramEnabled
		} else {
			isTelegramEnabled = true
		}
	}

	hashedPass, err := utils.HashPassword(req.Password)
	if err != nil {
		return nil, errors.New("Gagal memproses enkripsi password")
	}

	now := time.Now()
	newUser := model.User{
		ID:                uuid.New(),
		NIK:               strings.TrimSpace(req.NIK),
		Nama:              strings.TrimSpace(rawName),
		Jabatan:           cleanJabatan,
		Unit:              cleanUnit,
		TipePegawai:       cleanTipePegawai,
		NoHP:              strings.TrimSpace(rawPhone),
		IDTelegram:        cleanIDTelegram,
		IsTelegramEnabled: isTelegramEnabled,
		PasswordHash:      hashedPass,
		Role:              cleanRole,
		SignatureURL:      "",
		IsActive:          isActive,
		CreatedAt:         now,
		UpdatedAt:         now,
	}

	// Simpan ke database
	if err := s.userRepo.CreateUser(&newUser); err != nil {
		return nil, fmt.Errorf("gagal menyimpan pengguna ke database: %w", err)
	}

	if s.notificationService != nil {
		s.notificationService.NotifyUserCreated(firstActorID(actorID...), newUser.ID, newUser.Nama)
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
func (s *UserService) UpdateUser(id string, req UpdateUserRequest, actorID ...uuid.UUID) (*UserResponseItem, error) {
	user, err := s.userRepo.FindByID(strings.TrimSpace(id))
	if err != nil || user == nil {
		return nil, errors.New("Pengguna tidak ditemukan")
	}

	rawName := req.Name
	if rawName == "" {
		rawName = req.Nama
	}
	if strings.TrimSpace(rawName) != "" {
		user.Nama = strings.TrimSpace(rawName)
	}

	if cleanNIK := strings.TrimSpace(req.NIK); cleanNIK != "" && cleanNIK != user.NIK {
		existing, err := s.userRepo.FindByNIK(cleanNIK)
		if err == nil && existing != nil && existing.ID != user.ID {
			return nil, errors.New("NIK sudah terdaftar dalam sistem")
		}
		user.NIK = cleanNIK
	}

	rawPhone := req.PhoneNumber
	if rawPhone == "" {
		rawPhone = req.NoHP
	}
	if rawPhone != "" {
		user.NoHP = strings.TrimSpace(rawPhone)
	}
	if req.IDTelegram != "" {
		cleanIDTele := strings.TrimSpace(req.IDTelegram)
		if !isValidTelegramID(cleanIDTele) {
			return nil, errors.New("ID Telegram tidak valid")
		}
		user.IDTelegram = cleanIDTele
	}
	if req.IsTelegramEnabled != nil {
		if user.IDTelegram != "" && user.IDTelegram != "-" {
			user.IsTelegramEnabled = *req.IsTelegramEnabled
		} else {
			user.IsTelegramEnabled = false
		}
	}
	rawPosition := req.Position
	if rawPosition == "" {
		rawPosition = req.Jabatan
	}
	if strings.TrimSpace(rawPosition) != "" {
		cleanJabatan := strings.TrimSpace(rawPosition)
		if !model.IsValidPosition(cleanJabatan) {
			return nil, errors.New("Jabatan tidak valid")
		}
		user.Jabatan = cleanJabatan
	}
	if strings.TrimSpace(req.Unit) != "" {
		cleanUnit := strings.TrimSpace(req.Unit)
		if !model.IsValidUnit(cleanUnit) {
			return nil, errors.New("Unit kerja tidak valid")
		}
		user.Unit = cleanUnit
	}
	rawEmpType := req.EmployeeType
	if rawEmpType == "" {
		rawEmpType = req.TipePegawai
	}
	if strings.TrimSpace(rawEmpType) != "" {
		cleanTipe, err := normalizeEmployeeType(rawEmpType, user.NIK, user.Role)
		if err != nil {
			return nil, err
		}
		user.TipePegawai = cleanTipe
	}

	if cleanRole := strings.TrimSpace(req.Role); cleanRole != "" {
		if !model.IsValidRole(cleanRole) {
			return nil, errors.New("Role tidak valid")
		}
		user.Role = cleanRole
	}

	if req.IsActive != nil {
		user.IsActive = *req.IsActive
	}

	// Apabila user nonaktif atau ID Telegram kosong, matikan notifikasi Telegram
	if !user.IsActive || user.IDTelegram == "" || user.IDTelegram == "-" {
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

	if s.notificationService != nil {
		s.notificationService.NotifyUserUpdated(firstActorID(actorID...), user.ID, user.Nama)
	}

	item := toUserResponseItem(*user)
	return &item, nil
}

// Upload foto tanda tangan personal pengguna
func (s *UserService) UploadUserSignature(id string, fileHeader *multipart.FileHeader) (*UserResponseItem, error) {
	user, err := s.userRepo.FindByID(strings.TrimSpace(id))
	if err != nil || user == nil {
		return nil, errors.New("Pengguna tidak ditemukan")
	}

	if fileHeader == nil {
		return nil, errors.New("Berkas tanda tangan wajib disertakan")
	}

	// Validasi ukuran berkas (maksimal 2MB)
	if fileHeader.Size > 2*1024*1024 {
		return nil, errors.New("Ukuran berkas tanda tangan maksimal 2MB")
	}

	// Validasi format berkas
	ext := strings.ToLower(filepath.Ext(fileHeader.Filename))
	if ext != ".png" && ext != ".jpg" && ext != ".jpeg" {
		return nil, errors.New("Format berkas tanda tangan harus berupa gambar (.png, .jpg, .jpeg)")
	}

	src, err := fileHeader.Open()
	if err != nil {
		return nil, errors.New("Gagal membaca berkas tanda tangan")
	}
	defer src.Close()

	uploadDir := filepath.Join("uploads", "signatures")
	if err := os.MkdirAll(uploadDir, 0755); err != nil {
		return nil, errors.New("Gagal menyiapkan direktori penyimpanan tanda tangan")
	}

	cleanNIK := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(user.NIK, ".", ""), " ", "_"))
	fileName := fmt.Sprintf("ttd_%s.png", cleanNIK)
	targetPath := filepath.Join(uploadDir, fileName)

	dst, err := os.Create(targetPath)
	if err != nil {
		return nil, errors.New("Gagal menyimpan berkas tanda tangan")
	}
	defer dst.Close()

	// Otomatis bersihkan background putih kertas menjadi 100% transparan & simpan sebagai PNG resmi
	if err := utils.ProcessTransparentSignature(src, dst); err != nil {
		return nil, fmt.Errorf("Gagal memproses tanda tangan transparan: %w", err)
	}

	user.SignatureURL = "/uploads/signatures/" + fileName
	user.UpdatedAt = time.Now()

	if err := s.userRepo.UpdateUser(user); err != nil {
		return nil, fmt.Errorf("gagal memperbarui data pengguna: %w", err)
	}

	item := toUserResponseItem(*user)
	return &item, nil
}

// Hapus data pengguna secara soft delete sambil menjaga riwayat audit & akses
func (s *UserService) DeleteUser(id string, currentAdminNIK string, actorID ...uuid.UUID) error {
	cleanID := strings.TrimSpace(id)
	if cleanID == "" {
		return ErrUserNotFound
	}

	user, err := s.userRepo.FindByID(cleanID)
	if err != nil || user == nil {
		return ErrUserNotFound
	}

	// Cegah penghapusan akun yang sedang dipakai login (cek UUID maupun NIK)
	actorUUID := firstActorID(actorID...)
	if (actorUUID != uuid.Nil && user.ID == actorUUID) ||
		(strings.TrimSpace(currentAdminNIK) != "" && strings.EqualFold(strings.TrimSpace(user.NIK), strings.TrimSpace(currentAdminNIK))) {
		return ErrCannotDeleteSelf
	}

	deletedID := user.ID
	deletedName := user.Nama
	if err := s.userRepo.SoftDeleteUser(user.ID, time.Now()); err != nil {
		return ErrDeleteUserFailed
	}

	if s.notificationService != nil {
		s.notificationService.NotifyUserDeleted(actorUUID, deletedID, deletedName)
	}
	return nil
}
