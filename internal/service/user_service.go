package service

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"
	"server-room-auth/pkg/utils"

	"github.com/google/uuid"
)

type UserService struct {
	userRepo *repository.UserRepository
}

func NewUserService(repo *repository.UserRepository) *UserService {
	return &UserService{userRepo: repo}
}

// DTO Response Pengguna untuk Frontend
type UserResponseItem struct {
	ID            uuid.UUID  `json:"id"`
	No            int        `json:"no"`
	Nama          string     `json:"nama"`
	NamaLengkap   string     `json:"nama_lengkap"`
	NamaPengguna  string     `json:"nama_pengguna"`
	Username      string     `json:"username"`
	Email         string     `json:"email"`
	NIK           string     `json:"nik"`
	Role          string     `json:"role"`
	Status        string     `json:"status"` // "Aktif" atau "Nonaktif"
	IsActive      bool       `json:"is_active"`
	NoHP          string     `json:"no_hp"`
	NomorTelepon  string     `json:"nomor_telepon"`
	IDTelegram    string     `json:"id_telegram"`
	Jabatan       string     `json:"jabatan"`
	Unit          string     `json:"unit"`
	TipePegawai   string     `json:"tipe_pegawai"`
	LastLogin     *time.Time `json:"last_login,omitempty"`
	LastLoginText string     `json:"last_login_text"` // Contoh: "17 Sep 2026, 08:24 WIB"
	TerakhirLogin string     `json:"terakhir_login"`  // Alias untuk tabel UI Figma
	CreatedAt     time.Time  `json:"created_at"`
	CreatedAtText string     `json:"created_at_text"`
}

// KPI Ringkasan untuk 3 Card di bagian atas halaman Manajemen User
type UserSummary struct {
	TotalPengguna int64 `json:"total_pengguna"`
	TotalUsers    int64 `json:"total_users"`
	UserAktif     int64 `json:"user_aktif"`
	ActiveUsers   int64 `json:"active_users"`
	TotalRole     int64 `json:"total_role"`
	RolesCount    int64 `json:"roles_count"`
}

type UserListResponse struct {
	Summary    UserSummary        `json:"summary"`
	Pagination PaginationMeta     `json:"pagination"`
	Data       []UserResponseItem `json:"data"`
}

type PaginationMeta struct {
	TotalRecords int64 `json:"total_records"`
	TotalRows    int64 `json:"total_rows"`
	CurrentPage  int   `json:"current_page"`
	Page         int   `json:"page"`
	Limit        int   `json:"limit"`
	TotalPages   int   `json:"total_pages"`
}

// DTO Request Pembuatan Pengguna Baru (Sesuai Form Figma)
type CreateUserRequest struct {
	Nama               string `json:"nama"`
	NamaLengkap        string `json:"nama_lengkap"`
	Email              string `json:"email"`
	NIK                string `json:"nik"`
	Username           string `json:"username"`
	NoHP               string `json:"no_hp"`
	NomorTelepon       string `json:"nomor_telepon"`
	IDTelegram         string `json:"id_telegram"`
	Role               string `json:"role"`
	Status             string `json:"status"` // "Aktif" atau "Nonaktif" (default: "Aktif")
	Jabatan            string `json:"jabatan"`
	Unit               string `json:"unit"`
	TipePegawai        string `json:"tipe_pegawai"`
	Password           string `json:"password"`
	KonfirmasiPassword string `json:"konfirmasi_password"`
}

// DTO Request Pembaruan Pengguna (Sesuai Modal Ubah Data Pengguna di Figma)
type UpdateUserRequest struct {
	Nama               string `json:"nama"`
	NamaLengkap        string `json:"nama_lengkap"`
	Email              string `json:"email"`
	Username           string `json:"username"`
	NoHP               string `json:"no_hp"`
	NomorTelepon       string `json:"nomor_telepon"`
	IDTelegram         string `json:"id_telegram"`
	Role               string `json:"role"`
	Status             string `json:"status"`      // "Aktif" atau "Nonaktif"
	StatusAkun         string `json:"status_akun"` // Alias toggle status di UI Figma
	IsActive           *bool  `json:"is_active"`
	Jabatan            string `json:"jabatan"`
	Unit               string `json:"unit"`
	TipePegawai        string `json:"tipe_pegawai"`
	Password           string `json:"password"`
	PasswordBaru       string `json:"password_baru"`
	KonfirmasiPassword string `json:"konfirmasi_password"`
}

// Helper format tanggal Indonesia WIB
func formatWIB(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		loc = time.FixedZone("WIB", 7*3600)
	}
	wibTime := t.In(loc)

	months := []string{
		"", "Jan", "Feb", "Mar", "Apr", "Mei", "Jun",
		"Jul", "Agu", "Sep", "Okt", "Nov", "Des",
	}
	m := int(wibTime.Month())
	monthStr := wibTime.Format("Jan")
	if m >= 1 && m <= 12 {
		monthStr = months[m]
	}

	return fmt.Sprintf("%02d %s %d, %02d:%02d WIB",
		wibTime.Day(), monthStr, wibTime.Year(), wibTime.Hour(), wibTime.Minute())
}

// Helper derive username jika kosong
func deriveUsername(nama, nik, email string) string {
	if email != "" && strings.Contains(email, "@") {
		parts := strings.Split(email, "@")
		if len(parts) > 0 && strings.TrimSpace(parts[0]) != "" {
			return strings.ToLower(strings.TrimSpace(parts[0]))
		}
	}
	cleanedNama := strings.ToLower(strings.ReplaceAll(nama, " ", ""))
	if len(cleanedNama) > 8 {
		cleanedNama = cleanedNama[:8]
	}
	if cleanedNama != "" {
		return cleanedNama
	}
	return strings.ToLower(strings.ReplaceAll(nik, ".", ""))
}

// Helper derive email jika kosong
func deriveEmail(username, nik string) string {
	prefix := username
	if prefix == "" {
		prefix = strings.ToLower(strings.ReplaceAll(nik, ".", ""))
	}
	return fmt.Sprintf("%s@rscitrahusada.id", prefix)
}

// 1. Melihat Semua Data Pengguna (Super Admin & IT Support)
func (s *UserService) GetAllUsers(search, role, status string, page, limit int) (*UserListResponse, error) {
	users, total, err := s.userRepo.GetAllUsers(search, role, status, page, limit)
	if err != nil {
		return nil, err
	}

	// Ambil KPI Ringkasan
	tot, act, roles, _ := s.userRepo.GetUserSummary()

	totalPages := 1
	if limit > 0 {
		totalPages = int((total + int64(limit) - 1) / int64(limit))
		if totalPages == 0 {
			totalPages = 1
		}
	} else {
		limit = int(total)
	}
	if page <= 0 {
		page = 1
	}

	items := make([]UserResponseItem, 0, len(users))
	for i, u := range users {
		username := u.Username
		if username == "" {
			username = deriveUsername(u.Nama, u.NIK, u.Email)
		}

		email := u.Email
		if email == "" {
			email = deriveEmail(username, u.NIK)
		}

		statusStr := "Aktif"
		if !u.IsActive {
			statusStr = "Nonaktif"
		}

		lastLoginStr := "-"
		if u.LastLogin != nil && !u.LastLogin.IsZero() {
			lastLoginStr = formatWIB(*u.LastLogin)
		}

		noItem := (page-1)*limit + i + 1

		items = append(items, UserResponseItem{
			ID:            u.ID,
			No:            noItem,
			Nama:          u.Nama,
			NamaLengkap:   u.Nama,
			NamaPengguna:  u.Nama,
			Username:      username,
			Email:         email,
			NIK:           u.NIK,
			Role:          u.Role,
			Status:        statusStr,
			IsActive:      u.IsActive,
			NoHP:          u.NoHP,
			NomorTelepon:  u.NoHP,
			IDTelegram:    u.IDTelegram,
			Jabatan:       u.Jabatan,
			Unit:          u.Unit,
			TipePegawai:   u.TipePegawai,
			LastLogin:     u.LastLogin,
			LastLoginText: lastLoginStr,
			TerakhirLogin: lastLoginStr,
			CreatedAt:     u.CreatedAt,
			CreatedAtText: formatWIB(u.CreatedAt),
		})
	}

	return &UserListResponse{
		Summary: UserSummary{
			TotalPengguna: tot,
			TotalUsers:    tot,
			UserAktif:     act,
			ActiveUsers:   act,
			TotalRole:     roles,
			RolesCount:    roles,
		},
		Pagination: PaginationMeta{
			TotalRecords: total,
			TotalRows:    total,
			CurrentPage:  page,
			Page:         page,
			Limit:        limit,
			TotalPages:   totalPages,
		},
		Data: items,
	}, nil
}

// 2. Membuat Data Pengguna Baru (Super Admin ONLY)
func (s *UserService) CreateUser(req CreateUserRequest) (*UserResponseItem, error) {
	// Sinkronisasi alias input (nama vs nama_lengkap, no_hp vs nomor_telepon)
	if strings.TrimSpace(req.Nama) == "" && strings.TrimSpace(req.NamaLengkap) != "" {
		req.Nama = req.NamaLengkap
	}
	if strings.TrimSpace(req.NoHP) == "" && strings.TrimSpace(req.NomorTelepon) != "" {
		req.NoHP = req.NomorTelepon
	}

	// A. Validasi Field Wajib
	if strings.TrimSpace(req.Nama) == "" {
		return nil, errors.New("Nama lengkap wajib diisi")
	}
	if strings.TrimSpace(req.NIK) == "" {
		return nil, errors.New("NIK wajib diisi")
	}
	if strings.TrimSpace(req.Email) == "" {
		return nil, errors.New("Email wajib diisi")
	}
	if strings.TrimSpace(req.Password) == "" {
		return nil, errors.New("Password wajib diisi")
	}
	if len(req.Password) < 6 {
		return nil, errors.New("Password minimal terdiri dari 6 karakter")
	}

	// B. Validasi Konfirmasi Password (jika diisi)
	if req.KonfirmasiPassword != "" && req.Password != req.KonfirmasiPassword {
		return nil, errors.New("Konfirmasi password tidak cocok dengan password")
	}

	// C. Validasi Role
	validRoles := map[string]bool{
		"Super Admin": true,
		"IT Support":  true,
		"Engineering": true,
		"Security":    true,
		"Manajemen":   true,
		"Guest":       true,
	}
	cleanRole := strings.TrimSpace(req.Role)
	if !validRoles[cleanRole] {
		return nil, errors.New("Role tidak valid. Pilihan role: Super Admin, IT Support, Engineering, Security, Manajemen, Guest")
	}

	// D. Cek Duplikasi NIK
	existingUser, err := s.userRepo.FindByNIK(strings.TrimSpace(req.NIK))
	if err == nil && existingUser != nil {
		return nil, errors.New("NIK sudah terdaftar dalam sistem")
	}

	// E. Cek Duplikasi Email
	cleanEmail := strings.TrimSpace(req.Email)
	if cleanEmail != "" {
		existingEmail, err := s.userRepo.FindByEmail(cleanEmail)
		if err == nil && existingEmail != nil {
			return nil, errors.New("Email sudah digunakan oleh akun pengguna lain")
		}
	}

	// F. Tentukan Username
	cleanUsername := strings.TrimSpace(req.Username)
	if cleanUsername == "" {
		cleanUsername = deriveUsername(req.Nama, req.NIK, cleanEmail)
	}

	// G. Tentukan Status Aktif / Nonaktif
	isActive := true
	if strings.EqualFold(req.Status, "nonaktif") || strings.EqualFold(req.Status, "inactive") || req.Status == "0" || strings.EqualFold(req.Status, "false") {
		isActive = false
	}

	// H. Hash Password dengan bcrypt
	hashedPass, err := utils.HashPassword(req.Password)
	if err != nil {
		return nil, errors.New("Gagal memproses enkripsi password")
	}

	// I. Simpan Pengguna Baru ke Database
	newUser := model.User{
		ID:           uuid.New(),
		NIK:          strings.TrimSpace(req.NIK),
		Nama:         strings.TrimSpace(req.Nama),
		Email:        cleanEmail,
		Username:     cleanUsername,
		Jabatan:      strings.TrimSpace(req.Jabatan),
		Unit:         strings.TrimSpace(req.Unit),
		TipePegawai:  strings.TrimSpace(req.TipePegawai),
		NoHP:         strings.TrimSpace(req.NoHP),
		IDTelegram:   strings.TrimSpace(req.IDTelegram),
		PasswordHash: hashedPass,
		Role:         cleanRole,
		IsActive:     isActive,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}

	if err := s.userRepo.CreateUser(&newUser); err != nil {
		return nil, fmt.Errorf("Gagal menyimpan pengguna ke database: %v", err)
	}

	statusStr := "Aktif"
	if !newUser.IsActive {
		statusStr = "Nonaktif"
	}

	return &UserResponseItem{
		ID:            newUser.ID,
		No:            1,
		Nama:          newUser.Nama,
		NamaLengkap:   newUser.Nama,
		NamaPengguna:  newUser.Nama,
		Username:      newUser.Username,
		Email:         newUser.Email,
		NIK:           newUser.NIK,
		Role:          newUser.Role,
		Status:        statusStr,
		IsActive:      newUser.IsActive,
		NoHP:          newUser.NoHP,
		NomorTelepon:  newUser.NoHP,
		IDTelegram:    newUser.IDTelegram,
		Jabatan:       newUser.Jabatan,
		Unit:          newUser.Unit,
		TipePegawai:   newUser.TipePegawai,
		TerakhirLogin: "-",
		CreatedAt:     newUser.CreatedAt,
		CreatedAtText: formatWIB(newUser.CreatedAt),
	}, nil
}

// 3. Melihat Detail Pengguna berdasarkan ID atau NIK (Super Admin & IT Support)
func (s *UserService) GetUserByID(id string) (*UserResponseItem, error) {
	user, err := s.userRepo.FindByID(strings.TrimSpace(id))
	if err != nil || user == nil {
		return nil, errors.New("Pengguna tidak ditemukan")
	}

	username := user.Username
	if username == "" {
		username = deriveUsername(user.Nama, user.NIK, user.Email)
	}

	email := user.Email
	if email == "" {
		email = deriveEmail(username, user.NIK)
	}

	statusStr := "Aktif"
	if !user.IsActive {
		statusStr = "Nonaktif"
	}

	lastLoginStr := "-"
	if user.LastLogin != nil && !user.LastLogin.IsZero() {
		lastLoginStr = formatWIB(*user.LastLogin)
	}

	return &UserResponseItem{
		ID:            user.ID,
		No:            1,
		Nama:          user.Nama,
		NamaLengkap:   user.Nama,
		NamaPengguna:  user.Nama,
		Username:      username,
		Email:         email,
		NIK:           user.NIK,
		Role:          user.Role,
		Status:        statusStr,
		IsActive:      user.IsActive,
		NoHP:          user.NoHP,
		NomorTelepon:  user.NoHP,
		IDTelegram:    user.IDTelegram,
		Jabatan:       user.Jabatan,
		Unit:          user.Unit,
		TipePegawai:   user.TipePegawai,
		LastLogin:     user.LastLogin,
		LastLoginText: lastLoginStr,
		TerakhirLogin: lastLoginStr,
		CreatedAt:     user.CreatedAt,
		CreatedAtText: formatWIB(user.CreatedAt),
	}, nil
}

// 4. Memperbarui Data Pengguna (Super Admin ONLY)
func (s *UserService) UpdateUser(id string, req UpdateUserRequest) (*UserResponseItem, error) {
	user, err := s.userRepo.FindByID(strings.TrimSpace(id))
	if err != nil || user == nil {
		return nil, errors.New("Pengguna tidak ditemukan")
	}

	// Sinkronisasi alias field
	if strings.TrimSpace(req.Nama) == "" && strings.TrimSpace(req.NamaLengkap) != "" {
		req.Nama = req.NamaLengkap
	}
	if strings.TrimSpace(req.NoHP) == "" && strings.TrimSpace(req.NomorTelepon) != "" {
		req.NoHP = req.NomorTelepon
	}
	if strings.TrimSpace(req.Status) == "" && strings.TrimSpace(req.StatusAkun) != "" {
		req.Status = req.StatusAkun
	}

	// A. Update Nama
	if strings.TrimSpace(req.Nama) != "" {
		user.Nama = strings.TrimSpace(req.Nama)
	}

	// B. Update Email dengan validasi keunikan
	if cleanEmail := strings.TrimSpace(req.Email); cleanEmail != "" && cleanEmail != user.Email {
		existing, err := s.userRepo.FindByEmailExcludingID(cleanEmail, user.ID.String())
		if err == nil && existing != nil {
			return nil, errors.New("Email sudah digunakan oleh pengguna lain")
		}
		user.Email = cleanEmail
	}

	// C. Update Username dengan validasi keunikan
	if cleanUsername := strings.TrimSpace(req.Username); cleanUsername != "" && cleanUsername != user.Username {
		existing, err := s.userRepo.FindByUsernameExcludingID(cleanUsername, user.ID.String())
		if err == nil && existing != nil {
			return nil, errors.New("Username sudah digunakan oleh pengguna lain")
		}
		user.Username = cleanUsername
	}

	// D. Update Kontak & Profil
	if req.NoHP != "" {
		user.NoHP = strings.TrimSpace(req.NoHP)
	}
	if req.IDTelegram != "" {
		user.IDTelegram = strings.TrimSpace(req.IDTelegram)
	}
	if req.Jabatan != "" {
		user.Jabatan = strings.TrimSpace(req.Jabatan)
	}
	if req.Unit != "" {
		user.Unit = strings.TrimSpace(req.Unit)
	}
	if req.TipePegawai != "" {
		user.TipePegawai = strings.TrimSpace(req.TipePegawai)
	}

	// E. Update Role
	if cleanRole := strings.TrimSpace(req.Role); cleanRole != "" {
		validRoles := map[string]bool{
			"Super Admin": true, "IT Support": true, "Engineering": true,
			"Security": true, "Manajemen": true, "Guest": true,
		}
		if !validRoles[cleanRole] {
			return nil, errors.New("Role tidak valid. Pilihan role: Super Admin, IT Support, Engineering, Security, Manajemen, Guest")
		}
		user.Role = cleanRole
	}

	// F. Update Status Akun (Aktif/Nonaktif)
	if req.IsActive != nil {
		user.IsActive = *req.IsActive
	} else if req.Status != "" {
		if strings.EqualFold(req.Status, "nonaktif") || strings.EqualFold(req.Status, "inactive") || req.Status == "0" || strings.EqualFold(req.Status, "false") {
			user.IsActive = false
		} else {
			user.IsActive = true
		}
	}

	// G. Update Password (Opsional: jika dikosongkan tidak diubah)
	newPass := strings.TrimSpace(req.PasswordBaru)
	if newPass == "" {
		newPass = strings.TrimSpace(req.Password)
	}
	if newPass != "" {
		if len(newPass) < 6 {
			return nil, errors.New("Password baru minimal terdiri dari 6 karakter")
		}
		if req.KonfirmasiPassword != "" && newPass != strings.TrimSpace(req.KonfirmasiPassword) {
			return nil, errors.New("Konfirmasi password baru tidak cocok dengan password baru")
		}
		hashed, err := utils.HashPassword(newPass)
		if err != nil {
			return nil, errors.New("Gagal memproses enkripsi password baru")
		}
		user.PasswordHash = hashed
	}

	user.UpdatedAt = time.Now()
	if err := s.userRepo.UpdateUser(user); err != nil {
		return nil, fmt.Errorf("Gagal memperbarui pengguna di database: %v", err)
	}

	statusStr := "Aktif"
	if !user.IsActive {
		statusStr = "Nonaktif"
	}
	lastLoginStr := "-"
	if user.LastLogin != nil && !user.LastLogin.IsZero() {
		lastLoginStr = formatWIB(*user.LastLogin)
	}

	return &UserResponseItem{
		ID:            user.ID,
		No:            1,
		Nama:          user.Nama,
		NamaLengkap:   user.Nama,
		NamaPengguna:  user.Nama,
		Username:      user.Username,
		Email:         user.Email,
		NIK:           user.NIK,
		Role:          user.Role,
		Status:        statusStr,
		IsActive:      user.IsActive,
		NoHP:          user.NoHP,
		NomorTelepon:  user.NoHP,
		IDTelegram:    user.IDTelegram,
		Jabatan:       user.Jabatan,
		Unit:          user.Unit,
		TipePegawai:   user.TipePegawai,
		LastLogin:     user.LastLogin,
		LastLoginText: lastLoginStr,
		TerakhirLogin: lastLoginStr,
		CreatedAt:     user.CreatedAt,
		CreatedAtText: formatWIB(user.CreatedAt),
	}, nil
}

// 5. Menghapus Data Pengguna (Super Admin ONLY dengan perlindungan akun aktif)
func (s *UserService) DeleteUser(id string, currentAdminNIK string) error {
	user, err := s.userRepo.FindByID(strings.TrimSpace(id))
	if err != nil || user == nil {
		return errors.New("Pengguna tidak ditemukan")
	}

	// Perlindungan 1: Super Admin tidak boleh menghapus akunnya sendiri yang sedang dipakai login
	if strings.TrimSpace(user.NIK) == strings.TrimSpace(currentAdminNIK) {
		return errors.New("Keamanan: Anda tidak diperbolehkan menghapus akun Anda sendiri yang sedang aktif digunakan")
	}

	// Perlindungan 2: Jangan biarkan sistem kehilangan seluruh Super Admin
	if user.Role == "Super Admin" {
		adminCount, err := s.userRepo.CountSuperAdmins()
		if err == nil && adminCount <= 1 {
			return errors.New("Keamanan: Tidak dapat menghapus satu-satunya akun Super Admin aktif di dalam sistem")
		}
	}

	return s.userRepo.DeleteUser(strings.TrimSpace(id))
}

