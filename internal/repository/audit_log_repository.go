package repository

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"server-room-auth/internal/model"
	"server-room-auth/pkg/database"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrSessionAlreadyClosed = errors.New("sesi sudah berakhir atau ditutup")

type AuditLogRepository struct {
	db *gorm.DB
}

func NewAuditLogRepository(db ...*gorm.DB) *AuditLogRepository {
	d := database.DB
	if len(db) > 0 && db[0] != nil {
		d = db[0]
	}
	return &AuditLogRepository{db: d}
}

// Simpan data audit log baru
func (r *AuditLogRepository) Create(log *model.AuditLog) error {
	return r.db.Create(log).Error
}

// Catat waktu logout untuk sesi user yang masih aktif (idempoten)
func (r *AuditLogRepository) UpdateLogout(userID uuid.UUID, logoutTime time.Time) error {
	var latestActive model.AuditLog
	err := r.db.Where("user_id = ? AND logout_at IS NULL", userID).
		Order("login_at desc").
		First(&latestActive).Error

	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}

	return r.db.Model(&latestActive).Update("logout_at", logoutTime).Error
}

// ReplaceActiveSessionTx menutup seluruh sesi aktif sebelumnya milik user dan membuat sesi baru secara atomik dalam satu transaksi
func (r *AuditLogRepository) ReplaceActiveSessionTx(userID uuid.UUID, newLog *model.AuditLog, loginTime time.Time) error {
	if r == nil || r.db == nil {
		return errors.New("koneksi database bernilai nil")
	}

	return r.db.Transaction(func(tx *gorm.DB) error {
		// 1. Serialisasi login bersamaan: kunci baris user dengan FOR UPDATE
		var user model.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", userID).First(&user).Error; err != nil {
			return fmt.Errorf("gagal mengunci data pengguna untuk sesi: %w", err)
		}

		// 2. Cari seluruh sesi aktif milik user ini yang belum ditutup (logout_at IS NULL)
		var activeSessions []model.AuditLog
		if err := tx.Where("user_id = ? AND logout_at IS NULL", userID).Find(&activeSessions).Error; err != nil {
			return fmt.Errorf("gagal memeriksa sesi aktif sebelumnya: %w", err)
		}

		// 3. Tutup seluruh sesi aktif sebelumnya menggunakan waktu login baru (loginTime)
		if len(activeSessions) > 0 {
			var activeJTIs []string
			var activeIDs []uuid.UUID
			for _, s := range activeSessions {
				activeIDs = append(activeIDs, s.ID)
				if s.SessionJTI != nil && *s.SessionJTI != "" {
					activeJTIs = append(activeJTIs, *s.SessionJTI)
				}
			}

			// Update logout_at = loginTime untuk semua sesi aktif sebelumnya
			if err := tx.Model(&model.AuditLog{}).
				Where("id IN (?) AND logout_at IS NULL", activeIDs).
				Updates(map[string]interface{}{
					"logout_at":  loginTime,
					"updated_at": loginTime,
				}).Error; err != nil {
				return fmt.Errorf("gagal menutup sesi aktif sebelumnya: %w", err)
			}

			// Tutup seluruh tab presence yang masih terbuka dari sesi-sesi tersebut
			if len(activeJTIs) > 0 {
				if err := tx.Model(&model.SessionPresence{}).
					Where("session_jti IN (?) AND closed_at IS NULL", activeJTIs).
					Updates(map[string]interface{}{
						"closed_at":    loginTime,
						"last_seen_at": loginTime,
					}).Error; err != nil {
					return fmt.Errorf("gagal menutup presence tab sesi sebelumnya: %w", err)
				}
			}
		}

		// 4. Masukkan audit log sesi baru
		newLog.LoginAt = loginTime
		newLog.LogoutAt = nil
		if err := tx.Create(newLog).Error; err != nil {
			return fmt.Errorf("gagal menyimpan sesi login baru: %w", err)
		}

		// 5. Update last_login pada user secara atomik
		if err := tx.Model(&model.User{}).Where("id = ?", userID).Update("last_login", loginTime).Error; err != nil {
			return fmt.Errorf("gagal memperbarui last_login pengguna: %w", err)
		}

		return nil
	})
}

// UpdateLastActivity memperbarui waktu aktivitas terakhir untuk sesi aktif user
func (r *AuditLogRepository) UpdateLastActivity(userID uuid.UUID, activityTime time.Time) error {
	return r.db.Model(&model.AuditLog{}).
		Where("user_id = ? AND logout_at IS NULL", userID).
		Update("updated_at", activityTime).Error
}

// ClosePreviousActiveSessions menutup seluruh sesi aktif sebelumnya milik user yang belum ditutup
func (r *AuditLogRepository) ClosePreviousActiveSessions(userID uuid.UUID, fallbackLogoutTime time.Time) (int64, error) {
	var unclosed []model.AuditLog
	err := r.db.Where("user_id = ? AND logout_at IS NULL", userID).Order("login_at ASC").Find(&unclosed).Error
	if err != nil || len(unclosed) == 0 {
		return 0, err
	}

	var affected int64
	n := len(unclosed)
	for i := 0; i < n; i++ {
		curr := unclosed[i]
		var closeTime time.Time
		if i < n-1 {
			nextLogin := unclosed[i+1].LoginAt
			closeTime = nextLogin
			if nextLogin.Sub(curr.LoginAt) > 8*time.Hour {
				if curr.UpdatedAt.After(curr.LoginAt) && curr.UpdatedAt.Before(nextLogin) {
					closeTime = curr.UpdatedAt
				} else {
					closeTime = curr.LoginAt.Add(2 * time.Hour)
				}
			} else if curr.UpdatedAt.After(curr.LoginAt) && curr.UpdatedAt.Before(nextLogin) {
				closeTime = curr.UpdatedAt
			}
		} else {
			closeTime = fallbackLogoutTime
			if curr.UpdatedAt.After(curr.LoginAt) && curr.UpdatedAt.Before(fallbackLogoutTime) {
				closeTime = curr.UpdatedAt
			} else if fallbackLogoutTime.Sub(curr.LoginAt) > 24*time.Hour || curr.LoginAt.YearDay() != fallbackLogoutTime.YearDay() {
				closeTime = curr.LoginAt.Add(2 * time.Hour)
			}
		}
		if err := r.db.Model(&model.AuditLog{}).Where("id = ?", curr.ID).Update("logout_at", closeTime).Error; err == nil {
			affected++
			if curr.SessionJTI != nil && *curr.SessionJTI != "" {
				_ = r.db.Model(&model.SessionPresence{}).
					Where("session_jti = ? AND closed_at IS NULL", *curr.SessionJTI).
					Update("closed_at", closeTime).Error
			}
		}
	}
	return affected, nil
}

// ReconcileHistoricalSessions membersihkan dan merekonsiliasi seluruh sesi menggantung di masa lalu
func (r *AuditLogRepository) ReconcileHistoricalSessions() (int64, error) {
	var unclosed []model.AuditLog
	err := r.db.Where("logout_at IS NULL").Order("user_id ASC, login_at ASC").Find(&unclosed).Error
	if err != nil || len(unclosed) == 0 {
		return 0, err
	}

	var affected int64
	now := time.Now()

	grouped := make(map[uuid.UUID][]model.AuditLog)
	var nilUserLogs []model.AuditLog
	for _, l := range unclosed {
		if l.UserID == nil || *l.UserID == uuid.Nil {
			nilUserLogs = append(nilUserLogs, l)
		} else {
			grouped[*l.UserID] = append(grouped[*l.UserID], l)
		}
	}

	for _, logs := range grouped {
		n := len(logs)
		for i := 0; i < n; i++ {
			curr := logs[i]
			if i < n-1 {
				nextLogin := logs[i+1].LoginAt
				closeTime := nextLogin
				if nextLogin.Sub(curr.LoginAt) > 8*time.Hour {
					if curr.UpdatedAt.After(curr.LoginAt) && curr.UpdatedAt.Before(nextLogin) {
						closeTime = curr.UpdatedAt
					} else {
						closeTime = curr.LoginAt.Add(2 * time.Hour)
					}
				} else if curr.UpdatedAt.After(curr.LoginAt) && curr.UpdatedAt.Before(nextLogin) {
					closeTime = curr.UpdatedAt
				}
				if err := r.db.Model(&model.AuditLog{}).Where("id = ?", curr.ID).Update("logout_at", closeTime).Error; err == nil {
					affected++
					if curr.SessionJTI != nil && *curr.SessionJTI != "" {
						_ = r.db.Model(&model.SessionPresence{}).
							Where("session_jti = ? AND closed_at IS NULL", *curr.SessionJTI).
							Update("closed_at", closeTime).Error
					}
				}
			} else {
				// Sesi terakhir dari user ini: tutup jika beda hari atau > 24 jam
				if now.Sub(curr.LoginAt) > 24*time.Hour || curr.LoginAt.YearDay() != now.YearDay() || curr.LoginAt.Year() != now.Year() {
					closeTime := curr.LoginAt.Add(2 * time.Hour)
					if curr.UpdatedAt.After(curr.LoginAt) && curr.UpdatedAt.Before(now) {
						closeTime = curr.UpdatedAt
					}
					if err := r.db.Model(&model.AuditLog{}).Where("id = ?", curr.ID).Update("logout_at", closeTime).Error; err == nil {
						affected++
						if curr.SessionJTI != nil && *curr.SessionJTI != "" {
							_ = r.db.Model(&model.SessionPresence{}).
								Where("session_jti = ? AND closed_at IS NULL", *curr.SessionJTI).
								Update("closed_at", closeTime).Error
						}
					}
				}
			}
		}
	}

	for _, l := range nilUserLogs {
		if now.Sub(l.LoginAt) > 24*time.Hour || l.LoginAt.YearDay() != now.YearDay() || l.LoginAt.Year() != now.Year() {
			closeTime := l.LoginAt.Add(2 * time.Hour)
			if l.UpdatedAt.After(l.LoginAt) && l.UpdatedAt.Before(now) {
				closeTime = l.UpdatedAt
			}
			if err := r.db.Model(&model.AuditLog{}).Where("id = ?", l.ID).Update("logout_at", closeTime).Error; err == nil {
				affected++
				if l.SessionJTI != nil && *l.SessionJTI != "" {
					_ = r.db.Model(&model.SessionPresence{}).
						Where("session_jti = ? AND closed_at IS NULL", *l.SessionJTI).
						Update("closed_at", closeTime).Error
				}
			}
		}
	}

	return affected, nil
}

// ReapExpiredSessions menyapu dan menutup seluruh sesi menggantung di database yang melebihi batas waktu token JWT
func (r *AuditLogRepository) ReapExpiredSessions(maxDuration time.Duration) (int64, error) {
	cutoff := time.Now().Add(-maxDuration)
	var expiredLogs []model.AuditLog
	err := r.db.Where("logout_at IS NULL AND login_at <= ?", cutoff).Find(&expiredLogs).Error
	if err != nil || len(expiredLogs) == 0 {
		return 0, err
	}

	var affected int64
	for _, log := range expiredLogs {
		closeTime := log.LoginAt.Add(maxDuration)
		if log.UpdatedAt.After(log.LoginAt) && log.UpdatedAt.Before(time.Now()) {
			closeTime = log.UpdatedAt
		}
		if err := r.db.Model(&model.AuditLog{}).Where("id = ?", log.ID).Update("logout_at", closeTime).Error; err == nil {
			affected++
			if log.SessionJTI != nil && *log.SessionJTI != "" {
				_ = r.db.Model(&model.SessionPresence{}).
					Where("session_jti = ? AND closed_at IS NULL", *log.SessionJTI).
					Update("closed_at", closeTime).Error
			}
		}
	}
	return affected, nil
}

// FindSessionByJTI mencari data audit log berdasarkan session_jti
func (r *AuditLogRepository) FindSessionByJTI(sessionJTI string) (*model.AuditLog, error) {
	if r == nil || r.db == nil || sessionJTI == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var log model.AuditLog
	err := r.db.Where("session_jti = ?", sessionJTI).First(&log).Error
	if err != nil {
		return nil, err
	}
	return &log, nil
}

// IsSessionClosed memeriksa apakah sesi dengan session_jti sudah ditutup atau pemilik akunnya sudah dihapus/dinonaktifkan
func (r *AuditLogRepository) IsSessionClosed(sessionJTI string) (bool, error) {
	if r == nil || r.db == nil || sessionJTI == "" {
		return false, nil
	}
	var auditLog model.AuditLog
	err := r.db.Select("id, user_id, logout_at").Where("session_jti = ?", sessionJTI).First(&auditLog).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	if auditLog.LogoutAt != nil {
		return true, nil
	}
	if auditLog.UserID != nil && *auditLog.UserID != uuid.Nil {
		var activeCount int64
		if errUser := r.db.Model(&model.User{}).Where("id = ? AND is_active = ?", *auditLog.UserID, true).Count(&activeCount).Error; errUser == nil && activeCount == 0 {
			return true, nil
		}
	}
	return false, nil
}

// UpsertTabPresence memperbarui heartbeat atau meregistrasikan tab baru untuk sesi
func (r *AuditLogRepository) UpsertTabPresence(sessionJTI string, tabID uuid.UUID, seenAt time.Time) error {
	if r == nil || r.db == nil || sessionJTI == "" || tabID == uuid.Nil {
		return nil
	}
	return r.db.Transaction(func(tx *gorm.DB) error {
		var auditLog model.AuditLog
		if err := tx.Set("gorm:query_option", "FOR UPDATE").Where("session_jti = ?", sessionJTI).First(&auditLog).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		if auditLog.LogoutAt != nil {
			return ErrSessionAlreadyClosed
		}

		var presence model.SessionPresence
		err := tx.Where("session_jti = ? AND tab_id = ?", sessionJTI, tabID).First(&presence).Error
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				newPresence := model.SessionPresence{
					ID:         uuid.New(),
					SessionJTI: sessionJTI,
					TabID:      tabID,
					LastSeenAt: seenAt,
					ClosedAt:   nil,
				}
				if err := tx.Create(&newPresence).Error; err != nil {
					return err
				}
			} else {
				return err
			}
		} else {
			if err := tx.Model(&presence).Updates(map[string]interface{}{
				"last_seen_at": seenAt,
				"closed_at":    nil,
			}).Error; err != nil {
				return err
			}
		}

		return tx.Model(&auditLog).Update("updated_at", seenAt).Error
	})
}

// MarkTabLeave menandai tab telah ditutup tanpa langsung menutup audit log sesi
func (r *AuditLogRepository) MarkTabLeave(sessionJTI string, tabID uuid.UUID, closedAt time.Time) error {
	if r == nil || r.db == nil || sessionJTI == "" || tabID == uuid.Nil {
		return nil
	}
	return r.db.Transaction(func(tx *gorm.DB) error {
		var auditLog model.AuditLog
		if err := tx.Set("gorm:query_option", "FOR UPDATE").Where("session_jti = ?", sessionJTI).First(&auditLog).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		if auditLog.LogoutAt != nil {
			return ErrSessionAlreadyClosed
		}

		var presence model.SessionPresence
		err := tx.Where("session_jti = ? AND tab_id = ?", sessionJTI, tabID).First(&presence).Error
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				newPresence := model.SessionPresence{
					ID:         uuid.New(),
					SessionJTI: sessionJTI,
					TabID:      tabID,
					LastSeenAt: closedAt,
					ClosedAt:   &closedAt,
				}
				return tx.Create(&newPresence).Error
			}
			return err
		}

		// Request leave duplikat tidak boleh menggeser closed_at yang sudah ada
		if presence.ClosedAt == nil {
			return tx.Model(&presence).Update("closed_at", closedAt).Error
		}
		return nil
	})
}

// LogoutSessionByJTI menutup sesi audit log dan menandai seluruh tab presence selesai (idempoten)
func (r *AuditLogRepository) LogoutSessionByJTI(sessionJTI string, logoutTime time.Time) error {
	if r == nil || r.db == nil || sessionJTI == "" {
		return nil
	}
	return r.db.Transaction(func(tx *gorm.DB) error {
		var auditLog model.AuditLog
		if err := tx.Set("gorm:query_option", "FOR UPDATE").Where("session_jti = ?", sessionJTI).First(&auditLog).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}

		// Idempoten: tutup jika belum ditutup, pertahankan jika sudah ada logout_at pertama
		if auditLog.LogoutAt == nil {
			if err := tx.Model(&auditLog).Update("logout_at", logoutTime).Error; err != nil {
				return err
			}
		}

		return tx.Model(&model.SessionPresence{}).
			Where("session_jti = ? AND closed_at IS NULL", sessionJTI).
			Update("closed_at", logoutTime).Error
	})
}

// ReapInactivePresences menyapu seluruh sesi modern dengan jti yang tidak memiliki tab aktif
func (r *AuditLogRepository) ReapInactivePresences(now time.Time) (int64, error) {
	if r == nil || r.db == nil {
		return 0, nil
	}

	var activeSessions []model.AuditLog
	err := r.db.Where("logout_at IS NULL AND session_jti IS NOT NULL").Find(&activeSessions).Error
	if err != nil || len(activeSessions) == 0 {
		return 0, err
	}

	var closedCount int64
	for _, s := range activeSessions {
		sessionCopy := s
		err := r.db.Transaction(func(tx *gorm.DB) error {
			var log model.AuditLog
			if err := tx.Set("gorm:query_option", "FOR UPDATE").Where("id = ?", sessionCopy.ID).First(&log).Error; err != nil {
				return err
			}
			if log.LogoutAt != nil || log.SessionJTI == nil {
				return nil
			}

			jti := *log.SessionJTI

			// 1. Kedaluwarsa JWT (24 jam)
			if now.Sub(log.LoginAt) > 24*time.Hour {
				closeTime := log.LoginAt.Add(24 * time.Hour)
				if closeTime.After(now) {
					closeTime = now
				}
				if err := tx.Model(&log).Update("logout_at", closeTime).Error; err != nil {
					return err
				}
				_ = tx.Model(&model.SessionPresence{}).Where("session_jti = ? AND closed_at IS NULL", jti).Update("closed_at", closeTime).Error
				closedCount++
				return nil
			}

			var presences []model.SessionPresence
			if err := tx.Where("session_jti = ?", jti).Find(&presences).Error; err != nil {
				return err
			}

			// 2. Belum ada tab sama sekali (baru login)
			if len(presences) == 0 {
				if now.Sub(log.LoginAt) > 120*time.Second {
					if err := tx.Model(&log).Update("logout_at", log.LoginAt).Error; err != nil {
						return err
					}
					closedCount++
				}
				return nil
			}

			// 3. Ada rekaman tab presence
			var activeTabCount int
			var maxClosedAt *time.Time
			maxActivity := log.LoginAt

			for _, p := range presences {
				if p.LastSeenAt.After(maxActivity) {
					maxActivity = p.LastSeenAt
				}
				if p.ClosedAt != nil {
					if p.ClosedAt.After(maxActivity) {
						maxActivity = *p.ClosedAt
					}
					if maxClosedAt == nil || p.ClosedAt.After(*maxClosedAt) {
						maxClosedAt = p.ClosedAt
					}
				}

				// Tab aktif: closed_at == nil DAN heartbeat <= 120 detik
				if p.ClosedAt == nil && now.Sub(p.LastSeenAt) <= 120*time.Second {
					activeTabCount++
				}
			}

			// Selama ada minimal satu tab aktif, jangan tutup sesi
			if activeTabCount > 0 {
				return nil
			}

			// Jika semua tab telah leave, tunggu minimal 15 detik sejak leave terakhir
			if maxClosedAt != nil && now.Sub(*maxClosedAt) < 15*time.Second {
				return nil
			}

			// Batasi maxActivity antara LoginAt dan now
			if maxActivity.Before(log.LoginAt) {
				maxActivity = log.LoginAt
			}
			if maxActivity.After(now) {
				maxActivity = now
			}

			if err := tx.Model(&log).Update("logout_at", maxActivity).Error; err != nil {
				return err
			}
			_ = tx.Model(&model.SessionPresence{}).Where("session_jti = ? AND closed_at IS NULL", jti).Update("closed_at", maxActivity).Error
			closedCount++
			return nil
		})
		if err != nil {
			continue
		}
	}

	return closedCount, nil
}

// Ambil daftar audit log dengan filter pencarian, role, rentang tanggal, dan paginasi
func (r *AuditLogRepository) GetAll(search, role, startDate, endDate string, page, limit int) ([]model.AuditLog, int64, error) {
	var logs []model.AuditLog
	var total int64

	query := r.buildFilteredQuery(search, role, startDate, endDate)

	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	query = query.Order("login_at desc")

	if limit > 0 {
		if page <= 0 {
			page = 1
		}
		offset := (page - 1) * limit
		query = query.Offset(offset).Limit(limit)
	}

	if err := query.Find(&logs).Error; err != nil {
		return nil, 0, err
	}

	return logs, total, nil
}

// Ambil semua data audit log untuk ekspor tanpa limit paginasi
func (r *AuditLogRepository) GetAllForExport(search, role, startDate, endDate string) ([]model.AuditLog, error) {
	var logs []model.AuditLog
	query := r.buildFilteredQuery(search, role, startDate, endDate)
	err := query.Order("login_at desc").Limit(10000).Find(&logs).Error
	return logs, err
}

// Simpan banyak data sekaligus (untuk import)
func (r *AuditLogRepository) BatchInsert(logs []model.AuditLog) error {
	if len(logs) == 0 {
		return nil
	}
	return r.db.Create(&logs).Error
}

// CheckAuditLogExists memeriksa apakah sesi audit log pengguna pada waktu login tertentu sudah ada di database
func (r *AuditLogRepository) CheckAuditLogExists(nik, name string, loginAt time.Time) (bool, error) {
	if r == nil || r.db == nil {
		return false, nil
	}
	var count int64

	// Jika waktu login yang diparse tidak memiliki detik (Second == 0 dan Nanosecond == 0),
	// kita periksa rentang 1 menit penuh (00 s/d 59 detik) untuk mencocokkan data yang diekspor tanpa detik.
	// Jika memiliki informasi detik spesifik, gunakan jendela toleransi +- 2 detik.
	var startWindow, endWindow time.Time
	if loginAt.Second() == 0 && loginAt.Nanosecond() == 0 {
		startWindow = time.Date(loginAt.Year(), loginAt.Month(), loginAt.Day(), loginAt.Hour(), loginAt.Minute(), 0, 0, loginAt.Location())
		endWindow = time.Date(loginAt.Year(), loginAt.Month(), loginAt.Day(), loginAt.Hour(), loginAt.Minute(), 59, 999999999, loginAt.Location())
	} else {
		startWindow = loginAt.Add(-2 * time.Second)
		endWindow = loginAt.Add(2 * time.Second)
	}

	query := r.db.Model(&model.AuditLog{}).Where("login_at BETWEEN ? AND ?", startWindow, endWindow)
	cleanNIK := strings.TrimSpace(nik)
	cleanName := strings.ToLower(strings.TrimSpace(name))

	if cleanNIK != "" {
		query = query.Where("nik = ?", cleanNIK)
	} else if cleanName != "" {
		query = query.Where("LOWER(name) = ?", cleanName)
	}

	err := query.Count(&count).Error
	return count > 0, err
}

// Helper filter query
func (r *AuditLogRepository) buildFilteredQuery(search, role, startDate, endDate string) *gorm.DB {
	query := r.db.Model(&model.AuditLog{})

	// Filter pencarian nama atau NIK
	if search = strings.TrimSpace(search); search != "" {
		likeTerm := "%" + strings.ToLower(search) + "%"
		query = query.Where("LOWER(name) LIKE ? OR LOWER(nik) LIKE ? OR ip_address LIKE ?", likeTerm, likeTerm, likeTerm)
	}

	// Filter role (mendukung single role maupun multiple role dipisahkan koma, identik dengan sensor)
	if role = strings.TrimSpace(role); role != "" && !strings.EqualFold(role, "ALL") && !strings.EqualFold(role, "Semua Role") {
		if strings.Contains(role, ",") {
			parts := strings.Split(role, ",")
			var lowerRoles []string
			for _, p := range parts {
				if trimmed := strings.TrimSpace(p); trimmed != "" {
					lowerRoles = append(lowerRoles, strings.ToLower(trimmed))
				}
			}
			if len(lowerRoles) > 0 {
				query = query.Where("LOWER(role) IN ?", lowerRoles)
			}
		} else {
			query = query.Where("LOWER(role) = ?", strings.ToLower(role))
		}
	}

	loc, _ := time.LoadLocation("Asia/Jakarta")
	if loc == nil {
		loc = time.FixedZone("WIB", 7*3600)
	}

	// Filter rentang tanggal
	if startDate = strings.TrimSpace(startDate); startDate != "" {
		if t, err := time.ParseInLocation("2006-01-02", startDate, loc); err == nil {
			query = query.Where("login_at >= ?", t)
		}
	}
	if endDate = strings.TrimSpace(endDate); endDate != "" {
		if t, err := time.ParseInLocation("2006-01-02", endDate, loc); err == nil {
			endOfDay := time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 59, 999999999, loc)
			query = query.Where("login_at <= ?", endOfDay)
		}
	}

	return query
}

