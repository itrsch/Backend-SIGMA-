package service

import (
	"errors"
	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"
	"time"

	"github.com/google/uuid"
)

type AccessLogService struct {
	accessLogRepo *repository.AccessLogRepository
}

func NewAccessLogService(repo *repository.AccessLogRepository) *AccessLogService {
	return &AccessLogService{accessLogRepo: repo}
}

// RecordAccess adalah fungsi utama yang memproses data dari mesin Hikvision
func (s *AccessLogService) RecordAccess(sensorIDStr string, userIDStr string, direction string, verificationMode string) error {
	sensorID, err := uuid.Parse(sensorIDStr)
	if err != nil {
		return errors.New("sensor ID tidak valid")
	}

	newLog := &model.AccessLog{
		SensorID:         sensorID,
		AccessTime:       time.Now(), // Waktu asli kejadian
		AccessDirection:  direction,  // "In" atau "Out"
		VerificationMode: verificationMode,
		Status:           "Success",
	}

	// 1. SKENARIO TOMBOL EXIT (Logika Detektif)
	if verificationMode == "Exit Button" || userIDStr == "" {
		// Mesin tidak tahu siapa yang keluar, jadi kita cari siapa yang masuk terakhir
		lastEntry, err := s.accessLogRepo.GetLastEntry(sensorIDStr)
		if err == nil && lastEntry.UserID != nil {
			// KETEMU! Salin ID orang tersebut
			newLog.UserID = lastEntry.UserID
		} else {
			// Jika gagal mencari (ruangan dianggap kosong tapi tombol ditekan)
			newLog.UserID = nil // Biarkan kosong (NULL)
		}
	} else {
		// 2. SKENARIO NORMAL (Masuk/Keluar pakai Sidik Jari)
		parsedUserID, err := uuid.Parse(userIDStr)
		if err == nil {
			newLog.UserID = &parsedUserID
		}
	}

	// 3. Simpan ke database
	return s.accessLogRepo.Create(newLog)
}

// GetAccessLogs mengambil daftar rekaman akses pintu
func (s *AccessLogService) GetAccessLogs(limit int) ([]model.AccessLog, error) {
	return s.accessLogRepo.GetAll(limit)
}

