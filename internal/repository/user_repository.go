package repository

import (
	"errors"
	"strings"
	"time"

	"server-room-auth/internal/model"
	"server-room-auth/pkg/database"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type UserRepository struct {
	db *gorm.DB
}

func NewUserRepository(db ...*gorm.DB) *UserRepository {
	var d *gorm.DB
	if len(db) > 0 && db[0] != nil {
		d = db[0]
	}
	return &UserRepository{db: d}
}

func (r *UserRepository) getDB() *gorm.DB {
	if r != nil && r.db != nil {
		return r.db
	}
	return database.DB
}

func (r *UserRepository) FindByNIK(nik string) (*model.User, error) {
	var user model.User
	err := r.getDB().Where("nik = ?", nik).First(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *UserRepository) FindByRole(role string) (*model.User, error) {
	var user model.User
	err := r.getDB().Where("role = ?", role).First(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *UserRepository) FindByID(id string) (*model.User, error) {
	var user model.User
	err := r.getDB().Where("id::text = ? OR nik = ?", id, id).First(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

// FindByIDIncludingDeleted mencari data pengguna termasuk akun yang sudah di-soft-delete untuk kebutuhan riwayat & audit
func (r *UserRepository) FindByIDIncludingDeleted(id string) (*model.User, error) {
	var user model.User
	err := r.getDB().Unscoped().Where("id::text = ? OR nik = ?", id, id).First(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

// GetAllUserNamesIncludingDeleted memuat peta ID -> Nama termasuk akun terhapus untuk ekspor riwayat
func (r *UserRepository) GetAllUserNamesIncludingDeleted() (map[uuid.UUID]string, error) {
	var users []model.User
	if err := r.getDB().Unscoped().Select("id, nama").Find(&users).Error; err != nil {
		return nil, err
	}
	nameMap := make(map[uuid.UUID]string, len(users))
	for _, u := range users {
		nameMap[u.ID] = u.Nama
	}
	return nameMap, nil
}

// SoftDeleteUser menonaktifkan akun, menandai deleted_at, menutup sesi login aktif, dan menutup sesi akses ruang server yang masih terbuka dalam satu transaksi ACID
func (r *UserRepository) SoftDeleteUser(userID uuid.UUID, now time.Time) error {
	db := r.getDB()
	if db == nil {
		return errors.New("database belum diinisialisasi")
	}

	return db.Transaction(func(tx *gorm.DB) error {
		var user model.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", userID).First(&user).Error; err != nil {
			return err
		}

		// 1. Nonaktifkan status & toggle Telegram lalu lakukan soft delete (isi deleted_at)
		if err := tx.Model(&model.User{}).Where("id = ?", userID).Updates(map[string]interface{}{
			"is_active":           false,
			"is_telegram_enabled": false,
			"updated_at":          now,
		}).Error; err != nil {
			return err
		}
		if err := tx.Where("id = ?", userID).Delete(&model.User{}).Error; err != nil {
			return err
		}

		// 2. Tutup seluruh sesi login aktif dan tab presence agar token aktif langsung tertolak
		var activeLogs []model.AuditLog
		if err := tx.Where("user_id = ? AND logout_at IS NULL", userID).Find(&activeLogs).Error; err != nil {
			return err
		}
		if len(activeLogs) > 0 {
			var jtis []string
			for _, l := range activeLogs {
				if l.SessionJTI != nil && *l.SessionJTI != "" {
					jtis = append(jtis, *l.SessionJTI)
				}
			}
			if err := tx.Model(&model.AuditLog{}).
				Where("user_id = ? AND logout_at IS NULL", userID).
				Updates(map[string]interface{}{
					"logout_at":  now,
					"updated_at": now,
				}).Error; err != nil {
				return err
			}
			if len(jtis) > 0 {
				if err := tx.Model(&model.SessionPresence{}).
					Where("session_jti IN (?) AND closed_at IS NULL", jtis).
					Updates(map[string]interface{}{
						"closed_at":    now,
						"last_seen_at": now,
					}).Error; err != nil {
					return err
				}
			}
		}

		// 3. Tutup pra-registrasi Menunggu Masuk -> Kedaluwarsa dan sesi Sedang Berlangsung -> Selesai
		if err := tx.Model(&model.ServerAccess{}).
			Where("user_id = ? AND status = ? AND entry_time IS NULL", userID, model.ServerAccessStatusPendingEntry).
			Updates(map[string]interface{}{
				"status":     model.ServerAccessStatusExpired,
				"updated_at": now,
			}).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.ServerAccess{}).
			Where("user_id = ? AND entry_time IS NOT NULL AND exit_time IS NULL", userID).
			Updates(map[string]interface{}{
				"exit_time":  now,
				"status":     model.ServerAccessStatusCompleted,
				"updated_at": now,
			}).Error; err != nil {
			return err
		}

		return nil
	})
}

func (r *UserRepository) DeleteUser(id string) error {
	return r.getDB().Where("id::text = ? OR nik = ?", id, id).Delete(&model.User{}).Error
}

func (r *UserRepository) CountSuperAdmins() (int64, error) {
	var count int64
	err := r.getDB().Model(&model.User{}).Where("role = 'Super Admin' AND is_active = ?", true).Count(&count).Error
	return count, err
}

func (r *UserRepository) CreateUser(user *model.User) error {
	return r.getDB().Create(user).Error
}

func (r *UserRepository) UpdateUser(user *model.User) error {
	return r.getDB().Save(user).Error
}

// Ambil daftar pengguna dengan filter pencarian, role, status, dan paginasi
func (r *UserRepository) GetAllUsers(search, role, status string, page, limit int) ([]model.User, int64, error) {
	var users []model.User
	var total int64

	query := r.getDB().Model(&model.User{})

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

	// Urutkan berdasarkan waktu login terakhir (terbaru di paling atas), lalu akun terbaru bagi yang belum pernah login
	query = query.Order("CASE WHEN last_login IS NULL THEN 1 ELSE 0 END, last_login desc, created_at desc")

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
	db := r.getDB()
	err = db.Model(&model.User{}).Count(&total).Error
	if err != nil {
		return 0, 0, 0, err
	}

	err = db.Model(&model.User{}).Where("is_active = ?", true).Count(&active).Error
	if err != nil {
		return 0, 0, 0, err
	}

	err = db.Model(&model.User{}).Distinct("role").Count(&totalRoles).Error
	if err != nil {
		return 0, 0, 0, err
	}

	return total, active, totalRoles, nil
}

// GetPICCandidates mengambil daftar pengguna aktif dengan role Security dan Engineering
func (r *UserRepository) GetPICCandidates() ([]model.User, error) {
	var users []model.User
	err := r.getDB().Where("LOWER(role) IN (?, ?) AND is_active = ?", strings.ToLower(model.RoleSecurity), strings.ToLower(model.RoleEngineering), true).
		Order("nama asc").
		Find(&users).Error
	return users, err
}
