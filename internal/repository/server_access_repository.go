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

	// 1. Prioritas Utama: Cek kecocokan presisi eksak pada Nama Lengkap (case-insensitive & trimmed) pada user aktif
	if err := r.db.Where("LOWER(TRIM(nama)) = LOWER(?) AND is_active = ?", clean, true).First(&user).Error; err == nil {
		return &user, nil
	}

	// 2. Fallback Sekunder: Cek kecocokan presisi eksak pada NIK pada user aktif
	if err := r.db.Where("LOWER(TRIM(nik)) = LOWER(?) AND is_active = ?", clean, true).First(&user).Error; err == nil {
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

var (
	ErrPurposeAlreadyLocked = errors.New("tujuan kunjungan sudah terkunci dan tidak dapat diubah hingga sesi selesai")
	ErrAccessSessionClosed  = errors.New("sesi akses ruang server sudah ditutup")
)

// ReapExpiredSessions menutup otomatis pra-registrasi > 30 menit (Kedaluwarsa) dan sesi di dalam ruangan > 4 jam (Selesai)
func (r *ServerAccessRepository) ReapExpiredSessions(now time.Time) (int64, error) {
	if r == nil || r.db == nil {
		return 0, nil
	}

	var closedCount int64
	pendingCutoff := now.Add(-time.Duration(model.ServerAccessPendingEntryTTLMinutes) * time.Minute)
	maxDuration := time.Duration(model.ServerAccessAutoTimeoutHours) * time.Hour
	inProgressCutoff := now.Add(-maxDuration)

	err := r.db.Transaction(func(tx *gorm.DB) error {
		// 1. Tutup pra-registrasi 'Menunggu Masuk' yang lewat 30 menit tanpa fingerprint masuk
		resPending := tx.Model(&model.ServerAccess{}).
			Where("status = ? AND entry_time IS NULL AND ((expires_at IS NOT NULL AND expires_at <= ?) OR (expires_at IS NULL AND created_at <= ?))",
				model.ServerAccessStatusPendingEntry, now, pendingCutoff).
			Update("status", model.ServerAccessStatusExpired)
		if resPending.Error != nil {
			return resPending.Error
		}
		closedCount += resPending.RowsAffected

		// 2. Tutup sesi 'Sedang Berlangsung' yang lupa fingerprint keluar > 4 jam
		var expiredList []model.ServerAccess
		if errFind := tx.Where("entry_time IS NOT NULL AND exit_time IS NULL AND entry_time <= ?", inProgressCutoff).Find(&expiredList).Error; errFind != nil {
			return errFind
		}
		for i := range expiredList {
			if expiredList[i].EntryTime == nil {
				continue
			}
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

// ProcessHikvisionEventTransaction menangani logika pra-registrasi -> Masuk -> Keluar secara atomic
func (r *ServerAccessRepository) ProcessHikvisionEventTransaction(user *model.User, eventTime time.Time, verificationMode string) (*model.ServerAccess, string, error) {
	if r == nil || r.db == nil {
		return nil, "", errors.New("database belum diinisialisasi")
	}

	if strings.TrimSpace(verificationMode) == "" {
		verificationMode = "HIKVision"
	}

	maxDuration := time.Duration(model.ServerAccessAutoTimeoutHours) * time.Hour
	pendingCutoff := eventTime.Add(-time.Duration(model.ServerAccessPendingEntryTTLMinutes) * time.Minute)
	var resultAccess *model.ServerAccess
	var actionType string

	err := r.db.Transaction(func(tx *gorm.DB) error {
		// 1. Cek apakah user sedang berada di dalam ruang server (entry_time IS NOT NULL AND exit_time IS NULL)
		var activeAccess model.ServerAccess
		errFind := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("user_id = ? AND entry_time IS NOT NULL AND exit_time IS NULL", user.ID).
			Order("entry_time DESC").
			First(&activeAccess).Error

		// Jika sesi lama sudah melewati batas auto-timeout 4 jam, tutup otomatis lalu anggap tap ini sebagai MASUK baru
		if errFind == nil && activeAccess.EntryTime != nil && eventTime.Sub(*activeAccess.EntryTime) >= maxDuration {
			autoExit := activeAccess.EntryTime.Add(maxDuration)
			activeAccess.ExitTime = &autoExit
			activeAccess.Status = model.ServerAccessStatusCompleted
			if errCloseOld := tx.Save(&activeAccess).Error; errCloseOld != nil {
				return errCloseOld
			}
			errFind = gorm.ErrRecordNotFound
		}

		if errFind != nil {
			if !errors.Is(errFind, gorm.ErrRecordNotFound) {
				return errFind
			}

			// Kedaluwarsakan pra-registrasi lama milik user ini yang sudah lewat 30 menit
			_ = tx.Model(&model.ServerAccess{}).
				Where("user_id = ? AND status = ? AND entry_time IS NULL AND ((expires_at IS NOT NULL AND expires_at <= ?) OR (expires_at IS NULL AND created_at <= ?))",
					user.ID, model.ServerAccessStatusPendingEntry, eventTime, pendingCutoff).
				Update("status", model.ServerAccessStatusExpired).Error

			// 2. FASE MASUK TERENCANA: cek apakah user sudah input tujuan ('Menunggu Masuk') yang masih berlaku
			var pendingAccess model.ServerAccess
			errPending := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("user_id = ? AND status = ? AND entry_time IS NULL AND (expires_at IS NULL OR expires_at > ?)",
					user.ID, model.ServerAccessStatusPendingEntry, eventTime).
				Order("created_at DESC").
				First(&pendingAccess).Error

			entryCopy := eventTime
			if errPending == nil {
				pendingAccess.EntryTime = &entryCopy
				pendingAccess.ExpiresAt = nil
				pendingAccess.VerificationMode = verificationMode
				pendingAccess.Status = model.ServerAccessStatusInProgress
				if errUpgrade := tx.Save(&pendingAccess).Error; errUpgrade != nil {
					return errUpgrade
				}
				pendingAccess.User = user
				resultAccess = &pendingAccess
				actionType = "ENTRY"
				return nil
			}
			if !errors.Is(errPending, gorm.ErrRecordNotFound) {
				return errPending
			}

			// 3. FASE MASUK FALLBACK (Pilihan A): user langsung tap masuk tanpa input tujuan dulu
			newAccess := model.ServerAccess{
				ID:               uuid.New(),
				UserID:           user.ID,
				NIK:              user.NIK,
				Purpose:          nil,
				EntryTime:        &entryCopy,
				ExitTime:         nil,
				ExpiresAt:        nil,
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

		// Proteksi Debounce: Abaikan jika mesin mengirim event ganda dalam rentang < 5 detik dari waktu masuk
		if activeAccess.EntryTime != nil && eventTime.Sub(*activeAccess.EntryTime).Abs() < 5*time.Second {
			activeAccess.User = user
			resultAccess = &activeAccess
			actionType = "DUPLICATE_IGNORED"
			return nil
		}

		// FASE KELUAR: User sudah berada di dalam, tap ke-2 ini mencatat Waktu Keluar
		exitTime := eventTime
		if activeAccess.EntryTime != nil && exitTime.Before(*activeAccess.EntryTime) {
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

// GetActiveAccessByUserID mengambil sesi akses aktif milik user ('Sedang Berlangsung' atau 'Menunggu Masuk')
func (r *ServerAccessRepository) GetActiveAccessByUserID(userID uuid.UUID) (*model.ServerAccess, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database belum diinisialisasi")
	}

	_, _ = r.ReapExpiredSessions(time.Now())

	// Prioritas 1: sedang di dalam ruang server
	var access model.ServerAccess
	err := r.db.Preload("User").
		Where("user_id = ? AND entry_time IS NOT NULL AND exit_time IS NULL", userID).
		Order("entry_time DESC").
		First(&access).Error
	if err == nil {
		return &access, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	// Prioritas 2: sudah input tujuan dan sedang menunggu fingerprint masuk (<= 30 menit)
	err = r.db.Preload("User").
		Where("user_id = ? AND status = ? AND entry_time IS NULL", userID, model.ServerAccessStatusPendingEntry).
		Order("created_at DESC").
		First(&access).Error
	if err != nil {
		return nil, err
	}

	return &access, nil
}

// SubmitPreEntryPurpose membuat sesi 'Menunggu Masuk' baru (TTL 30 menit) atau melengkapi 1x tujuan bagi sesi darurat yang sudah masuk tanpa tujuan (Pilihan A).
// Menolak dengan ErrPurposeAlreadyLocked apabila tujuan sudah pernah dikirim agar status view-only terkunci di sisi server.
func (r *ServerAccessRepository) SubmitPreEntryPurpose(user *model.User, purpose string, now time.Time) (*model.ServerAccess, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database belum diinisialisasi")
	}
	if user == nil || user.ID == uuid.Nil {
		return nil, errors.New("data pengguna tidak valid")
	}

	_, _ = r.ReapExpiredSessions(now)

	var result *model.ServerAccess
	err := r.db.Transaction(func(tx *gorm.DB) error {
		// 1. Cek apakah user sedang berada di dalam ruang server
		var inProgress model.ServerAccess
		errIn := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("user_id = ? AND entry_time IS NOT NULL AND exit_time IS NULL", user.ID).
			Order("entry_time DESC").
			First(&inProgress).Error
		if errIn == nil {
			// Jika tujuan sudah terisi, tolak (sudah terkunci view-only)
			if inProgress.Purpose != nil && strings.TrimSpace(*inProgress.Purpose) != "" {
				return ErrPurposeAlreadyLocked
			}
			// Pilihan A: masih diberi 1x kesempatan melengkapi tujuan selama di dalam
			pCopy := purpose
			inProgress.Purpose = &pCopy
			if errSave := tx.Save(&inProgress).Error; errSave != nil {
				return errSave
			}
			inProgress.User = user
			result = &inProgress
			return nil
		}
		if !errors.Is(errIn, gorm.ErrRecordNotFound) {
			return errIn
		}

		// 2. Cek apakah user sudah memiliki pra-registrasi 'Menunggu Masuk' yang masih aktif
		var pending model.ServerAccess
		errPending := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("user_id = ? AND status = ? AND entry_time IS NULL", user.ID, model.ServerAccessStatusPendingEntry).
			Order("created_at DESC").
			First(&pending).Error
		if errPending == nil {
			// Sudah mengirim tujuan dan sedang menunggu fingerprint -> terkunci view-only
			return ErrPurposeAlreadyLocked
		}
		if !errors.Is(errPending, gorm.ErrRecordNotFound) {
			return errPending
		}

		// 3. Kondisi awal (belum ada sesi): buat pra-registrasi baru 'Menunggu Masuk' berlaku 30 menit
		pCopy := purpose
		exp := now.Add(time.Duration(model.ServerAccessPendingEntryTTLMinutes) * time.Minute)
		newAccess := model.ServerAccess{
			ID:               uuid.New(),
			UserID:           user.ID,
			NIK:              user.NIK,
			Purpose:          &pCopy,
			EntryTime:        nil,
			ExitTime:         nil,
			ExpiresAt:        &exp,
			VerificationMode: "",
			Status:           model.ServerAccessStatusPendingEntry,
		}
		if errCreate := tx.Create(&newAccess).Error; errCreate != nil {
			return errCreate
		}
		newAccess.User = user
		result = &newAccess
		return nil
	})

	return result, err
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
		limit = 8
	}
	if limit > 100 {
		limit = 100
	}

	query := r.db.Model(&model.ServerAccess{}).
		Joins("LEFT JOIN users ON users.id = server_accesses.user_id").
		Preload("User", func(db *gorm.DB) *gorm.DB {
			return db.Unscoped()
		}).
		Where("server_accesses.entry_time IS NOT NULL")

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

// GetAllAccessHistoryForExport mengambil seluruh daftar riwayat akses ruang server secara kronologis (terlama ke terbaru) untuk ekspor XLSX
func (r *ServerAccessRepository) GetAllAccessHistoryForExport(search string, startDate, endDate *time.Time) ([]model.ServerAccess, error) {
	if r == nil || r.db == nil {
		return []model.ServerAccess{}, nil
	}

	_, _ = r.ReapExpiredSessions(time.Now())

	query := r.db.Model(&model.ServerAccess{}).
		Joins("LEFT JOIN users ON users.id = server_accesses.user_id").
		Preload("User", func(db *gorm.DB) *gorm.DB {
			return db.Unscoped()
		}).
		Where("server_accesses.entry_time IS NOT NULL")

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
	err := query.Order("server_accesses.entry_time ASC, server_accesses.created_at ASC, server_accesses.id ASC").Find(&list).Error
	return list, err
}

// GetMonitorPendingAccess mengambil 1 sesi masuk aktif terbaru tanpa tujuan untuk monitor ruang server
func (r *ServerAccessRepository) GetMonitorPendingAccess(now time.Time, afterCreatedAt *time.Time) (*model.ServerAccess, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}

	_, _ = r.ReapExpiredSessions(now)

	query := r.db.Model(&model.ServerAccess{}).
		Where("entry_time IS NOT NULL AND exit_time IS NULL AND (purpose IS NULL OR TRIM(purpose) = '')")

	if afterCreatedAt != nil && !afterCreatedAt.IsZero() {
		query = query.Where("created_at > ?", *afterCreatedAt)
	}

	var access model.ServerAccess
	err := query.Preload("User").
		Order("created_at DESC, entry_time DESC").
		First(&access).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}

	return &access, nil
}

// SubmitMonitorAccessPurpose mengunci tujuan kunjungan tepat 1x untuk sesi aktif dari monitor ruang server
func (r *ServerAccessRepository) SubmitMonitorAccessPurpose(accessID uuid.UUID, purpose string, now time.Time) (*model.ServerAccess, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database belum diinisialisasi")
	}
	if accessID == uuid.Nil {
		return nil, gorm.ErrRecordNotFound
	}

	_, _ = r.ReapExpiredSessions(now)

	var result *model.ServerAccess
	err := r.db.Transaction(func(tx *gorm.DB) error {
		var access model.ServerAccess
		if errFind := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&access, "id = ?", accessID).Error; errFind != nil {
			return errFind
		}

		if access.EntryTime == nil || access.ExitTime != nil {
			return ErrAccessSessionClosed
		}
		if access.Purpose != nil && strings.TrimSpace(*access.Purpose) != "" {
			return ErrPurposeAlreadyLocked
		}

		pCopy := purpose
		access.Purpose = &pCopy
		if errSave := tx.Save(&access).Error; errSave != nil {
			return errSave
		}

		var user model.User
		if errUser := tx.First(&user, "id = ?", access.UserID).Error; errUser == nil {
			access.User = &user
		}

		result = &access
		return nil
	})

	return result, err
}

