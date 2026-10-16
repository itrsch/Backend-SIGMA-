package service

import (
	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"
	"server-room-auth/pkg/utils"
	"sync"
	"time"
)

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
	liveMu              sync.RWMutex
	liveData            map[string]LiveSensorReading
	lastDeviceHeartbeat time.Time
}

func NewSensorService(repo *repository.SensorRepository) *SensorService {
	return &SensorService{
		sensorRepo: repo,
		liveData:   make(map[string]LiveSensorReading),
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

	// Tahan aktif selama 20 detik dari trigger terakhir
	reading.LatchedUntil = now.Add(20 * time.Second)
	reading.LatchedValue = 1.0

	// Evaluasi ambang batas: Normal < 3s, Peringatan 3-4s, Kritis >= 5s
	if dur >= 5.0 {
		reading.LatchedStatus = "CRITICAL"
	} else if dur >= 3.0 {
		if reading.LatchedStatus != "CRITICAL" {
			reading.LatchedStatus = "WARNING"
		}
	} else {
		reading.LatchedStatus = "NORMAL"
	}

	s.liveData[sensorName] = reading
}

// Akhiri deteksi fisik dengan hold-time 20 detik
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
	reading.LatchedUntil = now.Add(20 * time.Second)
	reading.LatchedValue = 1.0

	if dur >= 5.0 {
		reading.LatchedStatus = "CRITICAL"
	} else if dur >= 3.0 {
		if reading.LatchedStatus != "CRITICAL" {
			reading.LatchedStatus = "WARNING"
		}
	} else {
		reading.LatchedStatus = "NORMAL"
	}
	// Tetap bernilai 1.0 selama masa hold-time 20 detik jika WARNING/CRITICAL
	if reading.LatchedStatus != "NORMAL" {
		reading.Value = 1.0
	} else {
		reading.Value = 0.0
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

	isActive := reading.ActiveSince != nil && now.Sub(reading.LastActive) <= windowTimeout

	currentVal := 0.0
	if isActive {
		dur := now.Sub(*reading.ActiveSince).Seconds()
		reading.ActiveDuration = dur

		if dur >= 5.0 {
			reading.LatchedStatus = "CRITICAL"
			reading.LatchedUntil = now.Add(20 * time.Second)
			reading.LatchedValue = 1.0
			currentVal = 1.0
		} else if dur >= 3.0 {
			if reading.LatchedStatus != "CRITICAL" {
				reading.LatchedStatus = "WARNING"
			}
			reading.LatchedUntil = now.Add(20 * time.Second)
			reading.LatchedValue = 1.0
			currentVal = 1.0
		} else {
			reading.LatchedStatus = "NORMAL"
			currentVal = 0.0
		}
	} else {
		// Sensor fisik saat ini diam, cek apakah masih dalam masa hold-time 20 detik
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

	status := "NORMAL"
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

		// Jika sensor event (Asap, Kebocoran Air) terdeteksi, aktifkan hold-time 20 detik
		if sensorName == "Deteksi Asap" || sensorName == "Kebocoran Air" {
			latchedUntil = t.Add(20 * time.Second)
			latchedValue = 1.0
			if sensorName == "Deteksi Asap" {
				latchedStatus = "EMERGENCY"
			} else {
				latchedStatus = "CRITICAL"
			}
		}
	} else {
		// val == 0: Jika masih dalam masa hold-time 20 detik, pertahankan status aktif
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

		deviceOnline := s.IsDeviceOnline(now)

		// Cek apakah ada data real-time di Live Cache (RAM)
		if sensor.SensorType == "VIBRATION" {
			v, stat := s.EvaluateDurationSensor(sensor.SensorName, now)
			currentVal = v
			durationStatus = stat
			if live, exists := s.GetLiveReading(sensor.SensorName); exists {
				lastUpdate = live.UpdatedAt
				hasData = true
			} else if deviceOnline {
				// SW-420 terpasang fisik di Pin 1 ESP32 dan berstatus standby saat perangkat aktif
				lastUpdate = s.lastDeviceHeartbeat
				hasData = true
			}
		} else if sensor.SensorType == "MOTION" {
			v, stat := s.EvaluateDurationSensor(sensor.SensorName, now)
			currentVal = v
			durationStatus = stat
			if live, exists := s.GetLiveReading(sensor.SensorName); exists {
				lastUpdate = live.UpdatedAt
				hasData = true
			}
		} else if live, exists := s.GetLiveReading(sensor.SensorName); exists {
			currentVal = live.Value
			lastUpdate = live.UpdatedAt
			hasData = true

			// Evaluasi hold-time 20 detik untuk sensor event (Asap, Kebocoran Air, dll.)
			if now.Before(live.LatchedUntil) && live.LatchedStatus != "" {
				currentVal = live.LatchedValue
				if currentVal == 0 {
					currentVal = 1.0
				}
				durationStatus = live.LatchedStatus
			}
		} else {
			// Fallback: Ambil telemetry terbaru dari database jika belum ada data di RAM
			telemetry, _ := s.sensorRepo.GetLatestTelemetry(sensorIDStr)
			if telemetry != nil {
				currentVal = telemetry.SensorValue
				lastUpdate = telemetry.RecordedAt
				hasData = true
			}
		}

		// Evaluasi apakah sensor offline:
		// Sensor berstatus OFFLINE jika:
		// 1. Perangkat IoT mati / tidak online (!deviceOnline)
		// 2. Sensor belum pernah mengirim data telemetri (!hasData, misalnya alat belum terhubung fisik)
		// 3. Data terakhir sensor sudah lebih dari 5 menit yang lalu (timeout)
		isOffline := false
		if !deviceOnline || !hasData || now.Sub(lastUpdate) > 5*time.Minute {
			isOffline = true
		}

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
			switch sensor.SensorType {
			case "TEMPERATURE":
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
			case "HUMIDITY":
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
			case "VIBRATION", "MOTION":
				if durationStatus != "" {
					status = durationStatus
				}
			default:
				// Sensor boolean murni langsung (Pintu, Asap, Kebocoran Air: 0 = Normal, 1 = Bahaya)
				if durationStatus != "" {
					status = durationStatus
				} else {
					for _, config := range configs {
						if currentVal > config.MaxThreshold {
							if severityRank[config.SeverityLevel] > severityRank[status] {
								status = config.SeverityLevel
							}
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

// Ambil riwayat telemetri sensor
func (s *SensorService) GetSensorHistory(sensorID string, limit int) ([]model.SensorTelemetry, error) {
	return s.sensorRepo.GetTelemetryHistory(sensorID, limit)
}

// Ambil daftar alarm
func (s *SensorService) GetAlarms(status string, limit int) ([]model.Alarm, error) {
	alarms, err := s.sensorRepo.GetAlarms(status, limit)
	if err != nil {
		return nil, err
	}

	// Format pesan sistem telemetri alami jika belum tersimpan di database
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

