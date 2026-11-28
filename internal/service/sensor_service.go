package service

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"
	"server-room-auth/pkg/response"
	"server-room-auth/pkg/utils"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var ErrCriticalAlarmNotFound = errors.New("alarm kritis tidak ditemukan")

func (s *SensorService) AcknowledgeCriticalAlarm(id uuid.UUID) error {
	if s == nil || s.sensorRepo == nil {
		return errors.New("layanan alarm belum tersedia")
	}
	err := s.sensorRepo.AcknowledgeCriticalAlarm(id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrCriticalAlarmNotFound
	}
	return err
}

type LiveSensorReading struct {
	Value          float64
	UpdatedAt      time.Time
	ActiveSince    *time.Time
	LastActive     time.Time
	ActiveDuration float64
	LatchedValue   float64
	LatchedStatus  string
	LatchedUntil   time.Time
}

type SensorService struct {
	sensorRepo          *repository.SensorRepository
	notificationService *NotificationService
	liveMu              sync.RWMutex
	liveData            map[string]LiveSensorReading
	lastDeviceHeartbeat time.Time
	occupiedOverride    *bool
}

func NewSensorService(repo *repository.SensorRepository) *SensorService {
	return &SensorService{
		sensorRepo: repo,
		liveData:   make(map[string]LiveSensorReading),
	}
}

// Pasang layanan notifikasi web pada SensorService
func (s *SensorService) SetNotificationService(svc *NotificationService) {
	s.notificationService = svc
}

// IsMaintenanceTargetSensor mengecek apakah sensor termasuk sensor yang otomatis masuk mode Maintenance saat ada petugas di ruang server (hanya Getaran & Gerakan)
func IsMaintenanceTargetSensor(sensorType, sensorName string) bool {
	return strings.EqualFold(sensorType, "Getaran") ||
		strings.EqualFold(sensorType, "Gerakan") ||
		strings.EqualFold(sensorName, "Deteksi Getaran") ||
		strings.EqualFold(sensorName, "Deteksi Gerakan")
}

// IsServerRoomOccupied mengecek apakah saat ini ada pengguna yang sudah fingerprint masuk dan belum fingerprint keluar (exit_time IS NULL)
func (s *SensorService) IsServerRoomOccupied() bool {
	if s == nil {
		return false
	}
	s.liveMu.RLock()
	override := s.occupiedOverride
	s.liveMu.RUnlock()
	if override != nil {
		return *override
	}
	if s.sensorRepo == nil {
		return false
	}
	return s.sensorRepo.HasActiveServerAccess()
}

// IsSensorInMaintenance mengecek apakah sensor tertentu saat ini sedang berada dalam mode Maintenance
func (s *SensorService) IsSensorInMaintenance(sensorType, sensorName string) bool {
	if !IsMaintenanceTargetSensor(sensorType, sensorName) {
		return false
	}
	return s.IsServerRoomOccupied()
}

// SuppressMaintenanceSensor meredam sinyal deteksi fisik di memori live menjadi Normal (0.0) selama mode Maintenance aktif
func (s *SensorService) SuppressMaintenanceSensor(sensorName string, now time.Time) {
	if s == nil {
		return
	}
	s.liveMu.Lock()
	defer s.liveMu.Unlock()
	if s.liveData == nil {
		s.liveData = make(map[string]LiveSensorReading)
	}
	s.liveData[sensorName] = LiveSensorReading{
		Value:          0.0,
		UpdatedAt:      now,
		ActiveSince:    nil,
		LastActive:     now,
		ActiveDuration: 0.0,
		LatchedValue:   0.0,
		LatchedStatus:  "",
		LatchedUntil:   time.Time{},
	}
}

// ClearSensorDetectionLatch membersihkan sisa hold-time latch deteksi pada sensor tanpa mengubah waktu update terakhir
func (s *SensorService) ClearSensorDetectionLatch(sensorName string) {
	if s == nil {
		return
	}
	s.liveMu.Lock()
	defer s.liveMu.Unlock()
	if s.liveData == nil {
		return
	}
	if reading, exists := s.liveData[sensorName]; exists {
		reading.Value = 0.0
		reading.ActiveSince = nil
		reading.ActiveDuration = 0.0
		reading.LatchedValue = 0.0
		reading.LatchedStatus = ""
		reading.LatchedUntil = time.Time{}
		s.liveData[sensorName] = reading
	}
}

// Evaluasi status sensor berdasarkan konfigurasi database atau aturan standar
func EvaluateSensorWithConfigs(sensorType string, val float64, durSec float64, configs []model.SensorConfiguration) (string, float64, float64) {
	// Jika ada konfigurasi dari database, gunakan konfigurasi tersebut
	if len(configs) > 0 {
		checkVal := val
		switch sensorType {
		case "Pintu":
			if val <= 0 {
				return model.SeverityNormal, 0.0, 4.0
			}
			if durSec > 0 {
				checkVal = durSec / 60.0
			}
		case "Getaran":
			if val <= 0 {
				return model.SeverityNormal, 0.0, 4.0
			}
			if durSec > 0 {
				checkVal = durSec
			}
		}

		// Evaluasi presisi untuk Sensor Suhu (batas satu sisi: Normal -> Peringatan -> Kritis)
		if sensorType == "Suhu" {
			var normCfg, warnCfg, critCfg model.SensorConfiguration
			var hasNorm, hasWarn, hasCrit bool
			for _, c := range configs {
				switch c.SeverityLevel {
				case model.SeverityNormal:
					normCfg = c
					hasNorm = true
				case model.SeverityPeringatan:
					warnCfg = c
					hasWarn = true
				case model.SeverityKritis:
					critCfg = c
					hasCrit = true
				}
			}
			if hasCrit && checkVal >= critCfg.MinThreshold {
				return model.SeverityKritis, critCfg.MinThreshold, critCfg.MaxThreshold
			}
			if hasWarn && checkVal >= warnCfg.MinThreshold {
				return model.SeverityPeringatan, warnCfg.MinThreshold, warnCfg.MaxThreshold
			}
			if hasNorm {
				return model.SeverityNormal, normCfg.MinThreshold, normCfg.MaxThreshold
			}
		}

		// Evaluasi presisi untuk Sensor Kelembapan (batas dua sisi: bawah & atas)
		if sensorType == "Kelembapan" {
			sorted := make([]model.SensorConfiguration, len(configs))
			copy(sorted, configs)
			sort.Slice(sorted, func(i, j int) bool {
				return sorted[i].MinThreshold < sorted[j].MinThreshold
			})

			var kritisList, warnList []model.SensorConfiguration
			var normCfg model.SensorConfiguration
			hasNorm := false
			for _, c := range sorted {
				switch c.SeverityLevel {
				case model.SeverityKritis:
					kritisList = append(kritisList, c)
				case model.SeverityPeringatan:
					warnList = append(warnList, c)
				case model.SeverityNormal:
					normCfg = c
					hasNorm = true
				}
			}

			if len(kritisList) >= 2 && len(warnList) >= 2 && hasNorm {
				critLow := kritisList[0]
				critHigh := kritisList[len(kritisList)-1]
				warnLow := warnList[0]
				warnHigh := warnList[len(warnList)-1]

				if checkVal < warnLow.MinThreshold {
					return model.SeverityKritis, critLow.MinThreshold, critLow.MaxThreshold
				}
				if checkVal >= critHigh.MinThreshold {
					return model.SeverityKritis, critHigh.MinThreshold, critHigh.MaxThreshold
				}
				if checkVal >= warnLow.MinThreshold && checkVal < normCfg.MinThreshold {
					return model.SeverityPeringatan, warnLow.MinThreshold, warnLow.MaxThreshold
				}
				if checkVal >= warnHigh.MinThreshold && checkVal < critHigh.MinThreshold {
					return model.SeverityPeringatan, warnHigh.MinThreshold, warnHigh.MaxThreshold
				}
				return model.SeverityNormal, normCfg.MinThreshold, normCfg.MaxThreshold
			}
		}

		// Evaluasi umum untuk sensor lainnya
		// 1. Cek rentang Kritis
		for _, c := range configs {
			if c.SeverityLevel == model.SeverityKritis {
				if (checkVal >= c.MinThreshold && checkVal <= c.MaxThreshold) || (c.MaxThreshold >= 100.0 && checkVal >= c.MinThreshold) {
					return model.SeverityKritis, c.MinThreshold, c.MaxThreshold
				}
			}
		}
		// 2. Cek rentang Peringatan
		for _, c := range configs {
			if c.SeverityLevel == model.SeverityPeringatan {
				if (checkVal >= c.MinThreshold && checkVal <= c.MaxThreshold) || (c.MaxThreshold >= 100.0 && checkVal >= c.MinThreshold) {
					return model.SeverityPeringatan, c.MinThreshold, c.MaxThreshold
				}
			}
		}
		// 3. Cek rentang Normal
		for _, c := range configs {
			if c.SeverityLevel == model.SeverityNormal {
				if checkVal >= c.MinThreshold && checkVal <= c.MaxThreshold {
					return model.SeverityNormal, c.MinThreshold, c.MaxThreshold
				}
			}
		}
	}

	// Fallback ke aturan standar
	switch sensorType {
	case "Suhu":
		if val >= 30.0 {
			return model.SeverityKritis, 30.0, 100.0
		} else if val > 26.0 {
			return model.SeverityPeringatan, 27.0, 29.0
		}
		return model.SeverityNormal, 0.0, 26.0

	case "Kelembapan":
		if val <= 29.0 {
			return model.SeverityKritis, 0.0, 29.0
		} else if val >= 71.0 {
			return model.SeverityKritis, 71.0, 100.0
		} else if val >= 30.0 && val < 40.0 {
			return model.SeverityPeringatan, 30.0, 39.0
		} else if val > 60.0 && val <= 70.0 {
			return model.SeverityPeringatan, 61.0, 70.0
		}
		return model.SeverityNormal, 40.0, 60.0

	case "Asap", "Kebocoran Air", "Gerakan":
		if val >= 1.0 {
			return model.SeverityKritis, 1.0, 1.0
		}
		return model.SeverityNormal, 0.0, 0.0

	case "Pintu":
		if val >= 1.0 {
			if durSec >= 300.0 || (durSec == 0 && val >= 5.0) {
				return model.SeverityPeringatan, 5.0, 100.0
			}
		}
		return model.SeverityNormal, 0.0, 4.0

	case "Getaran":
		if val >= 1.0 {
			if durSec >= 5.0 || (durSec == 0 && val >= 5.0) {
				return model.SeverityKritis, 5.0, 100.0
			}
		}
		return model.SeverityNormal, 0.0, 4.0

	default:
		if val > 0 {
			return model.SeverityPeringatan, 1.0, 100.0
		}
		return model.SeverityNormal, 0.0, 100.0
	}
}

// Catat heartbeat perangkat IoT
func (s *SensorService) RecordDeviceHeartbeat(t time.Time) {
	s.liveMu.Lock()
	defer s.liveMu.Unlock()
	s.lastDeviceHeartbeat = t
}

// Cek status online perangkat (toleransi 5 menit)
func (s *SensorService) IsDeviceOnline(now time.Time) bool {
	s.liveMu.RLock()
	defer s.liveMu.RUnlock()
	if s.lastDeviceHeartbeat.IsZero() {
		return false
	}
	return now.Sub(s.lastDeviceHeartbeat) <= 5*time.Minute
}

// Catat deteksi sensor berbasis durasi
func (s *SensorService) TriggerDetection(sensorName string, now time.Time) {
	s.liveMu.Lock()
	defer s.liveMu.Unlock()
	if s.liveData == nil {
		s.liveData = make(map[string]LiveSensorReading)
	}

	windowTimeout := 3 * time.Second
	switch sensorName {
	case "Deteksi Gerakan":
		windowTimeout = 6 * time.Second
	case "Pintu Ruang Server":
		windowTimeout = 10 * time.Second
	}

	reading, exists := s.liveData[sensorName]
	if !exists || reading.ActiveSince == nil || now.Sub(reading.LastActive) > windowTimeout {
		reading.ActiveSince = &now
	}

	reading.LastActive = now
	reading.UpdatedAt = now
	reading.Value = 1.0

	dur := now.Sub(*reading.ActiveSince).Seconds()
	reading.ActiveDuration = dur

	switch sensorName {
	case "Pintu Ruang Server":
		reading.LatchedStatus = model.SeverityPeringatan
		reading.LatchedUntil = now.Add(20 * time.Second)
		reading.LatchedValue = 1.0
	case "Deteksi Getaran":
		if dur >= 5.0 {
			reading.LatchedStatus = model.SeverityKritis
			reading.LatchedUntil = now.Add(20 * time.Second)
			reading.LatchedValue = 1.0
		} else {
			reading.LatchedStatus = model.SeverityNormal
		}
	default:
		reading.LatchedStatus = model.SeverityKritis
		reading.LatchedUntil = now.Add(20 * time.Second)
		reading.LatchedValue = 1.0
	}

	s.liveData[sensorName] = reading
}

// Cek apakah sensor berbasis durasi sedang berada dalam jendela deteksi aktif
func (s *SensorService) IsDetectionActive(sensorName string, now time.Time) bool {
	if s == nil {
		return false
	}
	s.liveMu.RLock()
	defer s.liveMu.RUnlock()
	if s.liveData == nil {
		return false
	}
	reading, exists := s.liveData[sensorName]
	if !exists || reading.ActiveSince == nil {
		return false
	}
	windowTimeout := 3 * time.Second
	switch sensorName {
	case "Deteksi Gerakan":
		windowTimeout = 6 * time.Second
	case "Pintu Ruang Server":
		windowTimeout = 10 * time.Second
	}
	return now.Sub(reading.LastActive) <= windowTimeout
}

// Ambil batas durasi sensor (dalam detik) dari konfigurasi database
func (s *SensorService) getDurationThresholdSeconds(sensorName string) float64 {
	if s.sensorRepo != nil {
		if sensor, err := s.sensorRepo.GetSensorByName(sensorName); err == nil && sensor != nil {
			if configs, err := s.sensorRepo.GetConfigurationsBySensorID(sensor.ID.String()); err == nil {
				for _, c := range configs {
					if sensorName == "Pintu Ruang Server" && c.SeverityLevel == model.SeverityPeringatan && c.MinThreshold > 0 {
						return c.MinThreshold * 60.0
					}
					if sensorName == "Deteksi Getaran" && c.SeverityLevel == model.SeverityKritis && c.MinThreshold > 0 {
						return c.MinThreshold
					}
				}
			}
		}
	}
	if sensorName == "Pintu Ruang Server" {
		return 300.0
	}
	return 5.0
}

// Akhiri deteksi fisik dengan hold-time 20 detik
func (s *SensorService) EndDetection(sensorName string, now time.Time) {
	thresholdSec := s.getDurationThresholdSeconds(sensorName)

	s.liveMu.Lock()
	defer s.liveMu.Unlock()
	if s.liveData == nil {
		s.liveData = make(map[string]LiveSensorReading)
	}

	reading, exists := s.liveData[sensorName]
	if !exists || reading.ActiveSince == nil {
		if !now.Before(reading.LatchedUntil) {
			reading.Value = 0.0
			reading.LatchedValue = 0.0
			reading.LatchedStatus = ""
		}
		reading.UpdatedAt = now
		s.liveData[sensorName] = reading
		return
	}

	dur := now.Sub(*reading.ActiveSince).Seconds()
	var latchedStatus string
	switch sensorName {
	case "Pintu Ruang Server":
		latchedStatus = model.SeverityNormal
	case "Deteksi Getaran":
		if dur >= thresholdSec {
			latchedStatus = model.SeverityKritis
		} else {
			latchedStatus = model.SeverityNormal
		}
	default:
		latchedStatus = model.SeverityKritis
	}

	if latchedStatus != model.SeverityNormal {
		reading.LatchedUntil = now.Add(20 * time.Second)
		reading.LatchedValue = 1.0
		reading.LatchedStatus = latchedStatus
		reading.Value = 1.0
	} else {
		reading.Value = 0.0
		reading.LatchedValue = 0.0
		reading.LatchedStatus = ""
		reading.LatchedUntil = time.Time{}
	}
	reading.ActiveSince = nil
	reading.ActiveDuration = 0.0
	reading.UpdatedAt = now
	s.liveData[sensorName] = reading
}

// Trigger sensor event dengan hold-time
func (s *SensorService) TriggerEventSensor(sensorName string, severity string, now time.Time, holdDuration time.Duration) {
	s.liveMu.Lock()
	defer s.liveMu.Unlock()
	if s.liveData == nil {
		s.liveData = make(map[string]LiveSensorReading)
	}

	reading := s.liveData[sensorName]
	reading.Value = 1.0
	reading.UpdatedAt = now
	reading.LastActive = now
	reading.LatchedValue = 1.0
	reading.LatchedStatus = severity
	reading.LatchedUntil = now.Add(holdDuration)
	s.liveData[sensorName] = reading
}

// Evaluasi nilai dan status sensor durasi
func (s *SensorService) EvaluateDurationSensor(sensorName string, now time.Time) (float64, string) {
	thresholdSec := s.getDurationThresholdSeconds(sensorName)

	s.liveMu.Lock()
	defer s.liveMu.Unlock()
	if s.liveData == nil {
		return 0.0, model.SeverityNormal
	}

	reading, exists := s.liveData[sensorName]
	if !exists {
		return 0.0, model.SeverityNormal
	}

	windowTimeout := 3 * time.Second
	switch sensorName {
	case "Deteksi Gerakan":
		windowTimeout = 6 * time.Second
	case "Pintu Ruang Server":
		windowTimeout = 10 * time.Second
	}

	isActive := reading.ActiveSince != nil && now.Sub(reading.LastActive) <= windowTimeout

	currentVal := 0.0
	if isActive {
		dur := now.Sub(*reading.ActiveSince).Seconds()
		reading.ActiveDuration = dur

		switch sensorName {
		case "Pintu Ruang Server":
			reading.LatchedStatus = model.SeverityPeringatan
			reading.LatchedUntil = now.Add(20 * time.Second)
			reading.LatchedValue = 1.0
			currentVal = 1.0
		case "Deteksi Getaran":
			if dur >= thresholdSec {
				reading.LatchedStatus = model.SeverityKritis
				reading.LatchedUntil = now.Add(20 * time.Second)
				reading.LatchedValue = 1.0
				currentVal = 1.0
			} else {
				reading.LatchedStatus = model.SeverityNormal
				currentVal = 0.0
			}
		default:
			reading.LatchedStatus = model.SeverityKritis
			reading.LatchedUntil = now.Add(20 * time.Second)
			reading.LatchedValue = 1.0
			currentVal = 1.0
		}
	} else {
		if now.Before(reading.LatchedUntil) && reading.LatchedStatus != "" {
			currentVal = 1.0
		} else {
			currentVal = 0.0
			reading.Value = 0.0
			reading.ActiveSince = nil
			reading.ActiveDuration = 0.0
			reading.LatchedStatus = ""
		}
	}

	status := model.SeverityNormal
	if now.Before(reading.LatchedUntil) && reading.LatchedStatus != "" {
		status = reading.LatchedStatus
	}

	s.liveData[sensorName] = reading
	return currentVal, status
}

// Update cache data sensor real-time
func (s *SensorService) UpdateLiveReading(sensorName string, val float64, t time.Time) {
	s.liveMu.Lock()
	defer s.liveMu.Unlock()
	if s.liveData == nil {
		s.liveData = make(map[string]LiveSensorReading)
	}

	prev, exists := s.liveData[sensorName]
	var activeSince *time.Time
	activeDuration := 0.0

	latchedStatus := prev.LatchedStatus
	latchedUntil := prev.LatchedUntil
	latchedValue := prev.LatchedValue

	if val > 0 {
		if exists && prev.Value > 0 && prev.ActiveSince != nil {
			activeSince = prev.ActiveSince
			activeDuration = t.Sub(*activeSince).Seconds()
		} else {
			activeSince = &t
			activeDuration = 0.0
		}

		if sensorName == "Deteksi Asap" || sensorName == "Deteksi Kebocoran Air" {
			latchedUntil = t.Add(20 * time.Second)
			latchedValue = 1.0
			latchedStatus = model.SeverityKritis
		}
	} else {
		if t.Before(latchedUntil) && latchedStatus != "" {
			val = latchedValue
			if val == 0 {
				val = 1.0
			}
		} else {
			activeSince = nil
			activeDuration = 0.0
			latchedStatus = ""
		}
	}

	s.liveData[sensorName] = LiveSensorReading{
		Value:          val,
		UpdatedAt:      t,
		ActiveSince:    activeSince,
		ActiveDuration: activeDuration,
		LastActive:     t,
		LatchedValue:   latchedValue,
		LatchedStatus:  latchedStatus,
		LatchedUntil:   latchedUntil,
	}
}

// Hitung durasi aktif sensor (detik)
func (s *SensorService) GetActiveDuration(sensorName string, now time.Time) float64 {
	s.liveMu.RLock()
	defer s.liveMu.RUnlock()
	if s.liveData == nil {
		return 0.0
	}
	reading, exists := s.liveData[sensorName]
	if !exists || reading.ActiveSince == nil {
		return 0.0
	}
	dur := now.Sub(*reading.ActiveSince).Seconds()
	if dur < 0 {
		return 0.0
	}
	return dur
}

// Ambil data sensor real-time dari cache
func (s *SensorService) GetLiveReading(sensorName string) (LiveSensorReading, bool) {
	s.liveMu.RLock()
	defer s.liveMu.RUnlock()
	if s.liveData == nil {
		return LiveSensorReading{}, false
	}
	reading, exists := s.liveData[sensorName]
	return reading, exists
}

type DashboardSensorResponse struct {
	ID           string   `json:"id"`
	SensorCode   string   `json:"sensor_code"`
	SensorName   string   `json:"sensor_name"`
	Unit         string   `json:"unit"`
	CurrentValue *float64 `json:"current_value"`
	Status       string   `json:"status"`
	MinThreshold float64  `json:"min_threshold"`
	MaxThreshold float64  `json:"max_threshold"`
}

func (s *SensorService) GetDashboardData() ([]DashboardSensorResponse, error) {
	sensors, err := s.sensorRepo.GetAllSensorsWithConfig()
	if err != nil {
		return nil, err
	}
	allConfigsMap, _ := s.sensorRepo.GetAllActiveConfigurations()
	isOccupied := s.IsServerRoomOccupied()

	var result []DashboardSensorResponse

	for _, sensor := range sensors {
		sensorIDStr := sensor.ID.String()

		currentVal := 0.0
		lastUpdate := sensor.UpdatedAt
		hasData := false

		now := time.Now()
		durationStatus := ""

		deviceOnline := s.IsDeviceOnline(now)
		isMaintenanceSensor := isOccupied && IsMaintenanceTargetSensor(sensor.SensorType, sensor.SensorName)

		if sensor.SensorType == "Getaran" {
			v, stat := s.EvaluateDurationSensor(sensor.SensorName, now)
			currentVal = v
			durationStatus = stat
			if live, exists := s.GetLiveReading(sensor.SensorName); exists {
				lastUpdate = live.UpdatedAt
				hasData = true
			} else if deviceOnline {
				lastUpdate = s.lastDeviceHeartbeat
				hasData = true
			} else if telemetry, _ := s.sensorRepo.GetLatestTelemetry(sensorIDStr); telemetry != nil {
				lastUpdate = telemetry.RecordedAt
				hasData = true
			}
		} else if sensor.SensorType == "Gerakan" {
			v, stat := s.EvaluateDurationSensor(sensor.SensorName, now)
			currentVal = v
			durationStatus = stat
			if live, exists := s.GetLiveReading(sensor.SensorName); exists {
				lastUpdate = live.UpdatedAt
				hasData = true
			} else if deviceOnline {
				lastUpdate = s.lastDeviceHeartbeat
				hasData = true
			} else if telemetry, _ := s.sensorRepo.GetLatestTelemetry(sensorIDStr); telemetry != nil {
				lastUpdate = telemetry.RecordedAt
				hasData = true
			}
		} else if live, exists := s.GetLiveReading(sensor.SensorName); exists {
			currentVal = live.Value
			lastUpdate = live.UpdatedAt
			hasData = true

			if now.Before(live.LatchedUntil) && live.LatchedStatus != "" {
				currentVal = live.LatchedValue
				if currentVal == 0 {
					currentVal = 1.0
				}
				durationStatus = live.LatchedStatus
			}
		} else {
			telemetry, _ := s.sensorRepo.GetLatestTelemetry(sensorIDStr)
			if telemetry != nil {
				currentVal = telemetry.SensorValue
				lastUpdate = telemetry.RecordedAt
				hasData = true
			}
		}

		isOffline := false
		if !deviceOnline || !hasData || now.Sub(lastUpdate) > 5*time.Minute {
			isOffline = true
		}

		if isMaintenanceSensor {
			s.ClearSensorDetectionLatch(sensor.SensorName)
			currentVal = 0.0
		}

		status := model.SeverityNormal
		if isOffline {
			status = model.DeviceStatusOffline
		} else if isMaintenanceSensor {
			status = model.SeverityMaintenance
		}

		configs := allConfigsMap[sensorIDStr]
		var activeMin, activeMax float64

		for _, config := range configs {
			if config.SeverityLevel == model.SeverityNormal {
				activeMin = config.MinThreshold
				activeMax = config.MaxThreshold
				break
			} else if config.SeverityLevel == model.SeverityPeringatan && activeMin == 0 && activeMax == 0 {
				activeMin = config.MinThreshold
				activeMax = config.MaxThreshold
			}
		}
		if activeMin == 0 && activeMax == 0 && len(configs) > 0 {
			activeMin = configs[0].MinThreshold
			activeMax = configs[0].MaxThreshold
		}

		if !isOffline && !isMaintenanceSensor {
			if strings.EqualFold(sensor.SensorType, "Pintu") || strings.EqualFold(sensor.SensorName, "Pintu Ruang Server") {
				if currentVal >= 1.0 {
					status = model.SeverityPeringatan
				} else {
					status = model.SeverityNormal
				}
			} else if durationStatus != "" && (sensor.SensorType == "Getaran" || sensor.SensorType == "Gerakan") {
				status = durationStatus
			} else {
				status, _, _ = EvaluateSensorWithConfigs(sensor.SensorType, currentVal, 0, configs)
			}
		}

		var currentValPtr *float64
		if !isOffline {
			valCopy := currentVal
			currentValPtr = &valCopy
		}

		shortCode := SensorCodeMap[sensor.SensorName]
		if shortCode == "" {
			shortCode = "-"
		}

		card := DashboardSensorResponse{
			ID:           sensorIDStr,
			SensorCode:   shortCode,
			SensorName:   sensor.SensorName,
			Unit:         sensor.Unit,
			CurrentValue: currentValPtr,
			Status:       status,
			MinThreshold: activeMin,
			MaxThreshold: activeMax,
		}
		result = append(result, card)
	}

	sort.Slice(result, func(i, j int) bool {
		orderI := sensorOrderMap[result[i].SensorName]
		orderJ := sensorOrderMap[result[j].SensorName]
		if orderI == 0 {
			orderI = 99
		}
		if orderJ == 0 {
			orderJ = 99
		}
		return orderI < orderJ
	})

	return result, nil
}

// Data riwayat sensor
type SensorHistoryHeader struct {
	ID         string `json:"id"`
	SensorCode string `json:"sensor_code"`
	SensorName string `json:"sensor_name"`
	Unit       string `json:"unit"`
	Status     string `json:"status"`
}

type SensorHistoryItem struct {
	ID          string    `json:"id"`
	SensorValue *float64  `json:"sensor_value"`
	Status      string    `json:"status"`
	Condition   *string   `json:"condition"`
	Description string    `json:"description"`
	RecordedAt  time.Time `json:"recorded_at"`
}

type SensorHistoryResponse struct {
	Sensor     SensorHistoryHeader     `json:"sensor"`
	Pagination response.PaginationMeta `json:"pagination"`
	Data       []SensorHistoryItem     `json:"data"`
}

var CodeToSensorNameMap = map[string]string{
	"SHU-01":  "Suhu Ruang Server",
	"SHU-02":  "Suhu Rak Server",
	"HUM-01":  "Kelembapan Ruang Server",
	"HUM-02":  "Kelembapan Rak Server",
	"SMK-01":  "Deteksi Asap",
	"DOOR-01": "Pintu Ruang Server",
	"VBR-01":  "Deteksi Getaran",
	"LEAK-01": "Deteksi Kebocoran Air",
	"MOV-01":  "Deteksi Gerakan",
}

// Ambil riwayat telemetri sensor
func (s *SensorService) GetSensorHistory(sensorID string, limit int) ([]model.SensorTelemetry, error) {
	return s.sensorRepo.GetTelemetryHistory(sensorID, limit)
}

// Ambil riwayat telemetri sensor dengan paginasi dan filter tanggal
func (s *SensorService) GetSensorHistoryData(sensorIDQuery string, startDateStr, endDateStr string, page, limit int) (*SensorHistoryResponse, error) {
	var targetSensor *model.Sensor
	sensorIDQuery = strings.TrimSpace(sensorIDQuery)

	if mappedName, exists := CodeToSensorNameMap[strings.ToUpper(sensorIDQuery)]; exists {
		sensor, err := s.sensorRepo.GetSensorByName(mappedName)
		if err == nil && sensor != nil {
			targetSensor = sensor
		}
	} else if sensorIDQuery != "" {
		sensor, err := s.sensorRepo.GetSensorByName(sensorIDQuery)
		if err == nil && sensor != nil {
			targetSensor = sensor
		} else {
			sensors, _ := s.sensorRepo.GetAllSensorsWithConfig()
			for _, sn := range sensors {
				if sn.ID.String() == sensorIDQuery {
					targetSensor = &sn
					break
				}
			}
		}
	}

	if targetSensor == nil {
		sensor, _ := s.sensorRepo.GetSensorByName("Suhu Ruang Server")
		if sensor != nil {
			targetSensor = sensor
		} else {
			sensors, _ := s.sensorRepo.GetAllSensorsWithConfig()
			if len(sensors) > 0 {
				targetSensor = &sensors[0]
			}
		}
	}

	if page < 1 {
		page = 1
	}
	if limit <= 0 {
		limit = 8
	}

	if targetSensor == nil {
		return &SensorHistoryResponse{
			Sensor:     SensorHistoryHeader{ID: "-", SensorCode: "-", SensorName: "-", Unit: "-", Status: model.DeviceStatusOffline},
			Pagination: response.PaginationMeta{CurrentPage: page, PerPage: limit, TotalRecords: 0, TotalPages: 0},
			Data:       []SensorHistoryItem{},
		}, nil
	}

	// 2. Parse rentang tanggal (WIB presisi)
	startDate, endDate := parseDateRange(startDateStr, endDateStr)

	telemetries, totalRows, err := s.sensorRepo.GetTelemetryHistoryPaged(targetSensor.ID.String(), startDate, endDate, page, limit)
	if err != nil {
		return nil, err
	}

	totalPages := 0
	if totalRows > 0 {
		totalPages = int(math.Ceil(float64(totalRows) / float64(limit)))
	}

	now := time.Now()
	isOnline := s.IsDeviceOnline(now)
	if live, exists := s.GetLiveReading(targetSensor.SensorName); exists {
		if now.Sub(live.UpdatedAt) > 5*time.Minute {
			isOnline = false
		}
	} else if len(telemetries) > 0 {
		if now.Sub(telemetries[0].RecordedAt) > 5*time.Minute {
			isOnline = false
		}
	} else {
		isOnline = false
	}

	sensorStatus := model.DeviceStatusOffline
	if isOnline {
		sensorStatus = model.DeviceStatusOnline
	}

	sensorCode := SensorCodeMap[targetSensor.SensorName]
	if sensorCode == "" {
		sensorCode = "-"
	}

	telemetryIDs := make([]uuid.UUID, 0, len(telemetries))
	for _, tel := range telemetries {
		telemetryIDs = append(telemetryIDs, tel.ID)
	}

	alarmMap := make(map[uuid.UUID]string)
	alarmMsgMap := make(map[uuid.UUID]string)
	if len(telemetryIDs) > 0 {
		if alarms, err := s.sensorRepo.GetAlarmsByTelemetryIDs(telemetryIDs); err == nil {
			for _, a := range alarms {
				alarmMap[a.SensorTelemetryID] = a.AlarmLevel
				if a.Message != "" {
					alarmMsgMap[a.SensorTelemetryID] = a.Message
				}
			}
		}
	}

	configs, _ := s.sensorRepo.GetConfigurationsBySensorID(targetSensor.ID.String())

	var items []SensorHistoryItem
	for _, tel := range telemetries {
		val := tel.SensorValue
		kondisi := model.SeverityNormal
		status := model.DeviceStatusOnline

		if alarmLevel, exists := alarmMap[tel.ID]; exists && alarmLevel != "" {
			if alarmLevel == model.DeviceStatusOffline {
				status = model.DeviceStatusOffline
				kondisi = "-"
			} else {
				kondisi = alarmLevel
			}
		} else {
			kondisi, _, _ = EvaluateSensorWithConfigs(targetSensor.SensorType, val, 0, configs)
		}

		keterangan := utils.GetNormalTelemetryMessage(targetSensor.SensorName, false)
		if msg, ok := alarmMsgMap[tel.ID]; ok && msg != "" {
			keterangan = msg
		} else if status == model.DeviceStatusOffline {
			keterangan = utils.GetDeviceStatusTelemetryMessage(targetSensor.SensorName, model.DeviceStatusOffline, false)
		} else if kondisi != model.SeverityNormal && kondisi != "-" {
			keterangan = utils.GenerateTelemetryMessage(targetSensor.SensorName, targetSensor.SensorType, val, 0)
		}

		var valPtr *float64
		var kondisiPtr *string

		if status == model.DeviceStatusOffline {
			valPtr = nil
			kondisiPtr = nil
		} else {
			valCopy := val
			valPtr = &valCopy
			kondisiCopy := kondisi
			kondisiPtr = &kondisiCopy
		}

		items = append(items, SensorHistoryItem{
			ID:          tel.ID.String(),
			SensorValue: valPtr,
			Status:      status,
			Condition:   kondisiPtr,
			Description: keterangan,
			RecordedAt:  tel.RecordedAt,
		})
	}

	return &SensorHistoryResponse{
		Sensor: SensorHistoryHeader{
			ID:         targetSensor.ID.String(),
			SensorCode: sensorCode,
			SensorName: targetSensor.SensorName,
			Unit:       targetSensor.Unit,
			Status:     sensorStatus,
		},
		Pagination: response.PaginationMeta{
			CurrentPage:  page,
			PerPage:      limit,
			TotalRecords: totalRows,
			TotalPages:   totalPages,
		},
		Data: items,
	}, nil
}

// Ambil daftar alarm
func (s *SensorService) GetAlarms(status string, limit int) ([]model.Alarm, error) {
	alarms, err := s.sensorRepo.GetAlarms(status, limit)
	if err != nil {
		return nil, err
	}

	for i := range alarms {
		if alarms[i].Message == "" {
			sensorName := ""
			sensorType := ""
			if alarms[i].Sensor != nil {
				sensorName = alarms[i].Sensor.SensorName
				sensorType = alarms[i].Sensor.SensorType
			}
			val := 0.0
			if alarms[i].SensorTelemetry != nil {
				val = alarms[i].SensorTelemetry.SensorValue
			}
			alarms[i].Message = utils.GenerateTelemetryMessage(sensorName, sensorType, val, 0)
		}
	}

	return alarms, nil
}

// ActiveCriticalAlarmResponse merepresentasikan data alarm kritis aktif untuk modal popup
type ActiveCriticalAlarmResponse struct {
	ID           uuid.UUID  `json:"id"`
	TicketID     *uuid.UUID `json:"ticket_id"`
	TicketNumber string     `json:"ticket_number"`
	SensorID     uuid.UUID  `json:"sensor_id"`
	SensorCode   string     `json:"sensor_code"`
	SensorName   string     `json:"sensor_name"`
	SensorType   string     `json:"sensor_type"`
	Unit         string     `json:"unit"`
	CurrentValue float64    `json:"current_value"`
	Status       string     `json:"status"`
	Condition    string     `json:"condition"`
	Message      string     `json:"message"`
	TriggeredAt  time.Time  `json:"triggered_at"`
}

func (s *SensorService) GetUnassignedCriticalAlarms() ([]ActiveCriticalAlarmResponse, error) {
	result := []ActiveCriticalAlarmResponse{}
	if s == nil || s.sensorRepo == nil {
		return result, nil
	}
	tickets, err := s.sensorRepo.GetUnassignedCriticalTickets()
	if err != nil {
		return nil, err
	}
	for i := range tickets {
		ticket := &tickets[i]
		result = append(result, formatActiveCriticalAlarm(ticket.Alarm, ticket))
	}
	return result, nil
}

func formatActiveCriticalAlarm(alarm *model.Alarm, ticket *model.HelpdeskTicket) ActiveCriticalAlarmResponse {
	sensorName := ""
	sensorType := ""
	unit := ""
	sensorID := alarm.SensorID
	if alarm.Sensor != nil {
		sensorName = alarm.Sensor.SensorName
		sensorType = alarm.Sensor.SensorType
		unit = alarm.Sensor.Unit
		sensorID = alarm.Sensor.ID
	}

	val := 0.0
	if alarm.SensorTelemetry != nil {
		val = alarm.SensorTelemetry.SensorValue
	}

	msg := alarm.Message
	if msg == "" {
		msg = utils.GenerateTelemetryMessage(sensorName, sensorType, val, 0)
	}

	sensorCode := SensorCodeMap[sensorName]
	if sensorCode == "" {
		sensorCode = "SENSOR"
	}

	var ticketIDPtr *uuid.UUID
	ticketNumber := ""
	if ticket != nil && ticket.ID != uuid.Nil {
		ticketIDPtr = &ticket.ID
		ticketNumber = ticket.TicketNumber
	}

	return ActiveCriticalAlarmResponse{
		ID:           alarm.ID,
		TicketID:     ticketIDPtr,
		TicketNumber: ticketNumber,
		SensorID:     sensorID,
		SensorCode:   sensorCode,
		SensorName:   sensorName,
		SensorType:   sensorType,
		Unit:         unit,
		CurrentValue: val,
		Status:       alarm.Status,
		Condition:    alarm.AlarmLevel,
		Message:      msg,
		TriggeredAt:  alarm.TriggeredAt,
	}

}

// Request pembaruan threshold sensor
type ThresholdConfigInput struct {
	SeverityLevel string   `json:"severity_level" binding:"required"`
	Value         *float64 `json:"value"`
	MinThreshold  float64  `json:"min_threshold"`
	MaxThreshold  float64  `json:"max_threshold"`
}

type UpdateSensorThresholdRequest struct {
	ID         string                 `json:"id"`
	SensorID   string                 `json:"sensor_id"`
	SensorName string                 `json:"sensor_name"`
	Thresholds []ThresholdConfigInput `json:"thresholds" binding:"required"`
}

// Detail konfigurasi per baris pada modal Pengaturan Threshold
type SensorThresholdDetail struct {
	SeverityLevel string  `json:"severity_level"`
	Operator      string  `json:"operator"`
	Value         float64 `json:"value"`
	MinThreshold  float64 `json:"min_threshold"`
	MaxThreshold  float64 `json:"max_threshold"`
	IsEditable    bool    `json:"is_editable"`
}

// Respons detail konfigurasi threshold per sensor
type SensorThresholdResponse struct {
	ID         string                  `json:"id"`
	SensorCode string                  `json:"sensor_code"`
	SensorName string                  `json:"sensor_name"`
	SensorType string                  `json:"sensor_type"`
	Status     string                  `json:"status"`
	Unit       string                  `json:"unit"`
	IsEditable bool                    `json:"is_editable"`
	Thresholds []SensorThresholdDetail `json:"thresholds"`
}

// Cek apakah sensor memiliki ambang batas yang dapat diubah oleh pengguna
func isSensorEditable(sensorType string) bool {
	switch sensorType {
	case "Suhu", "Kelembapan", "Pintu", "Getaran":
		return true
	default:
		return false
	}
}

// Cari entitas sensor berdasarkan ID UUID, kode pendek (SHU-01, HUM-01), atau nama
func (s *SensorService) resolveSensor(sensorIDOrCode, sensorName string) (*model.Sensor, error) {
	var targetSensor *model.Sensor
	query := strings.TrimSpace(sensorIDOrCode)
	if query != "" {
		if mappedName, exists := CodeToSensorNameMap[strings.ToUpper(query)]; exists {
			targetSensor, _ = s.sensorRepo.GetSensorByName(mappedName)
		} else {
			sensors, _ := s.sensorRepo.GetAllSensorsWithConfig()
			for _, sn := range sensors {
				if sn.ID.String() == query || strings.EqualFold(sn.SensorName, query) {
					sCopy := sn
					targetSensor = &sCopy
					break
				}
			}
		}
	}
	if targetSensor == nil && strings.TrimSpace(sensorName) != "" {
		nameQuery := strings.TrimSpace(sensorName)
		if mappedName, exists := CodeToSensorNameMap[strings.ToUpper(nameQuery)]; exists {
			targetSensor, _ = s.sensorRepo.GetSensorByName(mappedName)
		} else {
			targetSensor, _ = s.sensorRepo.GetSensorByName(nameQuery)
		}
	}
	if targetSensor == nil {
		return nil, errors.New("sensor tidak ditemukan")
	}
	return targetSensor, nil
}

// Ambil konfigurasi threshold sensor saat ini untuk modal Pengaturan Threshold
func (s *SensorService) GetSensorThreshold(sensorQuery string) (*SensorThresholdResponse, error) {
	targetSensor, err := s.resolveSensor(sensorQuery, "")
	if err != nil {
		return nil, err
	}

	sensorIDStr := targetSensor.ID.String()
	configs, _ := s.sensorRepo.GetConfigurationsBySensorID(sensorIDStr)

	now := time.Now()
	deviceOnline := s.IsDeviceOnline(now)
	hasData := false
	lastUpdate := targetSensor.UpdatedAt

	if live, exists := s.GetLiveReading(targetSensor.SensorName); exists {
		lastUpdate = live.UpdatedAt
		hasData = true
	} else if tel, _ := s.sensorRepo.GetLatestTelemetry(sensorIDStr); tel != nil {
		lastUpdate = tel.RecordedAt
		hasData = true
	}

	onlineStatus := model.DeviceStatusOnline
	if !deviceOnline || !hasData || now.Sub(lastUpdate) > 5*time.Minute {
		onlineStatus = model.DeviceStatusOffline
	}

	shortCode := SensorCodeMap[targetSensor.SensorName]
	if shortCode == "" {
		shortCode = "-"
	}

	return &SensorThresholdResponse{
		ID:         sensorIDStr,
		SensorCode: shortCode,
		SensorName: targetSensor.SensorName,
		SensorType: targetSensor.SensorType,
		Status:     onlineStatus,
		Unit:       targetSensor.Unit,
		IsEditable: isSensorEditable(targetSensor.SensorType),
		Thresholds: buildSensorThresholdDetails(targetSensor.SensorName, targetSensor.SensorType, configs),
	}, nil
}

// Perbarui konfigurasi ambang batas sensor di database
func (s *SensorService) UpdateSensorThresholds(req UpdateSensorThresholdRequest, updatedBy uuid.UUID) (*SensorThresholdResponse, error) {
	if len(req.Thresholds) == 0 {
		return nil, errors.New("daftar ambang batas (thresholds) tidak boleh kosong")
	}

	sensorIDInput := req.ID
	if sensorIDInput == "" {
		sensorIDInput = req.SensorID
	}
	targetSensor, err := s.resolveSensor(sensorIDInput, req.SensorName)
	if err != nil {
		return nil, err
	}

	// Tolak perubahan jika sensor bersifat read-only (Asap, Kebocoran Air, Gerakan)
	if !isSensorEditable(targetSensor.SensorType) {
		return nil, fmt.Errorf("ambang batas untuk sensor %s bersifat tetap (read-only) dan tidak dapat diubah", targetSensor.SensorName)
	}

	for _, t := range req.Thresholds {
		if t.SeverityLevel != model.SeverityNormal && t.SeverityLevel != model.SeverityPeringatan && t.SeverityLevel != model.SeverityKritis {
			return nil, fmt.Errorf("severity_level tidak valid: %s (gunakan Normal, Peringatan, atau Kritis)", t.SeverityLevel)
		}
	}

	var newConfigs []model.SensorConfiguration

	switch targetSensor.SensorType {
	case "Suhu":
		// Validasi & kalkulasi untuk Sensor Suhu (SHU-01 & SHU-02: Normal, Peringatan, Kritis)
		var normMin, warnMin, critMin float64
		var hasNorm, hasWarn, hasCrit bool
		for _, t := range req.Thresholds {
			val := t.MinThreshold
			if t.Value != nil {
				val = *t.Value
			}
			switch t.SeverityLevel {
			case model.SeverityNormal:
				normMin = val
				hasNorm = true
			case model.SeverityPeringatan:
				warnMin = val
				hasWarn = true
			case model.SeverityKritis:
				critMin = val
				hasCrit = true
			}
		}
		if !hasNorm || !hasWarn || !hasCrit {
			return nil, errors.New("pengaturan threshold suhu wajib mencakup level Normal, Peringatan, dan Kritis")
		}
		if normMin < 0 {
			return nil, errors.New("nilai normal suhu tidak boleh negatif")
		}
		if warnMin <= normMin {
			return nil, errors.New("batas peringatan suhu harus lebih besar dari nilai normal")
		}
		if critMin <= warnMin {
			return nil, errors.New("batas kritis suhu harus lebih besar dari batas peringatan")
		}
		if critMin > 100 {
			return nil, errors.New("batas kritis suhu tidak boleh melebihi 100 °C")
		}

		newConfigs = []model.SensorConfiguration{
			{
				SensorID:      targetSensor.ID,
				SeverityLevel: model.SeverityNormal,
				MinThreshold:  normMin,
				MaxThreshold:  math.Max(normMin, warnMin-1),
				IsActive:      true,
				UpdatedBy:     updatedBy,
			},
			{
				SensorID:      targetSensor.ID,
				SeverityLevel: model.SeverityPeringatan,
				MinThreshold:  warnMin,
				MaxThreshold:  math.Max(warnMin, critMin-1),
				IsActive:      true,
				UpdatedBy:     updatedBy,
			},
			{
				SensorID:      targetSensor.ID,
				SeverityLevel: model.SeverityKritis,
				MinThreshold:  critMin,
				MaxThreshold:  100,
				IsActive:      true,
				UpdatedBy:     updatedBy,
			},
		}

	case "Kelembapan":
		// Validasi & kalkulasi untuk Sensor Kelembapan (HUM-01 & HUM-02: 5 batas rentang bawah & atas)
		var critInputs, warnInputs []ThresholdConfigInput
		var normInput *ThresholdConfigInput
		for i := range req.Thresholds {
			t := req.Thresholds[i]
			switch t.SeverityLevel {
			case model.SeverityKritis:
				critInputs = append(critInputs, t)
			case model.SeverityPeringatan:
				warnInputs = append(warnInputs, t)
			case model.SeverityNormal:
				tCopy := t
				normInput = &tCopy
			}
		}
		if len(critInputs) < 2 || len(warnInputs) < 2 || normInput == nil {
			return nil, errors.New("pengaturan threshold kelembapan wajib mencakup 5 batas: Kritis Bawah, Peringatan Bawah, Normal, Peringatan Atas, dan Kritis Atas")
		}

		// Ambil angka batas bawah kritis
		critLowMax := critInputs[0].MaxThreshold
		if critInputs[0].Value != nil {
			critLowMax = *critInputs[0].Value
		} else if critLowMax == 0 && critInputs[0].MinThreshold > 0 {
			critLowMax = critInputs[0].MinThreshold
		}

		// Ambil angka batas bawah peringatan
		warnLowMin := warnInputs[0].MinThreshold
		if warnInputs[0].Value != nil {
			warnLowMin = *warnInputs[0].Value
		}

		// Ambil angka nilai normal
		normMin := normInput.MinThreshold
		if normInput.Value != nil {
			normMin = *normInput.Value
		}

		// Ambil angka batas atas peringatan
		warnHighMin := warnInputs[1].MinThreshold
		if warnInputs[1].Value != nil {
			warnHighMin = *warnInputs[1].Value
		}

		// Ambil angka batas atas kritis
		critHighMin := critInputs[1].MinThreshold
		if critInputs[1].Value != nil {
			critHighMin = *critInputs[1].Value
		}

		// Pastikan urutan bawah ke atas apabila input dikirim tidak berurutan
		if critLowMax > critHighMin {
			critLowMax, critHighMin = critHighMin, critLowMax
		}
		if warnLowMin > warnHighMin {
			warnLowMin, warnHighMin = warnHighMin, warnLowMin
		}

		if critLowMax < 0 {
			return nil, errors.New("batas bawah kritis kelembapan tidak boleh negatif")
		}
		if warnLowMin <= critLowMax {
			return nil, errors.New("batas bawah peringatan harus lebih besar dari batas bawah kritis")
		}
		if normMin <= warnLowMin {
			return nil, errors.New("nilai normal harus lebih besar dari batas bawah peringatan")
		}
		if warnHighMin <= normMin {
			return nil, errors.New("batas atas peringatan harus lebih besar dari nilai normal")
		}
		if critHighMin <= warnHighMin {
			return nil, errors.New("batas atas kritis harus lebih besar dari batas atas peringatan")
		}
		if critHighMin > 100 {
			return nil, errors.New("batas atas kritis kelembapan tidak boleh melebihi 100 %")
		}

		newConfigs = []model.SensorConfiguration{
			{
				SensorID:      targetSensor.ID,
				SeverityLevel: model.SeverityKritis,
				MinThreshold:  0,
				MaxThreshold:  critLowMax,
				IsActive:      true,
				UpdatedBy:     updatedBy,
			},
			{
				SensorID:      targetSensor.ID,
				SeverityLevel: model.SeverityPeringatan,
				MinThreshold:  warnLowMin,
				MaxThreshold:  math.Max(warnLowMin, normMin-1),
				IsActive:      true,
				UpdatedBy:     updatedBy,
			},
			{
				SensorID:      targetSensor.ID,
				SeverityLevel: model.SeverityNormal,
				MinThreshold:  normMin,
				MaxThreshold:  math.Max(normMin, warnHighMin-1),
				IsActive:      true,
				UpdatedBy:     updatedBy,
			},
			{
				SensorID:      targetSensor.ID,
				SeverityLevel: model.SeverityPeringatan,
				MinThreshold:  warnHighMin,
				MaxThreshold:  math.Max(warnHighMin, critHighMin-1),
				IsActive:      true,
				UpdatedBy:     updatedBy,
			},
			{
				SensorID:      targetSensor.ID,
				SeverityLevel: model.SeverityKritis,
				MinThreshold:  critHighMin,
				MaxThreshold:  100,
				IsActive:      true,
				UpdatedBy:     updatedBy,
			},
		}

	case "Pintu":
		// Validasi & kalkulasi untuk Sensor Pintu (DOOR-01: Normal dikunci di 0/Tertutup, hanya Peringatan yang dapat diubah)
		var warnMin float64
		hasWarn := false
		for _, t := range req.Thresholds {
			val := t.MinThreshold
			if t.Value != nil {
				val = *t.Value
			}
			switch t.SeverityLevel {
			case model.SeverityNormal:
				if val != 0 {
					return nil, errors.New("ambang batas normal pada sensor pintu bersifat tetap (Tertutup) dan tidak dapat diubah")
				}
			case model.SeverityPeringatan:
				warnMin = val
				hasWarn = true
			case model.SeverityKritis:
				return nil, errors.New("sensor pintu hanya memiliki ambang batas Normal dan Peringatan")
			}
		}
		if !hasWarn {
			return nil, errors.New("pengaturan threshold pintu wajib menyertakan batas Peringatan")
		}
		if warnMin < 1 {
			return nil, errors.New("batas peringatan durasi pintu terbuka minimal 1 menit")
		}
		if warnMin > 1440 {
			return nil, errors.New("batas peringatan durasi pintu terbuka maksimal 1440 menit")
		}

		newConfigs = []model.SensorConfiguration{
			{
				SensorID:      targetSensor.ID,
				SeverityLevel: model.SeverityNormal,
				MinThreshold:  0,
				MaxThreshold:  math.Max(0, warnMin-1),
				IsActive:      true,
				UpdatedBy:     updatedBy,
			},
			{
				SensorID:      targetSensor.ID,
				SeverityLevel: model.SeverityPeringatan,
				MinThreshold:  warnMin,
				MaxThreshold:  100,
				IsActive:      true,
				UpdatedBy:     updatedBy,
			},
		}

	case "Getaran":
		// Validasi & kalkulasi untuk Sensor Getaran (VBR-01: Normal dikunci di 0/Tidak terdeteksi, hanya Kritis yang dapat diubah)
		var critMin float64
		hasCrit := false
		for _, t := range req.Thresholds {
			val := t.MinThreshold
			if t.Value != nil {
				val = *t.Value
			}
			switch t.SeverityLevel {
			case model.SeverityNormal:
				if val != 0 {
					return nil, errors.New("ambang batas normal pada sensor getaran bersifat tetap (Tidak terdeteksi) dan tidak dapat diubah")
				}
			case model.SeverityKritis:
				critMin = val
				hasCrit = true
			case model.SeverityPeringatan:
				return nil, errors.New("sensor getaran hanya memiliki ambang batas Normal dan Kritis")
			}
		}
		if !hasCrit {
			return nil, errors.New("pengaturan threshold getaran wajib menyertakan batas Kritis")
		}
		if critMin < 1 {
			return nil, errors.New("batas kritis durasi getaran minimal 1 detik")
		}
		if critMin > 3600 {
			return nil, errors.New("batas kritis durasi getaran maksimal 3600 detik")
		}

		newConfigs = []model.SensorConfiguration{
			{
				SensorID:      targetSensor.ID,
				SeverityLevel: model.SeverityNormal,
				MinThreshold:  0,
				MaxThreshold:  math.Max(0, critMin-1),
				IsActive:      true,
				UpdatedBy:     updatedBy,
			},
			{
				SensorID:      targetSensor.ID,
				SeverityLevel: model.SeverityKritis,
				MinThreshold:  critMin,
				MaxThreshold:  100,
				IsActive:      true,
				UpdatedBy:     updatedBy,
			},
		}
	}

	if err := s.sensorRepo.UpdateSensorConfigurations(targetSensor.ID, newConfigs); err != nil {
		return nil, err
	}

	if s.notificationService != nil {
		s.notificationService.NotifyThresholdUpdated(updatedBy, targetSensor.ID, targetSensor.SensorName)
	}

	return s.GetSensorThreshold(targetSensor.ID.String())
}

// Data untuk halaman Manajemen Sensor
type SensorManagementItem struct {
	ID           string                  `json:"id"`
	SensorCode   string                  `json:"sensor_code"`
	SensorName   string                  `json:"sensor_name"`
	Unit         string                  `json:"unit"`
	CurrentValue *float64                `json:"current_value"`
	Status       string                  `json:"status"`
	IsEditable   bool                    `json:"is_editable"`
	Thresholds   []SensorThresholdDetail `json:"thresholds"`
	sensorType   string
	isOffline    bool
}

type SensorManagementSummary struct {
	TotalSensor int `json:"total_sensor"`
	Online      int `json:"online"`
	Offline     int `json:"offline"`
}

type SensorManagementResponse struct {
	Summary SensorManagementSummary `json:"summary"`
	Data    []SensorManagementItem  `json:"data"`
}

var SensorCodeMap = map[string]string{
	"Suhu Ruang Server":       "SHU-01",
	"Suhu Rak Server":         "SHU-02",
	"Kelembapan Ruang Server": "HUM-01",
	"Kelembapan Rak Server":   "HUM-02",
	"Deteksi Asap":            "SMK-01",
	"Pintu Ruang Server":      "DOOR-01",
	"Deteksi Getaran":         "VBR-01",
	"Deteksi Kebocoran Air":   "LEAK-01",
	"Deteksi Gerakan":         "MOV-01",
}

var sensorOrderMap = map[string]int{
	"Suhu Ruang Server":       1,
	"Suhu Rak Server":         2,
	"Kelembapan Ruang Server": 3,
	"Kelembapan Rak Server":   4,
	"Pintu Ruang Server":      5,
	"Deteksi Gerakan":         6,
	"Deteksi Getaran":         7,
	"Deteksi Asap":            8,
	"Deteksi Kebocoran Air":   9,
}

// Bangun struktur data threshold numerik murni secara dinamis dari konfigurasi database
func buildSensorThresholdDetails(_, sensorType string, configs []model.SensorConfiguration) []SensorThresholdDetail {
	switch sensorType {
	case "Suhu":
		normMin, normMax := 0.0, 26.0
		warnMin, warnMax := 27.0, 29.0
		critMin, critMax := 30.0, 100.0
		for _, c := range configs {
			switch c.SeverityLevel {
			case model.SeverityNormal:
				normMin, normMax = c.MinThreshold, c.MaxThreshold
			case model.SeverityPeringatan:
				warnMin, warnMax = c.MinThreshold, c.MaxThreshold
			case model.SeverityKritis:
				critMin, critMax = c.MinThreshold, c.MaxThreshold
			}
		}
		return []SensorThresholdDetail{
			{
				SeverityLevel: model.SeverityNormal,
				Operator:      ">=",
				Value:         normMin,
				MinThreshold:  normMin,
				MaxThreshold:  normMax,
				IsEditable:    true,
			},
			{
				SeverityLevel: model.SeverityPeringatan,
				Operator:      ">=",
				Value:         warnMin,
				MinThreshold:  warnMin,
				MaxThreshold:  warnMax,
				IsEditable:    true,
			},
			{
				SeverityLevel: model.SeverityKritis,
				Operator:      ">=",
				Value:         critMin,
				MinThreshold:  critMin,
				MaxThreshold:  critMax,
				IsEditable:    true,
			},
		}

	case "Kelembapan":
		critLowMin, critLowMax := 0.0, 29.0
		warnLowMin, warnLowMax := 30.0, 39.0
		normMin, normMax := 40.0, 60.0
		warnHighMin, warnHighMax := 61.0, 70.0
		critHighMin, critHighMax := 71.0, 100.0

		if len(configs) > 0 {
			sorted := make([]model.SensorConfiguration, len(configs))
			copy(sorted, configs)
			sort.Slice(sorted, func(i, j int) bool {
				return sorted[i].MinThreshold < sorted[j].MinThreshold
			})

			var kritisList, warnList []model.SensorConfiguration
			for _, c := range sorted {
				switch c.SeverityLevel {
				case model.SeverityKritis:
					kritisList = append(kritisList, c)
				case model.SeverityPeringatan:
					warnList = append(warnList, c)
				case model.SeverityNormal:
					normMin, normMax = c.MinThreshold, c.MaxThreshold
				}
			}
			if len(kritisList) >= 2 {
				critLowMin, critLowMax = kritisList[0].MinThreshold, kritisList[0].MaxThreshold
				critHighMin, critHighMax = kritisList[len(kritisList)-1].MinThreshold, kritisList[len(kritisList)-1].MaxThreshold
			}
			if len(warnList) >= 2 {
				warnLowMin, warnLowMax = warnList[0].MinThreshold, warnList[0].MaxThreshold
				warnHighMin, warnHighMax = warnList[len(warnList)-1].MinThreshold, warnList[len(warnList)-1].MaxThreshold
			}
		}

		return []SensorThresholdDetail{
			{
				SeverityLevel: model.SeverityKritis,
				Operator:      "<=",
				Value:         critLowMax,
				MinThreshold:  critLowMin,
				MaxThreshold:  critLowMax,
				IsEditable:    true,
			},
			{
				SeverityLevel: model.SeverityPeringatan,
				Operator:      ">=",
				Value:         warnLowMin,
				MinThreshold:  warnLowMin,
				MaxThreshold:  warnLowMax,
				IsEditable:    true,
			},
			{
				SeverityLevel: model.SeverityNormal,
				Operator:      ">=",
				Value:         normMin,
				MinThreshold:  normMin,
				MaxThreshold:  normMax,
				IsEditable:    true,
			},
			{
				SeverityLevel: model.SeverityPeringatan,
				Operator:      ">=",
				Value:         warnHighMin,
				MinThreshold:  warnHighMin,
				MaxThreshold:  warnHighMax,
				IsEditable:    true,
			},
			{
				SeverityLevel: model.SeverityKritis,
				Operator:      ">=",
				Value:         critHighMin,
				MinThreshold:  critHighMin,
				MaxThreshold:  critHighMax,
				IsEditable:    true,
			},
		}

	case "Pintu":
		warnMin, warnMax := 5.0, 100.0
		for _, c := range configs {
			if c.SeverityLevel == model.SeverityPeringatan && c.MinThreshold > 0 {
				warnMin, warnMax = c.MinThreshold, c.MaxThreshold
			}
		}
		return []SensorThresholdDetail{
			{
				SeverityLevel: model.SeverityNormal,
				Operator:      "=",
				Value:         0,
				MinThreshold:  0,
				MaxThreshold:  math.Max(0, warnMin-1),
				IsEditable:    false,
			},
			{
				SeverityLevel: model.SeverityPeringatan,
				Operator:      ">=",
				Value:         warnMin,
				MinThreshold:  warnMin,
				MaxThreshold:  warnMax,
				IsEditable:    true,
			},
		}

	case "Getaran":
		critMin, critMax := 5.0, 100.0
		for _, c := range configs {
			if c.SeverityLevel == model.SeverityKritis && c.MinThreshold > 0 {
				critMin, critMax = c.MinThreshold, c.MaxThreshold
			}
		}
		return []SensorThresholdDetail{
			{
				SeverityLevel: model.SeverityNormal,
				Operator:      "=",
				Value:         0,
				MinThreshold:  0,
				MaxThreshold:  math.Max(0, critMin-1),
				IsEditable:    false,
			},
			{
				SeverityLevel: model.SeverityKritis,
				Operator:      ">=",
				Value:         critMin,
				MinThreshold:  critMin,
				MaxThreshold:  critMax,
				IsEditable:    true,
			},
		}

	case "Kebocoran Air":
		return []SensorThresholdDetail{
			{
				SeverityLevel: model.SeverityNormal,
				Operator:      "=",
				Value:         0,
				MinThreshold:  0,
				MaxThreshold:  0,
				IsEditable:    false,
			},
			{
				SeverityLevel: model.SeverityKritis,
				Operator:      ">=",
				Value:         1,
				MinThreshold:  1,
				MaxThreshold:  1,
				IsEditable:    false,
			},
		}

	default:
		return []SensorThresholdDetail{
			{
				SeverityLevel: model.SeverityNormal,
				Operator:      "=",
				Value:         0,
				MinThreshold:  0,
				MaxThreshold:  0,
				IsEditable:    false,
			},
			{
				SeverityLevel: model.SeverityKritis,
				Operator:      ">=",
				Value:         1,
				MinThreshold:  1,
				MaxThreshold:  1,
				IsEditable:    false,
			},
		}
	}
}

// Ambil data tabel Manajemen Sensor
func (s *SensorService) GetSensorManagementData(search, sensorTypeFilter, statusFilter string) (*SensorManagementResponse, error) {
	sensors, err := s.sensorRepo.GetAllSensorsWithConfig()
	if err != nil {
		return nil, err
	}
	allConfigsMap, _ := s.sensorRepo.GetAllActiveConfigurations()

	now := time.Now()
	deviceOnline := s.IsDeviceOnline(now)
	isOccupied := s.IsServerRoomOccupied()

	var allItems []SensorManagementItem
	onlineCount := 0
	offlineCount := 0

	for _, sensor := range sensors {
		sensorIDStr := sensor.ID.String()
		configs := allConfigsMap[sensorIDStr]
		currentVal := 0.0
		lastUpdate := sensor.UpdatedAt
		hasData := false
		durationStatus := ""
		isMaintenanceSensor := isOccupied && IsMaintenanceTargetSensor(sensor.SensorType, sensor.SensorName)

		if sensor.SensorType == "Getaran" {
			v, stat := s.EvaluateDurationSensor(sensor.SensorName, now)
			currentVal = v
			durationStatus = stat
			if live, exists := s.GetLiveReading(sensor.SensorName); exists {
				lastUpdate = live.UpdatedAt
				hasData = true
			} else if deviceOnline {
				lastUpdate = s.lastDeviceHeartbeat
				hasData = true
			} else if telemetry, _ := s.sensorRepo.GetLatestTelemetry(sensorIDStr); telemetry != nil {
				lastUpdate = telemetry.RecordedAt
				hasData = true
			}
		} else if sensor.SensorType == "Gerakan" {
			v, stat := s.EvaluateDurationSensor(sensor.SensorName, now)
			currentVal = v
			durationStatus = stat
			if live, exists := s.GetLiveReading(sensor.SensorName); exists {
				lastUpdate = live.UpdatedAt
				hasData = true
			} else if deviceOnline {
				lastUpdate = s.lastDeviceHeartbeat
				hasData = true
			} else if telemetry, _ := s.sensorRepo.GetLatestTelemetry(sensorIDStr); telemetry != nil {
				lastUpdate = telemetry.RecordedAt
				hasData = true
			}
		} else if live, exists := s.GetLiveReading(sensor.SensorName); exists {
			currentVal = live.Value
			lastUpdate = live.UpdatedAt
			hasData = true

			if now.Before(live.LatchedUntil) && live.LatchedStatus != "" {
				currentVal = live.LatchedValue
				if currentVal == 0 {
					currentVal = 1.0
				}
				durationStatus = live.LatchedStatus
			}
		} else {
			telemetry, _ := s.sensorRepo.GetLatestTelemetry(sensorIDStr)
			if telemetry != nil {
				currentVal = telemetry.SensorValue
				lastUpdate = telemetry.RecordedAt
				hasData = true
			}
		}

		isOffline := false
		if !deviceOnline || !hasData || now.Sub(lastUpdate) > 5*time.Minute {
			isOffline = true
			offlineCount++
		} else {
			onlineCount++
		}

		if isMaintenanceSensor {
			s.ClearSensorDetectionLatch(sensor.SensorName)
			currentVal = 0.0
		}

		status := model.SeverityNormal
		if isOffline {
			status = model.DeviceStatusOffline
		} else if isMaintenanceSensor {
			status = model.SeverityMaintenance
		} else {
			if strings.EqualFold(sensor.SensorType, "Pintu") || strings.EqualFold(sensor.SensorName, "Pintu Ruang Server") {
				if currentVal >= 1.0 {
					status = model.SeverityPeringatan
				} else {
					status = model.SeverityNormal
				}
			} else if durationStatus != "" && (sensor.SensorType == "Getaran" || sensor.SensorType == "Gerakan") {
				status = durationStatus
			} else {
				status, _, _ = EvaluateSensorWithConfigs(sensor.SensorType, currentVal, 0, configs)
			}
		}

		shortCode := SensorCodeMap[sensor.SensorName]
		if shortCode == "" {
			shortCode = "-"
		}

		thresholds := buildSensorThresholdDetails(sensor.SensorName, sensor.SensorType, configs)

		var currentValPtr *float64
		if !isOffline {
			valCopy := currentVal
			currentValPtr = &valCopy
		}

		item := SensorManagementItem{
			ID:           sensorIDStr,
			SensorCode:   shortCode,
			SensorName:   sensor.SensorName,
			Unit:         sensor.Unit,
			CurrentValue: currentValPtr,
			Status:       status,
			IsEditable:   isSensorEditable(sensor.SensorType),
			Thresholds:   thresholds,
			sensorType:   sensor.SensorType,
			isOffline:    isOffline,
		}

		allItems = append(allItems, item)
	}

	// Filter pencarian dan tipe sensor
	search = strings.ToLower(strings.TrimSpace(search))
	sensorTypeFilter = strings.ToUpper(strings.TrimSpace(sensorTypeFilter))
	statusFilter = strings.ToUpper(strings.TrimSpace(statusFilter))

	var filtered []SensorManagementItem
	for _, item := range allItems {
		if sensorTypeFilter != "" && sensorTypeFilter != "ALL" && sensorTypeFilter != "SEMUA" {
			if !strings.EqualFold(item.sensorType, sensorTypeFilter) {
				continue
			}
		}

		if statusFilter != "" && statusFilter != "ALL" && statusFilter != "SEMUA" {
			if strings.EqualFold(statusFilter, model.DeviceStatusOnline) && item.isOffline {
				continue
			}
			if strings.EqualFold(statusFilter, model.DeviceStatusOffline) && !item.isOffline {
				continue
			}
			if !strings.EqualFold(statusFilter, model.DeviceStatusOnline) && !strings.EqualFold(statusFilter, model.DeviceStatusOffline) {
				if !strings.EqualFold(item.Status, statusFilter) {
					continue
				}
			}
		}

		if search != "" {
			matchName := strings.Contains(strings.ToLower(item.SensorName), search)
			matchCode := strings.Contains(strings.ToLower(item.SensorCode), search)
			if !matchName && !matchCode {
				continue
			}
		}

		filtered = append(filtered, item)
	}

	sort.Slice(filtered, func(i, j int) bool {
		orderI := sensorOrderMap[filtered[i].SensorName]
		orderJ := sensorOrderMap[filtered[j].SensorName]
		if orderI == 0 {
			orderI = 99
		}
		if orderJ == 0 {
			orderJ = 99
		}
		return orderI < orderJ
	})

	return &SensorManagementResponse{
		Summary: SensorManagementSummary{
			TotalSensor: len(allItems),
			Online:      onlineCount,
			Offline:     offlineCount,
		},
		Data: filtered,
	}, nil
}
