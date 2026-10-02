package service

import (
	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"
	"sync"
	"time"
)

type LiveSensorReading struct {
	Value          float64
	UpdatedAt      time.Time
	ActiveSince    *time.Time
	LastActive     time.Time
	ActiveDuration float64
	LatchedStatus  string
	LatchedUntil   time.Time
}

type SensorService struct {
	sensorRepo *repository.SensorRepository
	liveMu     sync.RWMutex
	liveData   map[string]LiveSensorReading
}

func NewSensorService(repo *repository.SensorRepository) *SensorService {
	return &SensorService{
		sensorRepo: repo,
		liveData:   make(map[string]LiveSensorReading),
	}
}

// TriggerDetection mencatat sinyal deteksi dari sensor berbasis durasi (Getaran/Gerakan) secara berkelanjutan
func (s *SensorService) TriggerDetection(sensorName string, now time.Time) {
	s.liveMu.Lock()
	defer s.liveMu.Unlock()
	if s.liveData == nil {
		s.liveData = make(map[string]LiveSensorReading)
	}

	windowTimeout := 3 * time.Second
	if sensorName == "Sensor Gerakan" {
		windowTimeout = 6 * time.Second
	}

	reading, exists := s.liveData[sensorName]
	if !exists || reading.ActiveSince == nil || now.Sub(reading.LastActive) > windowTimeout {
		// Sesi baru
		reading.ActiveSince = &now
	}

	reading.LastActive = now
	reading.UpdatedAt = now
	reading.Value = 1.0

	dur := now.Sub(*reading.ActiveSince).Seconds()
	reading.ActiveDuration = dur

	// Evaluasi ambang batas: Normal <= 2s, Peringatan 3-4s, Kritis >= 5s
	// Ditahan (Hold-Time) selama 15-20 detik agar terlihat jelas di layar dashboard
	if dur >= 5.0 {
		reading.LatchedStatus = "CRITICAL"
		reading.LatchedUntil = now.Add(20 * time.Second)
	} else if dur >= 3.0 {
		if reading.LatchedStatus != "CRITICAL" || now.After(reading.LatchedUntil) {
			reading.LatchedStatus = "WARNING"
			reading.LatchedUntil = now.Add(15 * time.Second)
		}
	}

	s.liveData[sensorName] = reading
}

// EndDetection mencatat ketika sensor (seperti gerakan) selesai mendeteksi secara eksplisit
func (s *SensorService) EndDetection(sensorName string, now time.Time) {
	s.liveMu.Lock()
	defer s.liveMu.Unlock()
	if s.liveData == nil {
		return
	}

	reading, exists := s.liveData[sensorName]
	if !exists || reading.ActiveSince == nil {
		return
	}

	dur := now.Sub(*reading.ActiveSince).Seconds()
	if dur >= 5.0 {
		reading.LatchedStatus = "CRITICAL"
		reading.LatchedUntil = now.Add(20 * time.Second)
	} else if dur >= 3.0 {
		if reading.LatchedStatus != "CRITICAL" || now.After(reading.LatchedUntil) {
			reading.LatchedStatus = "WARNING"
			reading.LatchedUntil = now.Add(15 * time.Second)
		}
	}

	reading.Value = 0.0
	reading.ActiveSince = nil
	reading.ActiveDuration = 0.0
	reading.UpdatedAt = now
	s.liveData[sensorName] = reading
}

// EvaluateDurationSensor mengevaluasi nilai dan status sensor durasi (Getaran/Gerakan) saat dashboard diakses
func (s *SensorService) EvaluateDurationSensor(sensorName string, now time.Time) (float64, string) {
	s.liveMu.Lock()
	defer s.liveMu.Unlock()
	if s.liveData == nil {
		return 0.0, "NORMAL"
	}

	reading, exists := s.liveData[sensorName]
	if !exists {
		return 0.0, "NORMAL"
	}

	windowTimeout := 3 * time.Second
	if sensorName == "Sensor Gerakan" {
		windowTimeout = 6 * time.Second
	}

	// Sensor masih dianggap aktif bergetar/bergerak jika sinyal masuk dalam windowTimeout terakhir
	isActive := reading.ActiveSince != nil && now.Sub(reading.LastActive) <= windowTimeout

	currentVal := 0.0
	if isActive {
		currentVal = 1.0
		dur := now.Sub(*reading.ActiveSince).Seconds()
		reading.ActiveDuration = dur
		if dur >= 5.0 {
			reading.LatchedStatus = "CRITICAL"
			reading.LatchedUntil = now.Add(20 * time.Second)
		} else if dur >= 3.0 {
			if reading.LatchedStatus != "CRITICAL" || now.After(reading.LatchedUntil) {
				reading.LatchedStatus = "WARNING"
				reading.LatchedUntil = now.Add(15 * time.Second)
			}
		}
	} else {
		// Sensor sudah diam
		reading.Value = 0.0
		reading.ActiveSince = nil
		reading.ActiveDuration = 0.0
	}

	status := "NORMAL"
	if now.Before(reading.LatchedUntil) && reading.LatchedStatus != "" {
		status = reading.LatchedStatus
	} else {
		reading.LatchedStatus = ""
	}

	s.liveData[sensorName] = reading
	return currentVal, status
}

// UpdateLiveReading mencatat pembacaan data sensor real-time ke memori RAM
func (s *SensorService) UpdateLiveReading(sensorName string, val float64, t time.Time) {
	s.liveMu.Lock()
	defer s.liveMu.Unlock()
	if s.liveData == nil {
		s.liveData = make(map[string]LiveSensorReading)
	}

	prev, exists := s.liveData[sensorName]
	var activeSince *time.Time
	activeDuration := 0.0

	if val > 0 {
		if exists && prev.Value > 0 && prev.ActiveSince != nil {
			activeSince = prev.ActiveSince
			activeDuration = t.Sub(*activeSince).Seconds()
		} else {
			activeSince = &t
			activeDuration = 0.0
		}
	} else {
		activeSince = nil
		activeDuration = 0.0
	}

	s.liveData[sensorName] = LiveSensorReading{
		Value:          val,
		UpdatedAt:      t,
		ActiveSince:    activeSince,
		ActiveDuration: activeDuration,
		LastActive:     prev.LastActive,
		LatchedStatus:  prev.LatchedStatus,
		LatchedUntil:   prev.LatchedUntil,
	}
}

// GetActiveDuration mengembalikan durasi (dalam detik) selama sensor bernilai aktif (1.0)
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

// GetLiveReading mengambil data sensor real-time dari memori RAM
func (s *SensorService) GetLiveReading(sensorName string) (LiveSensorReading, bool) {
	s.liveMu.RLock()
	defer s.liveMu.RUnlock()
	if s.liveData == nil {
		return LiveSensorReading{}, false
	}
	reading, exists := s.liveData[sensorName]
	return reading, exists
}

// DashboardSensorResponse adalah struktur data (JSON) yang akan dikirim ke Frontend
type DashboardSensorResponse struct {
	SensorID       string    `json:"sensor_id"`
	SensorName     string    `json:"sensor_name"`
	Unit           string    `json:"unit"`
	CurrentValue   float64   `json:"current_value"`
	Status         string    `json:"status"` // NORMAL, WARNING, CRITICAL, EMERGENCY, OFFLINE
	MinThreshold   float64   `json:"min_threshold"`
	MaxThreshold   float64   `json:"max_threshold"`
	LastUpdated    time.Time `json:"last_updated"`
}

func (s *SensorService) GetDashboardData() ([]DashboardSensorResponse, error) {
	// 1. Ambil semua sensor
	sensors, err := s.sensorRepo.GetAllSensorsWithConfig()
	if err != nil {
		return nil, err
	}

	var response []DashboardSensorResponse

	severityRank := map[string]int{
		"OFFLINE":   -1,
		"NORMAL":    0,
		"WARNING":   1,
		"CRITICAL":  2,
		"EMERGENCY": 3,
	}

	// 2. Loop setiap sensor untuk menyusun data dashboard
	for _, sensor := range sensors {
		sensorIDStr := sensor.ID.String()

		currentVal := 0.0
		lastUpdate := sensor.UpdatedAt
		hasData := false

		now := time.Now()
		durationStatus := ""

		// Cek apakah ada data real-time di Live Cache (RAM)
		if sensor.SensorType == "VIBRATION" || sensor.SensorType == "MOTION" {
			v, stat := s.EvaluateDurationSensor(sensor.SensorName, now)
			currentVal = v
			durationStatus = stat
			hasData = true
			if live, exists := s.GetLiveReading(sensor.SensorName); exists {
				lastUpdate = live.UpdatedAt
			}
		} else if live, exists := s.GetLiveReading(sensor.SensorName); exists {
			currentVal = live.Value
			lastUpdate = live.UpdatedAt
			hasData = true
		} else {
			// Fallback: Ambil telemetry terbaru dari database jika belum ada data di RAM
			telemetry, _ := s.sensorRepo.GetLatestTelemetry(sensorIDStr)
			if telemetry != nil {
				currentVal = telemetry.SensorValue
				lastUpdate = telemetry.RecordedAt
				hasData = true
			}
		}

		// Evaluasi apakah sensor offline (belum pernah kirim data ATAU tidak ada data baru > 5 menit)
		isTimeout := hasData && now.Sub(lastUpdate) > 5*time.Minute
		isOffline := !hasData || isTimeout

		status := "NORMAL"
		if isOffline {
			status = "OFFLINE"
		}

		// Ambil konfigurasi (threshold)
		configs, _ := s.sensorRepo.GetConfigurationsBySensorID(sensorIDStr)
		var activeMin, activeMax float64

		// 1. Tentukan acuan ambang batas normal untuk dashboard (prioritaskan level NORMAL)
		for _, config := range configs {
			if config.SeverityLevel == "NORMAL" {
				activeMin = config.MinThreshold
				activeMax = config.MaxThreshold
				break
			} else if config.SeverityLevel == "WARNING" && activeMin == 0 && activeMax == 0 {
				activeMin = config.MinThreshold
				activeMax = config.MaxThreshold
			}
		}
		if activeMin == 0 && activeMax == 0 && len(configs) > 0 {
			activeMin = configs[0].MinThreshold
			activeMax = configs[0].MaxThreshold
		}

		// 2. Evaluasi status keparahan jika sensor tidak offline
		if !isOffline {
			if sensor.SensorType == "TEMPERATURE" {
				// Sesuai UI:
				// Normal: 0 - 26 °C
				// Peringatan: 27 - 29 °C
				// Kritis: 30 - 100 °C
				if currentVal >= 30.0 {
					status = "CRITICAL"
				} else if currentVal > 26.0 {
					status = "WARNING"
				} else {
					status = "NORMAL"
				}
			} else if sensor.SensorType == "HUMIDITY" {
				// Sesuai UI:
				// Kritis bawah: <= 29 %RH
				// Peringatan bawah: 30 - 39 %RH
				// Normal: 40 - 60 %RH
				// Peringatan atas: 61 - 70 %RH
				// Kritis atas: >= 71 %RH
				if currentVal <= 29.0 || currentVal >= 71.0 {
					status = "CRITICAL"
				} else if (currentVal >= 30.0 && currentVal < 40.0) || (currentVal > 60.0 && currentVal <= 70.0) {
					status = "WARNING"
				} else {
					status = "NORMAL"
				}
			} else if sensor.SensorType == "VIBRATION" || sensor.SensorType == "MOTION" {
				if durationStatus != "" {
					status = durationStatus
				}
			} else {
				// Sensor boolean murni langsung (Pintu, Asap, Kebocoran Air: 0 = Normal, 1 = Bahaya)
				for _, config := range configs {
					if currentVal > config.MaxThreshold {
						if severityRank[config.SeverityLevel] > severityRank[status] {
							status = config.SeverityLevel
						}
					}
				}
			}
		}

		// 3. Susun ke dalam format respons
		card := DashboardSensorResponse{
			SensorID:     sensorIDStr,
			SensorName:   sensor.SensorName,
			Unit:         sensor.Unit,
			CurrentValue: currentVal,
			Status:       status,
			MinThreshold: activeMin,
			MaxThreshold: activeMax,
			LastUpdated:  lastUpdate,
		}
		response = append(response, card)
	}

	return response, nil
}

// GetSensorHistory mengambil riwayat telemetri untuk grafik
func (s *SensorService) GetSensorHistory(sensorID string, limit int) ([]model.SensorTelemetry, error) {
	return s.sensorRepo.GetTelemetryHistory(sensorID, limit)
}

// GetAlarms mengambil daftar peringatan/alarm
func (s *SensorService) GetAlarms(status string, limit int) ([]model.Alarm, error) {
	return s.sensorRepo.GetAlarms(status, limit)
}

