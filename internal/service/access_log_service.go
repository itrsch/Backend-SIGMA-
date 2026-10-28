package service

import (
	"errors"
	"time"

	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"

	"github.com/google/uuid"
)

type AccessLogService struct {
	accessLogRepo *repository.AccessLogRepository
}

func NewAccessLogService(repo *repository.AccessLogRepository) *AccessLogService {
	return &AccessLogService{accessLogRepo: repo}
}

// Catat data akses pintu
func (s *AccessLogService) RecordAccess(sensorIDStr string, userIDStr string, direction string, verificationMode string) error {
	sensorID, err := uuid.Parse(sensorIDStr)
	if err != nil {
		return errors.New("sensor ID tidak valid")
	}

	newLog := &model.AccessLog{
		SensorID:         sensorID,
		AccessTime:       time.Now(),
		AccessDirection:  direction,
		VerificationMode: verificationMode,
		Status:           model.AccessStatusBerhasil,
	}

	// Jika tombol exit ditekan, kaitkan dengan user yang masuk terakhir
	if verificationMode == "Exit Button" || userIDStr == "" {
		lastEntry, err := s.accessLogRepo.GetLastEntry(sensorIDStr)
		if err == nil && lastEntry.UserID != nil {
			newLog.UserID = lastEntry.UserID
		} else {
			newLog.UserID = nil
		}
	} else {
		parsedUserID, err := uuid.Parse(userIDStr)
		if err == nil {
			newLog.UserID = &parsedUserID
		}
	}

	return s.accessLogRepo.Create(newLog)
}

// Ambil daftar rekaman akses pintu
func (s *AccessLogService) GetAccessLogs(limit int) ([]model.AccessLog, error) {
	return s.accessLogRepo.GetAll(limit)
}

// Ambil daftar audit log aktivitas sistem
func (s *AccessLogService) GetAuditLogs(limit int) ([]model.AuditLog, error) {
	return s.accessLogRepo.GetAuditLogs(limit)
}
