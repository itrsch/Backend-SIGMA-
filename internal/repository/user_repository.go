package repository

import (
	"strings"

	"server-room-auth/internal/model"
	"server-room-auth/pkg/database"
)

type UserRepository struct{}

func NewUserRepository() *UserRepository {
	return &UserRepository{}
}

func (r *UserRepository) FindByNIK(nik string) (*model.User, error) {
	var user model.User
	err := database.DB.Where("nik = ?", nik).First(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *UserRepository) FindByRole(role string) (*model.User, error) {
	var user model.User
	err := database.DB.Where("role = ?", role).First(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *UserRepository) FindByID(id string) (*model.User, error) {
	var user model.User
	err := database.DB.Where("id::text = ? OR nik = ?", id, id).First(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *UserRepository) DeleteUser(id string) error {
	return database.DB.Where("id::text = ? OR nik = ?", id, id).Delete(&model.User{}).Error
}

func (r *UserRepository) CountSuperAdmins() (int64, error) {
	var count int64
	err := database.DB.Model(&model.User{}).Where("role = 'Super Admin' AND is_active = ?", true).Count(&count).Error
	return count, err
}

func (r *UserRepository) CreateUser(user *model.User) error {
	return database.DB.Create(user).Error
}

func (r *UserRepository) UpdateUser(user *model.User) error {
	return database.DB.Save(user).Error
}

// Ambil daftar pengguna dengan filter pencarian, role, status, dan paginasi
func (r *UserRepository) GetAllUsers(search, role, status string, page, limit int) ([]model.User, int64, error) {
	var users []model.User
	var total int64

	query := database.DB.Model(&model.User{})

	// 1. Filter pencarian (nama, NIK, role)
	if search = strings.TrimSpace(search); search != "" {
		likeTerm := "%" + strings.ToLower(search) + "%"
		query = query.Where(
			"LOWER(nama) LIKE ? OR LOWER(nik) LIKE ? OR LOWER(role) LIKE ?",
			likeTerm, likeTerm, likeTerm,
		)
	}

	// 2. Filter role (Mendukung single role maupun multiple roles dipisahkan koma)
	if role = strings.TrimSpace(role); role != "" && !strings.EqualFold(role, "ALL") && !strings.EqualFold(role, "Semua Role") {
		if strings.Contains(role, ",") {
			parts := strings.Split(role, ",")
			var cleanRoles []string
			for _, p := range parts {
				if t := strings.TrimSpace(p); t != "" {
					cleanRoles = append(cleanRoles, strings.ToLower(t))
				}
			}
			if len(cleanRoles) > 0 {
				query = query.Where("LOWER(role) IN (?)", cleanRoles)
			}
		} else {
			query = query.Where("LOWER(role) = ?", strings.ToLower(role))
		}
	}

	// 3. Filter status aktif/nonaktif
	if status = strings.TrimSpace(status); status != "" && !strings.EqualFold(status, "ALL") && !strings.EqualFold(status, "Semua Status") {
		if strings.EqualFold(status, "aktif") || strings.EqualFold(status, "active") || status == "1" || strings.EqualFold(status, "true") {
			query = query.Where("is_active = ?", true)
		} else if strings.EqualFold(status, "nonaktif") || strings.EqualFold(status, "inactive") || status == "0" || strings.EqualFold(status, "false") {
			query = query.Where("is_active = ?", false)
		}
	}

	// Hitung total data yang cocok
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	// Urutkan berdasarkan prioritas role lalu waktu pembuatan terbaru
	query = query.Order("CASE role WHEN 'Super Admin' THEN 1 WHEN 'IT Support' THEN 2 WHEN 'Engineering' THEN 3 WHEN 'Security' THEN 4 WHEN 'Manajemen' THEN 5 ELSE 6 END, created_at desc")

	// Paginasi jika limit ditentukan
	if limit > 0 {
		if page <= 0 {
			page = 1
		}
		offset := (page - 1) * limit
		query = query.Offset(offset).Limit(limit)
	}

	if err := query.Find(&users).Error; err != nil {
		return nil, 0, err
	}

	return users, total, nil
}

// Hitung ringkasan jumlah pengguna, user aktif, dan jumlah role
func (r *UserRepository) GetUserSummary() (total int64, active int64, totalRoles int64, err error) {
	err = database.DB.Model(&model.User{}).Count(&total).Error
	if err != nil {
		return 0, 0, 0, err
	}

	err = database.DB.Model(&model.User{}).Where("is_active = ?", true).Count(&active).Error
	if err != nil {
		return 0, 0, 0, err
	}

	err = database.DB.Model(&model.User{}).Distinct("role").Count(&totalRoles).Error
	if err != nil {
		return 0, 0, 0, err
	}

	return total, active, totalRoles, nil
}

// GetPICCandidates mengambil daftar pengguna aktif dengan role Security dan Engineering
func (r *UserRepository) GetPICCandidates() ([]model.User, error) {
	var users []model.User
	err := database.DB.Where("LOWER(role) IN (?, ?) AND is_active = ?", strings.ToLower(model.RoleSecurity), strings.ToLower(model.RoleEngineering), true).
		Order("nama asc").
		Find(&users).Error
	return users, err
}
