package repository

import (
	"server-room-auth/internal/model"
	"server-room-auth/pkg/database"

	"gorm.io/gorm"
)

type RestoreRepository struct {
	db *gorm.DB
}

func NewRestoreRepository(db ...*gorm.DB) *RestoreRepository {
	d := database.DB
	if len(db) > 0 && db[0] != nil {
		d = db[0]
	}
	return &RestoreRepository{db: d}
}

// GetDB mengembalikan instance *gorm.DB untuk operasi dump dan transaksi restore atomik
func (r *RestoreRepository) GetDB() *gorm.DB {
	if r == nil {
		return nil
	}
	return r.db
}

// Create menyimpan catatan riwayat export/import database
func (r *RestoreRepository) Create(history *model.RestoreHistory) error {
	if r == nil || r.db == nil {
		return nil
	}
	return r.db.Create(history).Error
}

// FindPaginated mengambil daftar riwayat restore terurut dari yang terbaru
func (r *RestoreRepository) FindPaginated(page, limit int) ([]model.RestoreHistory, int64, error) {
	if r == nil || r.db == nil {
		return []model.RestoreHistory{}, 0, nil
	}

	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 8
	}
	if limit > 100 {
		limit = 100
	}

	var total int64
	if err := r.db.Model(&model.RestoreHistory{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var items []model.RestoreHistory
	offset := (page - 1) * limit
	err := r.db.Model(&model.RestoreHistory{}).
		Order("created_at DESC").
		Limit(limit).
		Offset(offset).
		Find(&items).Error
	if err != nil {
		return nil, 0, err
	}

	return items, total, nil
}
