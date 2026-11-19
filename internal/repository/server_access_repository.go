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

type ServerAccessRepository struct {
	db *gorm.DB
}

func NewServerAccessRepository(db ...*gorm.DB) *ServerAccessRepository {
	d := database.DB
	if len(db) > 0 && db[0] != nil {
		d = db[0]
	}
	return &ServerAccessRepository{db: d}
}

// FindUserByNameOrNIK mencari pengguna di database berdasarkan Nama secara presisi eksak (case-insensitive & trimmed).
// Pengecekan NIK tetap disediakan sebagai fallback sekunder jika ada scanner mandiri.
func (r *ServerAccessRepository) FindUserByNameOrNIK(identifier string) (*model.User, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database belum diinisialisasi")
	}

	clean := strings.TrimSpace(identifier)
	if clean == "" {
		return nil, errors.New("identitas pengguna kosong")
	}

	var user model.User

	// 1. Prioritas Utama: Cek kecocokan presisi eksak pada Nama Lengkap (case-insensitive & trimmed)
	if err := r.db.Where("LOWER(TRIM(nama)) = LOWER(?)", clean).First(&user).Error; err == nil {
		return &user, nil
	}

	// 2. Fallback Sekunder: Cek kecocokan presisi eksak pada NIK (jika identifier berupa digit NIK dari scanner mandiri)
	if err := r.db.Where("LOWER(TRIM(nik)) = LOWER(?)", clean).First(&user).Error; err == nil {
		return &user, nil
	}

	return nil, gorm.ErrRecordNotFound
}

// FindUserByID mengambil data pengguna berdasarkan UUID
func (r *ServerAccessRepository) FindUserByID(userID uuid.UUID) (*model.User, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database belum diinisialisasi")
	}
	var user model.User
	if err := r.db.First(&user, "id = ?", userID).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

// ProcessHikvisionEventTransaction menangani logika 2-fase (Autentikasi 1 = Masuk, Autentikasi 2 = Keluar) secara atomic
func (r *ServerAccessRepository) ProcessHikvisionEventTransaction(user *model.User, eventTime time.Time, verificationMode string) (*model.ServerAccess, string, error) {
	if r == nil || r.db == nil {
		return nil, "", errors.New("database belum diinisialisasi")
	}

	if strings.TrimSpace(verificationMode) == "" {
		verificationMode = "HIKVision"
	}

	var resultAccess *model.ServerAccess
	var actionType string

	err := r.db.Transaction(func(tx *gorm.DB) error {
		var activeAccess model.ServerAccess
		errFind := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("user_id = ? AND exit_time IS NULL", user.ID).
			Order("entry_time DESC").
			First(&activeAccess).Error

		if errFind != nil {
			if errors.Is(errFind, gorm.ErrRecordNotFound) {
				// FASE 1 (MASUK): Belum ada sesi aktif untuk user ini
				newAccess := model.ServerAccess{
					ID:               uuid.New(),
					UserID:           user.ID,
					NIK:              user.NIK,
					Purpose:          nil,
					EntryTime:        eventTime,
					ExitTime:         nil,
					VerificationMode: verificationMode,
					Status:           model.ServerAccessStatusInProgress,
				}
				if errCreate := tx.Create(&newAccess).Error; errCreate != nil {
					return errCreate
				}
				newAccess.User = user
				resultAccess = &newAccess
				actionType = "ENTRY"
				return nil
			}
			return errFind
		}

		// Proteksi Debounce: Abaikan jika mesin mengirim event ganda dalam rentang < 5 detik dari waktu masuk
		if eventTime.Sub(activeAccess.EntryTime).Abs() < 5*time.Second {
			activeAccess.User = user
			resultAccess = &activeAccess
			actionType = "DUPLICATE_IGNORED"
			return nil
		}

		// FASE 2 (KELUAR): User sudah memiliki sesi aktif, maka autentikasi ke-2 ini mencatat Waktu Keluar
		exitTime := eventTime
		if exitTime.Before(activeAccess.EntryTime) {
			exitTime = time.Now()
		}
		activeAccess.ExitTime = &exitTime
		activeAccess.Status = model.ServerAccessStatusCompleted

		if errUpdate := tx.Save(&activeAccess).Error; errUpdate != nil {
			return errUpdate
		}

		activeAccess.User = user
		resultAccess = &activeAccess
		actionType = "EXIT"
		return nil
	})

	return resultAccess, actionType, err
}

// GetActiveOrPendingAccessByUserID mengambil sesi akses aktif atau yang belum diisi tujuannya oleh pengguna
func (r *ServerAccessRepository) GetActiveOrPendingAccessByUserID(userID uuid.UUID) (*model.ServerAccess, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database belum diinisialisasi")
	}

	var access model.ServerAccess

	// 1. Prioritaskan sesi yang sedang berlangsung (exit_time IS NULL)
	err := r.db.Preload("User").
		Where("user_id = ? AND exit_time IS NULL", userID).
		Order("entry_time DESC").
		First(&access).Error
	if err == nil {
		return &access, nil
	}

	// 2. Jika user sudah keluar tapi belum sempat mengisi tujuan kunjungan (purpose IS NULL)
	err = r.db.Preload("User").
		Where("user_id = ? AND purpose IS NULL", userID).
		Order("entry_time DESC").
		First(&access).Error
	if err == nil {
		return &access, nil
	}

	return nil, gorm.ErrRecordNotFound
}

// UpdateAccessPurpose memperbarui tujuan kunjungan pada rekaman akses
func (r *ServerAccessRepository) UpdateAccessPurpose(accessID *uuid.UUID, userID uuid.UUID, isSuperAdmin bool, purpose string) (*model.ServerAccess, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database belum diinisialisasi")
	}

	var access model.ServerAccess

	if accessID != nil && *accessID != uuid.Nil {
		query := r.db.Preload("User").Where("id = ?", *accessID)
		if !isSuperAdmin {
			query = query.Where("user_id = ?", userID)
		}
		if err := query.First(&access).Error; err != nil {
			return nil, err
		}
	} else {
		// Jika access_id tidak dikirim oleh client, cari sesi aktif / pending terbaru milik user tersebut
		found, err := r.GetActiveOrPendingAccessByUserID(userID)
		if err != nil {
			return nil, err
		}
		access = *found
	}

	access.Purpose = &purpose
	if err := r.db.Save(&access).Error; err != nil {
		return nil, err
	}

	return &access, nil
}

// GetAccessHistoryPaged mengambil daftar riwayat akses ruang server dengan paginasi & filter
func (r *ServerAccessRepository) GetAccessHistoryPaged(page, limit int, search string, startDate, endDate *time.Time) ([]model.ServerAccess, int64, error) {
	if r == nil || r.db == nil {
		return []model.ServerAccess{}, 0, nil
	}

	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 10
	}
	if limit > 100 {
		limit = 100
	}

	query := r.db.Model(&model.ServerAccess{}).
		Joins("LEFT JOIN users ON users.id = server_accesses.user_id").
		Preload("User")

	if cleanSearch := strings.TrimSpace(search); cleanSearch != "" {
		likePattern := "%" + strings.ToLower(cleanSearch) + "%"
		query = query.Where(
			"LOWER(users.nama) LIKE ? OR LOWER(server_accesses.nik) LIKE ? OR LOWER(users.role) LIKE ? OR LOWER(COALESCE(server_accesses.purpose, '')) LIKE ?",
			likePattern, likePattern, likePattern, likePattern,
		)
	}

	if startDate != nil {
		query = query.Where("server_accesses.entry_time >= ?", *startDate)
	}
	if endDate != nil {
		query = query.Where("server_accesses.entry_time <= ?", *endDate)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var list []model.ServerAccess
	offset := (page - 1) * limit
	err := query.Order("server_accesses.entry_time DESC").
		Offset(offset).
		Limit(limit).
		Find(&list).Error

	return list, total, err
}

// GetAllAccessHistoryForExport mengambil seluruh daftar riwayat akses ruang server sesuai filter untuk ekspor berkas
func (r *ServerAccessRepository) GetAllAccessHistoryForExport(search string, startDate, endDate *time.Time) ([]model.ServerAccess, error) {
	if r == nil || r.db == nil {
		return []model.ServerAccess{}, nil
	}

	query := r.db.Model(&model.ServerAccess{}).
		Joins("LEFT JOIN users ON users.id = server_accesses.user_id").
		Preload("User")

	if cleanSearch := strings.TrimSpace(search); cleanSearch != "" {
		likePattern := "%" + strings.ToLower(cleanSearch) + "%"
		query = query.Where(
			"LOWER(users.nama) LIKE ? OR LOWER(server_accesses.nik) LIKE ? OR LOWER(users.role) LIKE ? OR LOWER(COALESCE(server_accesses.purpose, '')) LIKE ?",
			likePattern, likePattern, likePattern, likePattern,
		)
	}

	if startDate != nil {
		query = query.Where("server_accesses.entry_time >= ?", *startDate)
	}
	if endDate != nil {
		query = query.Where("server_accesses.entry_time <= ?", *endDate)
	}

	var list []model.ServerAccess
	err := query.Order("server_accesses.entry_time DESC").Find(&list).Error
	return list, err
}

