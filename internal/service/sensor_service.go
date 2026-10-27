package service

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"
	"server-room-auth/pkg/utils"

	"github.com/google/uuid"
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
	switch sensorName {
	case "Deteksi Gerakan":
		windowTimeout = 6 * time.Second
	case "Pintu Ruang Server":
		windowTimeout = 10 * time.Second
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

	// Evaluasi ambang batas
	if sensorName == "Pintu Ruang Server" {
		if dur >= 300.0 {
			reading.LatchedStatus = "Peringatan"
		} else {
			reading.LatchedStatus = "Normal"
		}
	} else if sensorName == "Deteksi Getaran" {
		// Normal < 5s, Kritis >= 5s
		if dur >= 5.0 {
			reading.LatchedStatus = "Kritis"
		} else {
			reading.LatchedStatus = "Normal"
		}
	} else {
		// Gerakan: Kritis saat terdeteksi
		reading.LatchedStatus = "Kritis"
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

	if sensorName == "Pintu Ruang Server" {
		if dur >= 300.0 {
			reading.LatchedStatus = "Peringatan"
		} else {
			reading.LatchedStatus = "Normal"
		}
	} else if sensorName == "Deteksi Getaran" {
		if dur >= 5.0 {
			reading.LatchedStatus = "Kritis"
		} else {
			reading.LatchedStatus = "Normal"
		}
	} else {
		reading.LatchedStatus = "Kritis"
	}
	// Tetap bernilai 1.0 selama masa hold-time 20 detik jika selain Normal
	if reading.LatchedStatus != "Normal" {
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
		return 0.0, "Normal"
	}

	reading, exists := s.liveData[sensorName]
	if !exists {
		return 0.0, "Normal"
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

		if sensorName == "Pintu Ruang Server" {
			// Threshold Pintu: Terbuka >= 5 Menit (300s) = Peringatan, < 5 Menit = Normal
			if dur >= 300.0 {
				reading.LatchedStatus = "Peringatan"
				reading.LatchedUntil = now.Add(20 * time.Second)
				reading.LatchedValue = 1.0
				currentVal = 1.0
			} else {
				reading.LatchedStatus = "Normal"
				currentVal = 1.0 // Pintu terbuka tapi belum lewat ambang 5 menit
			}
		} else if sensorName == "Deteksi Getaran" {
			// Threshold Getaran: Terdeteksi >= 5 Detik = Kritis, < 5 Detik = Normal
			if dur >= 5.0 {
				reading.LatchedStatus = "Kritis"
				reading.LatchedUntil = now.Add(20 * time.Second)
				reading.LatchedValue = 1.0
				currentVal = 1.0
			} else {
				reading.LatchedStatus = "Normal"
				currentVal = 0.0 // Noise getaran di bawah 5s dianggap Normal / Tidak Terdeteksi
			}
		} else {
			// Threshold Gerakan: Normal: Tidak terdeteksi, Kritis: Terdeteksi
			reading.LatchedStatus = "Kritis"
			reading.LatchedUntil = now.Add(20 * time.Second)
			reading.LatchedValue = 1.0
			currentVal = 1.0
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

	status := "Normal"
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
		if sensorName == "Deteksi Asap" || sensorName == "Deteksi Kebocoran Air" {
			latchedUntil = t.Add(20 * time.Second)
			latchedValue = 1.0
			latchedStatus = "Kritis"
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
	SensorID     string   `json:"sensor_id"`
	SensorName   string   `json:"sensor_name"`
	Unit         string   `json:"unit"`
	CurrentValue *float64 `json:"current_value"`
	Status       string   `json:"status"` // Normal, Peringatan, Kritis, Offline
	MinThreshold float64  `json:"min_threshold"`
	MaxThreshold float64  `json:"max_threshold"`
}

func (s *SensorService) GetDashboardData() ([]DashboardSensorResponse, error) {
	// 1. Ambil semua sensor
	sensors, err := s.sensorRepo.GetAllSensorsWithConfig()
	if err != nil {
		return nil, err
	}

	var response []DashboardSensorResponse

	severityRank := map[string]int{
		"Offline":    -1,
		"Normal":     0,
		"Peringatan": 1,
		"Kritis":     2,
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
		if sensor.SensorType == "Getaran" {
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
		} else if sensor.SensorType == "Gerakan" {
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

		status := "Normal"
		if isOffline {
			status = "Offline"
		}

		// Ambil konfigurasi (threshold)
		configs, _ := s.sensorRepo.GetConfigurationsBySensorID(sensorIDStr)
		var activeMin, activeMax float64

		// 1. Tentukan acuan ambang batas normal untuk dashboard (prioritaskan level Normal)
		for _, config := range configs {
			if config.SeverityLevel == "Normal" {
				activeMin = config.MinThreshold
				activeMax = config.MaxThreshold
				break
			} else if config.SeverityLevel == "Peringatan" && activeMin == 0 && activeMax == 0 {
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
			case "Suhu":
				// Sesuai UI:
				// Normal: 0 - 26 °C
				// Peringatan: 27 - 29 °C
				// Kritis: 30 - 100 °C
				if currentVal >= 30.0 {
					status = "Kritis"
				} else if currentVal > 26.0 {
					status = "Peringatan"
				} else {
					status = "Normal"
				}
			case "Kelembapan":
				// Sesuai UI:
				// Kritis bawah: <= 29 %RH
				// Peringatan bawah: 30 - 39 %RH
				// Normal: 40 - 60 %RH
				// Peringatan atas: 61 - 70 %RH
				// Kritis atas: >= 71 %RH
				if currentVal <= 29.0 || currentVal >= 71.0 {
					status = "Kritis"
				} else if (currentVal >= 30.0 && currentVal < 40.0) || (currentVal > 60.0 && currentVal <= 70.0) {
					status = "Peringatan"
				} else {
					status = "Normal"
				}
			case "Getaran", "Gerakan", "Pintu":
				if durationStatus != "" {
					status = durationStatus
				}
			default:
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

		// 3. Susun ke dalam format respons (jika offline, current_value bernilai null)
		var currentValPtr *float64
		if !isOffline {
			valCopy := currentVal
			currentValPtr = &valCopy
		}

		card := DashboardSensorResponse{
			SensorID:     sensorIDStr,
			SensorName:   sensor.SensorName,
			Unit:         sensor.Unit,
			CurrentValue: currentValPtr,
			Status:       status,
			MinThreshold: activeMin,
			MaxThreshold: activeMax,
		}
		response = append(response, card)
	}

	// Sort berdasarkan urutan standar sensorOrderMap
	sort.Slice(response, func(i, j int) bool {
		orderI := sensorOrderMap[response[i].SensorName]
		orderJ := sensorOrderMap[response[j].SensorName]
		if orderI == 0 {
			orderI = 99
		}
		if orderJ == 0 {
			orderJ = 99
		}
		return orderI < orderJ
	})

	return response, nil
}

// DTO Riwayat Sensor (Detail Status Perangkat -> Tab Riwayat)
type SensorHistoryHeader struct {
	SensorID   string `json:"sensor_id"`
	SensorCode string `json:"sensor_code"`
	SensorName string `json:"sensor_name"`
	Unit       string `json:"unit"`
	Status     string `json:"status"`
}

type SensorHistoryItem struct {
	ID          string    `json:"id"`
	SensorValue *float64  `json:"sensor_value"`
	Status      string    `json:"status"`
	Kondisi     *string   `json:"kondisi"`
	Keterangan  string    `json:"keterangan"`
	RecordedAt  time.Time `json:"recorded_at"`
}

type SensorHistoryPagination struct {
	CurrentPage int   `json:"current_page"`
	Limit       int   `json:"limit"`
	TotalRows   int64 `json:"total_rows"`
	TotalPages  int   `json:"total_pages"`
}

type SensorHistoryResponse struct {
	Sensor     SensorHistoryHeader     `json:"sensor"`
	Pagination SensorHistoryPagination `json:"pagination"`
	Total      int64                   `json:"total"`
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

// Ambil riwayat telemetri sensor (versi lama untuk backward compatibility)
func (s *SensorService) GetSensorHistory(sensorID string, limit int) ([]model.SensorTelemetry, error) {
	return s.sensorRepo.GetTelemetryHistory(sensorID, limit)
}

// Ambil riwayat telemetri sensor terstruktur (pagination, date-range, evaluasi kondisi, tanpa pemborosan JSON)
func (s *SensorService) GetSensorHistoryData(sensorIDQuery string, startDateStr, endDateStr string, page, limit int) (*SensorHistoryResponse, error) {
	// 1. Tentukan target sensor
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

	// Default ke Suhu Ruang Server jika tidak ada parameter sensor_id yang spesifik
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

	if targetSensor == nil {
		return &SensorHistoryResponse{
			Sensor:     SensorHistoryHeader{SensorID: "-", SensorCode: "-", SensorName: "-", Unit: "-", Status: "Offline"},
			Pagination: SensorHistoryPagination{CurrentPage: page, Limit: limit, TotalRows: 0, TotalPages: 0},
			Data:       []SensorHistoryItem{},
		}, nil
	}

	// 2. Parse rentang tanggal (jika disediakan oleh date picker frontend)
	var startDate, endDate *time.Time
	if startDateStr != "" {
		if t, err := time.Parse("2006-01-02", startDateStr); err == nil {
			startDate = &t
		} else if t, err := time.Parse(time.RFC3339, startDateStr); err == nil {
			startDate = &t
		}
	}
	if endDateStr != "" {
		if t, err := time.Parse("2006-01-02", endDateStr); err == nil {
			endOfDay := t.Add(23*time.Hour + 59*time.Minute + 59*time.Second)
			endDate = &endOfDay
		} else if t, err := time.Parse(time.RFC3339, endDateStr); err == nil {
			endDate = &t
		}
	}

	// 3. Query telemetri dengan pagination
	telemetries, totalRows, err := s.sensorRepo.GetTelemetryHistoryPaged(targetSensor.ID.String(), startDate, endDate, page, limit)
	if err != nil {
		return nil, err
	}

	// 4. Hitung pagination
	if page < 1 {
		page = 1
	}
	if limit <= 0 {
		limit = 8
	}
	totalPages := 0
	if totalRows > 0 {
		totalPages = int(math.Ceil(float64(totalRows) / float64(limit)))
	}

	// 5. Cek status online sensor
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

	sensorStatus := "Offline"
	if isOnline {
		sensorStatus = "Online"
	}

	sensorCode := SensorCodeMap[targetSensor.SensorName]
	if sensorCode == "" {
		sensorCode = "-"
	}

	// 6. Ambil referensi alarm untuk setiap telemetry (jika ada) untuk menentukan level kondisi akurat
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

	// 7. Mapping item riwayat dengan evaluasi status kondisi
	var items []SensorHistoryItem
	for _, tel := range telemetries {
		val := tel.SensorValue
		kondisi := "Normal"
		status := "Online"

		if alarmLevel, exists := alarmMap[tel.ID]; exists && alarmLevel != "" {
			if alarmLevel == "Offline" {
				status = "Offline"
				kondisi = "-"
			} else {
				kondisi = alarmLevel
			}
		} else {
			switch targetSensor.SensorType {
			case "Suhu":
				if val >= 30.0 {
					kondisi = "Kritis"
				} else if val > 26.0 {
					kondisi = "Peringatan"
				} else {
					kondisi = "Normal"
				}
			case "Kelembapan":
				if val <= 29.0 || val >= 71.0 {
					kondisi = "Kritis"
				} else if (val >= 30.0 && val < 40.0) || (val > 60.0 && val <= 70.0) {
					kondisi = "Peringatan"
				} else {
					kondisi = "Normal"
				}
			case "Asap", "Kebocoran Air":
				if val > 0 {
					kondisi = "Kritis"
				} else {
					kondisi = "Normal"
				}
			case "Pintu":
				if val >= 5.0 {
					kondisi = "Peringatan"
				} else {
					kondisi = "Normal"
				}
			case "Getaran":
				if val >= 5.0 {
					kondisi = "Kritis"
				} else {
					kondisi = "Normal"
				}
			case "Gerakan":
				if val > 0 {
					kondisi = "Kritis"
				} else {
					kondisi = "Normal"
				}
			default:
				if val > 0 {
					kondisi = "Peringatan"
				} else {
					kondisi = "Normal"
				}
			}
		}

		keterangan := utils.GetNormalTelemetryMessage(targetSensor.SensorName, false)
		if msg, ok := alarmMsgMap[tel.ID]; ok && msg != "" {
			keterangan = msg
		} else if status == "Offline" {
			keterangan = utils.GetDeviceStatusTelemetryMessage(targetSensor.SensorName, "Offline", false)
		} else if kondisi != "Normal" && kondisi != "-" {
			keterangan = utils.GenerateTelemetryMessage(targetSensor.SensorName, targetSensor.SensorType, val, 0)
		}

		var valPtr *float64
		var kondisiPtr *string

		if status == "Offline" {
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
			Kondisi:     kondisiPtr,
			Keterangan:  keterangan,
			RecordedAt:  tel.RecordedAt,
		})
	}

	return &SensorHistoryResponse{
		Sensor: SensorHistoryHeader{
			SensorID:   targetSensor.ID.String(),
			SensorCode: sensorCode,
			SensorName: targetSensor.SensorName,
			Unit:       targetSensor.Unit,
			Status:     sensorStatus,
		},
		Pagination: SensorHistoryPagination{
			CurrentPage: page,
			Limit:       limit,
			TotalRows:   totalRows,
			TotalPages:  totalPages,
		},
		Total: totalRows,
		Data:  items,
	}, nil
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

// DTO untuk Manajemen Sensor
type SensorThresholdItem struct {
	Level string `json:"level"`
	Label string `json:"label"`
}

type SensorManagementItem struct {
	SensorID      string                `json:"sensor_id"`
	SensorCode    string                `json:"sensor_code"`
	SensorName    string                `json:"sensor_name"`
	Unit          string                `json:"unit"`
	CurrentValue  *float64              `json:"current_value"`
	Status        string                `json:"status"`
	ThresholdList []SensorThresholdItem `json:"threshold_list"`
	sensorType    string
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

func formatSensorThreshold(sensorName string) []SensorThresholdItem {
	switch sensorName {
	case "Suhu Ruang Server", "Suhu Rak Server":
		return []SensorThresholdItem{
			{Level: "Normal", Label: "Normal: ≥ 0 °C"},
			{Level: "Peringatan", Label: "Peringatan: ≥ 27 °C"},
			{Level: "Kritis", Label: "Kritis: ≥ 30 °C"},
		}

	case "Kelembapan Ruang Server", "Kelembapan Rak Server":
		return []SensorThresholdItem{
			{Level: "Normal", Label: "Normal: ≥ 40 %"},
			{Level: "Peringatan", Label: "Peringatan: ≥ 30 % & ≥ 61 %"},
			{Level: "Kritis", Label: "Kritis: ≤ 29 & ≥ 71 %"},
		}

	case "Deteksi Asap":
		return []SensorThresholdItem{
			{Level: "Normal", Label: "Normal: Tidak Terdeteksi"},
			{Level: "Kritis", Label: "Kritis: Terdeteksi"},
		}

	case "Pintu Ruang Server":
		return []SensorThresholdItem{
			{Level: "Normal", Label: "Normal: Tertutup"},
			{Level: "Peringatan", Label: "Peringatan: Terbuka ≥ 5 Menit"},
		}

	case "Deteksi Getaran":
		return []SensorThresholdItem{
			{Level: "Normal", Label: "Normal: Tidak terdeteksi"},
			{Level: "Kritis", Label: "Kritis: Terdeteksi ≥ 5 detik"},
		}

	case "Deteksi Kebocoran Air":
		return []SensorThresholdItem{
			{Level: "Normal", Label: "Normal: Tidak Terdeteksi"},
			{Level: "Kritis", Label: "Kritis: Terdeteksi"},
		}

	case "Deteksi Gerakan":
		return []SensorThresholdItem{
			{Level: "Normal", Label: "Normal: Tidak terdeteksi"},
			{Level: "Kritis", Label: "Kritis: Terdeteksi"},
		}

	default:
		return []SensorThresholdItem{}
	}
}

func formatKondisi(_, sensorType string, val float64, isOffline bool) string {
	if isOffline {
		return "-"
	}

	switch sensorType {
	case "Suhu":
		return fmt.Sprintf("%.1f °C", val)
	case "Kelembapan":
		return fmt.Sprintf("%.1f %%", val)
	case "Pintu":
		if val > 0 {
			return "Terbuka"
		}
		return "Tertutup"
	default:
		// Alert / boolean sensors: Asap, Getaran, Kebocoran Air, Gerakan
		if val > 0 {
			return "Terdeteksi"
		}
		return "Tidak Terdeteksi"
	}
}

// Ambil data tabel Manajemen Sensor (lengkap dengan 9 sensor dan threshold terstandarisasi)
func (s *SensorService) GetSensorManagementData(search, sensorTypeFilter, statusFilter string) (*SensorManagementResponse, error) {
	sensors, err := s.sensorRepo.GetAllSensorsWithConfig()
	if err != nil {
		return nil, err
	}

	now := time.Now()
	deviceOnline := s.IsDeviceOnline(now)

	var allItems []SensorManagementItem
	onlineCount := 0
	offlineCount := 0

	for _, sensor := range sensors {
		sensorIDStr := sensor.ID.String()
		currentVal := 0.0
		lastUpdate := sensor.UpdatedAt
		hasData := false
		durationStatus := ""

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
			}
		} else if sensor.SensorType == "Gerakan" {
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

		status := "Normal"
		if isOffline {
			status = "Offline"
			offlineCount++
		} else {
			onlineCount++
			switch sensor.SensorType {
			case "Suhu":
				if currentVal >= 30.0 {
					status = "Kritis"
				} else if currentVal > 26.0 {
					status = "Peringatan"
				} else {
					status = "Normal"
				}
			case "Kelembapan":
				if currentVal <= 29.0 || currentVal >= 71.0 {
					status = "Kritis"
				} else if (currentVal >= 30.0 && currentVal < 40.0) || (currentVal > 60.0 && currentVal <= 70.0) {
					status = "Peringatan"
				} else {
					status = "Normal"
				}
			case "Getaran", "Gerakan":
				if durationStatus != "" {
					status = durationStatus
				}
			case "Pintu":
				if durationStatus != "" {
					status = durationStatus
				} else if currentVal > 0 {
					status = "Peringatan"
				} else {
					status = "Normal"
				}
			case "Asap", "Kebocoran Air":
				if currentVal > 0 {
					status = "Kritis"
				} else {
					status = "Normal"
				}
			default:
				if durationStatus != "" {
					status = durationStatus
				} else {
					configs, _ := s.sensorRepo.GetConfigurationsBySensorID(sensorIDStr)
					for _, config := range configs {
						if currentVal > config.MaxThreshold {
							status = config.SeverityLevel
						}
					}
				}
			}
		}

		shortCode := SensorCodeMap[sensor.SensorName]
		if shortCode == "" {
			shortCode = "-"
		}

		thresholdList := formatSensorThreshold(sensor.SensorName)

		var currentValPtr *float64
		if !isOffline {
			valCopy := currentVal
			currentValPtr = &valCopy
		}

		item := SensorManagementItem{
			SensorID:      sensorIDStr,
			SensorCode:    shortCode,
			SensorName:    sensor.SensorName,
			Unit:          sensor.Unit,
			CurrentValue:  currentValPtr,
			Status:        status,
			ThresholdList: thresholdList,
			sensorType:    sensor.SensorType,
		}

		allItems = append(allItems, item)
	}

	// Filter pencarian dan dropdown
	search = strings.ToLower(strings.TrimSpace(search))
	sensorTypeFilter = strings.ToUpper(strings.TrimSpace(sensorTypeFilter))
	statusFilter = strings.ToUpper(strings.TrimSpace(statusFilter))

	var filtered []SensorManagementItem
	for _, item := range allItems {
		if sensorTypeFilter != "" && sensorTypeFilter != "ALL" && sensorTypeFilter != "SEMUA" {
			matchType := strings.EqualFold(item.sensorType, sensorTypeFilter)
			if (sensorTypeFilter == "TEMP" || sensorTypeFilter == "TEMPERATURE") && item.sensorType == "Suhu" {
				matchType = true
			}
			if (sensorTypeFilter == "HUM" || sensorTypeFilter == "HUMIDITY") && item.sensorType == "Kelembapan" {
				matchType = true
			}
			if sensorTypeFilter == "SMOKE" && item.sensorType == "Asap" {
				matchType = true
			}
			if sensorTypeFilter == "DOOR" && item.sensorType == "Pintu" {
				matchType = true
			}
			if (sensorTypeFilter == "VIB" || sensorTypeFilter == "VIBRATION") && item.sensorType == "Getaran" {
				matchType = true
			}
			if (sensorTypeFilter == "WATER" || sensorTypeFilter == "WATER_LEAK") && item.sensorType == "Kebocoran Air" {
				matchType = true
			}
			if (sensorTypeFilter == "MOTION") && item.sensorType == "Gerakan" {
				matchType = true
			}
			if !matchType {
				continue
			}
		}

		if statusFilter != "" && statusFilter != "ALL" && statusFilter != "SEMUA" {
			if strings.EqualFold(statusFilter, "ONLINE") && strings.EqualFold(item.Status, "OFFLINE") {
				continue
			}
			if strings.EqualFold(statusFilter, "OFFLINE") && !strings.EqualFold(item.Status, "OFFLINE") {
				continue
			}
			if !strings.EqualFold(statusFilter, "ONLINE") && !strings.EqualFold(statusFilter, "OFFLINE") {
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

	// Sort berdasarkan urutan standar sensorOrderMap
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

