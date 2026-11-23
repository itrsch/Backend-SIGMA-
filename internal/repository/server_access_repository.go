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

// ReapExpiredSessions menutup otomatis seluruh sesi akses ruang server yang belum fingerprint keluar lebih dari 8 jam
func (r *ServerAccessRepository) ReapExpiredSessions(now time.Time) (int64, error) {
	if r == nil || r.db == nil {
		return 0, nil
	}

	maxDuration := time.Duration(model.ServerAccessAutoTimeoutHours) * time.Hour
	cutoff := now.Add(-maxDuration)

	var expiredList []model.ServerAccess
	if err := r.db.Where("exit_time IS NULL AND entry_time <= ?", cutoff).Find(&expiredList).Error; err != nil {
		return 0, err
	}
	if len(expiredList) == 0 {
		return 0, nil
	}

	var closedCount int64
	err := r.db.Transaction(func(tx *gorm.DB) error {
		for i := range expiredList {
			autoExit := expiredList[i].EntryTime.Add(maxDuration)
			expiredList[i].ExitTime = &autoExit
			expiredList[i].Status = model.ServerAccessStatusCompleted
			if errSave := tx.Save(&expiredList[i]).Error; errSave != nil {
				return errSave
			}
			closedCount++
		}
		return nil
	})
	return closedCount, err
}

// ProcessHikvisionEventTransaction menangani logika 2-fase (Autentikasi 1 = Masuk, Autentikasi 2 = Keluar) secara atomic
func (r *ServerAccessRepository) ProcessHikvisionEventTransaction(user *model.User, eventTime time.Time, verificationMode string) (*model.ServerAccess, string, error) {
	if r == nil || r.db == nil {
		return nil, "", errors.New("database belum diinisialisasi")
	}

	if strings.TrimSpace(verificationMode) == "" {
		verificationMode = "HIKVision"
	}

	maxDuration := time.Duration(model.ServerAccessAutoTimeoutHours) * time.Hour
	var resultAccess *model.ServerAccess
	var actionType string

	err := r.db.Transaction(func(tx *gorm.DB) error {
		var activeAccess model.ServerAccess
		errFind := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("user_id = ? AND exit_time IS NULL", user.ID).
			Order("entry_time DESC").
			First(&activeAccess).Error

		// Jika ditemukan sesi lama yang sudah melewati batas auto-timeout 8 jam, tutup otomatis sesi lama tersebut lalu perlakukan tap ini sebagai sesi MASUK baru
		if errFind == nil && eventTime.Sub(activeAccess.EntryTime) >= maxDuration {
			autoExit := activeAccess.EntryTime.Add(maxDuration)
			activeAccess.ExitTime = &autoExit
			activeAccess.Status = model.ServerAccessStatusCompleted
			if errCloseOld := tx.Save(&activeAccess).Error; errCloseOld != nil {
				return errCloseOld
			}
			errFind = gorm.ErrRecordNotFound
		}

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

// GetActiveAccessByUserID mengambil sesi akses ruang server yang sedang aktif (belum fingerprint keluar dan belum melewati batas 8 jam)
func (r *ServerAccessRepository) GetActiveAccessByUserID(userID uuid.UUID) (*model.ServerAccess, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database belum diinisialisasi")
	}

	_, _ = r.ReapExpiredSessions(time.Now())

	var access model.ServerAccess
	err := r.db.Preload("User").
		Where("user_id = ? AND exit_time IS NULL", userID).
		Order("entry_time DESC").
		First(&access).Error
	if err != nil {
		return nil, err
	}

	return &access, nil
}

// UpdateAccessPurpose memperbarui tujuan kunjungan hanya untuk sesi akses yang masih aktif (exit_time IS NULL dan belum melewati batas 8 jam)
func (r *ServerAccessRepository) UpdateAccessPurpose(accessID *uuid.UUID, userID uuid.UUID, isSuperAdmin bool, purpose string) (*model.ServerAccess, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database belum diinisialisasi")
	}

	_, _ = r.ReapExpiredSessions(time.Now())

	var access model.ServerAccess

	if accessID != nil && *accessID != uuid.Nil {
		query := r.db.Preload("User").Where("id = ? AND exit_time IS NULL", *accessID)
		if !isSuperAdmin {
			query = query.Where("user_id = ?", userID)
		}
		if err := query.First(&access).Error; err != nil {
			return nil, err
		}
	} else {
		// Jika access_id tidak dikirim oleh client, cari sesi aktif terbaru milik user tersebut
		found, err := r.GetActiveAccessByUserID(userID)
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

	_, _ = r.ReapExpiredSessions(time.Now())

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

	_, _ = r.ReapExpiredSessions(time.Now())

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

