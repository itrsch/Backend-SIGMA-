package repository

import (
	"fmt"
	"strings"
	"time"

	"server-room-auth/internal/model"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type NotificationRepository struct {
	db *gorm.DB
}

func NewNotificationRepository(db *gorm.DB) *NotificationRepository {
	return &NotificationRepository{db: db}
}

// Baris hasil gabungan notifikasi dan status baca pengguna
type NotificationWithReadRow struct {
	ID           uuid.UUID  `gorm:"column:id"`
	Category     string     `gorm:"column:category"`
	EventType    string     `gorm:"column:event_type"`
	Title        string     `gorm:"column:title"`
	Status       string     `gorm:"column:status"`
	Description  string     `gorm:"column:description"`
	SensorCode   *string    `gorm:"column:sensor_code"`
	TicketNumber *string    `gorm:"column:ticket_number"`
	ReferenceID  *uuid.UUID `gorm:"column:reference_id"`
	CreatedAt    time.Time  `gorm:"column:created_at"`
	ReadAt       *time.Time `gorm:"column:read_at"`
}

// Ringkasan jumlah notifikasi dalam jendela retensi aktif
type NotificationCountsRow struct {
	TotalAll           int64 `gorm:"column:total_all"`
	TotalTicket        int64 `gorm:"column:total_ticket"`
	TotalGeneral       int64 `gorm:"column:total_general"`
	UnreadCount        int64 `gorm:"column:unread_count"`
	UnreadTicketCount  int64 `gorm:"column:unread_ticket_count"`
	UnreadGeneralCount int64 `gorm:"column:unread_general_count"`
}

// Simpan satu notifikasi baru ke database
func (r *NotificationRepository) Create(notif *model.Notification) error {
	if r == nil || r.db == nil || notif == nil {
		return nil
	}
	if notif.ID == uuid.Nil {
		notif.ID = uuid.New()
	}
	if notif.CreatedAt.IsZero() {
		notif.CreatedAt = time.Now()
	}
	return r.db.Create(notif).Error
}

// Bangun filter visibilitas berdasarkan daftar cakupan role dan retensi aktif
func (r *NotificationRepository) applyVisibilityFilter(q *gorm.DB, userID uuid.UUID, allowedScopes []string, cutoff time.Time) *gorm.DB {
	if len(allowedScopes) == 0 {
		allowedScopes = []string{model.NotificationScopeAll}
	}
	return q.Where("n.created_at >= ?", cutoff).
		Where("(n.target_scope IN ? OR n.target_user_id = ?)", allowedScopes, userID)
}

// Ambil ringkasan total dan jumlah belum dibaca dalam 1 query agregasi
func (r *NotificationRepository) GetSummaryCounts(userID uuid.UUID, allowedScopes []string, cutoff time.Time) (NotificationCountsRow, error) {
	var counts NotificationCountsRow
	if r == nil || r.db == nil {
		return counts, nil
	}

	q := r.db.Table("notifications n").
		Joins("LEFT JOIN notification_reads nr ON nr.notification_id = n.id AND nr.user_id = ?", userID)
	q = r.applyVisibilityFilter(q, userID, allowedScopes, cutoff)

	err := q.Select(`
		COUNT(*) AS total_all,
		COUNT(*) FILTER (WHERE n.category = 'ticket') AS total_ticket,
		COUNT(*) FILTER (WHERE n.category = 'general') AS total_general,
		COUNT(*) FILTER (WHERE nr.notification_id IS NULL) AS unread_count,
		COUNT(*) FILTER (WHERE n.category = 'ticket' AND nr.notification_id IS NULL) AS unread_ticket_count,
		COUNT(*) FILTER (WHERE n.category = 'general' AND nr.notification_id IS NULL) AS unread_general_count
	`).Scan(&counts).Error

	return counts, err
}

// Ambil daftar notifikasi dalam retensi aktif beserta status baca per user (limit <= 0 memuat seluruh data)
func (r *NotificationRepository) GetUserNotifications(
	userID uuid.UUID,
	allowedScopes []string,
	category string,
	unreadOnly bool,
	cutoff time.Time,
	limit int,
) ([]NotificationWithReadRow, NotificationCountsRow, error) {
	if r == nil || r.db == nil {
		return []NotificationWithReadRow{}, NotificationCountsRow{}, nil
	}

	counts, err := r.GetSummaryCounts(userID, allowedScopes, cutoff)
	if err != nil {
		return nil, counts, fmt.Errorf("gagal memuat ringkasan notifikasi: %w", err)
	}

	baseQuery := r.db.Table("notifications n").
		Joins("LEFT JOIN notification_reads nr ON nr.notification_id = n.id AND nr.user_id = ?", userID)
	baseQuery = r.applyVisibilityFilter(baseQuery, userID, allowedScopes, cutoff)

	if category == model.NotificationCategoryTicket || category == model.NotificationCategoryGeneral {
		baseQuery = baseQuery.Where("n.category = ?", category)
	}
	if unreadOnly {
		baseQuery = baseQuery.Where("nr.notification_id IS NULL")
	}

	query := baseQuery.Select(`
		n.id,
		n.category,
		n.event_type,
		n.title,
		n.status,
		n.description,
		n.sensor_code,
		n.ticket_number,
		n.reference_id,
		n.created_at,
		nr.read_at
	`).Order("n.created_at DESC")

	if limit > 0 {
		query = query.Limit(limit)
	}

	var rows []NotificationWithReadRow
	err = query.Scan(&rows).Error
	if err != nil {
		return nil, counts, fmt.Errorf("gagal memuat daftar notifikasi: %w", err)
	}

	return rows, counts, nil
}

// Cek apakah notifikasi ada dalam jendela retensi aktif dan boleh diakses oleh user
func (r *NotificationRepository) CanUserAccessNotification(userID uuid.UUID, allowedScopes []string, notifID uuid.UUID, cutoff time.Time) (bool, error) {
	if r == nil || r.db == nil {
		return false, nil
	}
	var count int64
	q := r.db.Table("notifications n").Where("n.id = ?", notifID)
	q = r.applyVisibilityFilter(q, userID, allowedScopes, cutoff)
	err := q.Limit(1).Count(&count).Error
	return count > 0, err
}

// Tandai 1 notifikasi sebagai sudah dibaca secara idempoten
func (r *NotificationRepository) MarkAsRead(userID, notifID uuid.UUID, readAt time.Time) error {
	if r == nil || r.db == nil {
		return nil
	}
	rec := model.NotificationRead{
		UserID:         userID,
		NotificationID: notifID,
		ReadAt:         readAt,
	}
	return r.db.Clauses(clause.OnConflict{DoNothing: true}).Create(&rec).Error
}

// Tandai semua notifikasi dalam jendela retensi aktif sebagai sudah dibaca dalam 1 query batch atomik
func (r *NotificationRepository) MarkAllAsRead(userID uuid.UUID, allowedScopes []string, category string, cutoff time.Time, readAt time.Time) (int64, error) {
	if r == nil || r.db == nil {
		return 0, nil
	}
	if len(allowedScopes) == 0 {
		allowedScopes = []string{model.NotificationScopeAll}
	}

	placeholders := strings.Repeat("?, ", len(allowedScopes)-1) + "?"
	scopeClause := fmt.Sprintf("(n.target_scope IN (%s) OR n.target_user_id = ?)", placeholders)

	orderedArgs := make([]any, 0, len(allowedScopes)+6)
	orderedArgs = append(orderedArgs, userID, readAt, userID, cutoff)
	for _, scope := range allowedScopes {
		orderedArgs = append(orderedArgs, scope)
	}
	orderedArgs = append(orderedArgs, userID)

	categoryClause := ""
	if category == model.NotificationCategoryTicket || category == model.NotificationCategoryGeneral {
		categoryClause = " AND n.category = ?"
		orderedArgs = append(orderedArgs, category)
	}

	query := fmt.Sprintf(`
		INSERT INTO notification_reads (user_id, notification_id, read_at)
		SELECT ?, n.id, ?
		FROM notifications n
		LEFT JOIN notification_reads nr ON nr.notification_id = n.id AND nr.user_id = ?
		WHERE n.created_at >= ?
		  AND %s
		  %s
		  AND nr.notification_id IS NULL
		ON CONFLICT (user_id, notification_id) DO NOTHING
	`, scopeClause, categoryClause)

	res := r.db.Exec(query, orderedArgs...)
	return res.RowsAffected, res.Error
}

// Hapus permanen notifikasi yang melewati batas retensi aktif (notification_reads ikut terhapus via CASCADE)
func (r *NotificationRepository) PurgeOlderThan(cutoff time.Time) (int64, error) {
	if r == nil || r.db == nil {
		return 0, nil
	}
	res := r.db.Where("created_at < ?", cutoff).Delete(&model.Notification{})
	return res.RowsAffected, res.Error
}
