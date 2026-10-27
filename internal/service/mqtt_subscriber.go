package service

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"server-room-auth/internal/config"
	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"
	"server-room-auth/pkg/telegram"
	"server-room-auth/pkg/utils"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/google/uuid"
)

type MQTTSubscriber struct {
	sensorRepo      *repository.SensorRepository
	sensorService   *SensorService
	client          mqtt.Client
	stateMu         sync.Mutex
	lastSavedTime   map[uuid.UUID]time.Time
	sensorStatus    map[uuid.UUID]string // Level aktif: "Normal", "Peringatan", "Kritis"
	saveInterval    time.Duration        // Waktu Time View rutin kondisi Normal (default: 4 Jam)
	anomalyInterval time.Duration        // Waktu simpan ulang kondisi Anomali berlanjut (default: 1 Menit)
	lastMotionState string
}

func NewMQTTSubscriber(sensorRepo *repository.SensorRepository, sensorService *SensorService) *MQTTSubscriber {
	// Interval default sesuai instruksi: tiap 4 jam untuk Time View snapshot normal (6x4 sehari)
	interval := 4 * time.Hour
	if customMin := os.Getenv("TELEMETRY_INTERVAL_MINUTES"); customMin != "" {
		if m, err := strconv.Atoi(customMin); err == nil && m > 0 {
			interval = time.Duration(m) * time.Minute
		}
	} else if customHours := os.Getenv("TELEMETRY_INTERVAL_HOURS"); customHours != "" {
		if h, err := strconv.Atoi(customHours); err == nil && h > 0 {
			interval = time.Duration(h) * time.Hour
		}
	}

	// Interval pengulangan pencatatan anomali berkelanjutan (default: 1 menit)
	anomalyInterval := 1 * time.Minute
	if customAnomalySec := os.Getenv("TELEMETRY_ANOMALY_INTERVAL_SECONDS"); customAnomalySec != "" {
		if s, err := strconv.Atoi(customAnomalySec); err == nil && s > 0 {
			anomalyInterval = time.Duration(s) * time.Second
		}
	}

	return &MQTTSubscriber{
		sensorRepo:      sensorRepo,
		sensorService:   sensorService,
		lastSavedTime:   make(map[uuid.UUID]time.Time),
		sensorStatus:    make(map[uuid.UUID]string),
		saveInterval:    interval,
		anomalyInterval: anomalyInterval,
		lastMotionState: "STANDBY",
	}
}

// Payload telemetri ESP32
type SHTData struct {
	Temp *float64 `json:"temp"`
	Hum  *float64 `json:"hum"`
}

type TelemetryPayload struct {
	RuangServer SHTData     `json:"RuangServer"`
	RakServer   SHTData     `json:"RakServer"`
	Front       SHTData     `json:"front"`
	Rear        SHTData     `json:"rear"`
	Motion      string      `json:"motion"`
	Vibration   interface{} `json:"vibration"`
	Vib         interface{} `json:"vib"`
	Water       interface{} `json:"water"`
	WaterLeak   interface{} `json:"water_leak"`
	Door        interface{} `json:"door"`
	Smoke       interface{} `json:"smoke"`
	Link        string      `json:"link"`
	IP          string      `json:"ip"`
}

// Parse nilai sensor biner/durasi (kebocoran air, asap, pintu, getaran, gerakan)
func parseBinarySensorValue(v interface{}) (float64, bool) {
	if v == nil {
		return 0, false
	}
	switch val := v.(type) {
	case float64:
		return val, true
	case int:
		return float64(val), true
	case bool:
		if val {
			return 1.0, true
		}
		return 0.0, true
	case string:
		s := strings.TrimSpace(strings.ToUpper(val))
		if strings.Contains(s, "LEAK") || s == "TERDETEKSI" || s == "WET" || s == "1" || s == "BASAH" || s == "DANGER" || s == "ALARM" ||
			s == "SMOKE" || s == "FIRE" || s == "OPEN" || s == "TERBUKA" || strings.Contains(s, "MOTION") || strings.Contains(s, "VIBRAT") {
			return 1.0, true
		}
		if s == "AMAN" || s == "STANDBY" || s == "NORMAL" || s == "0" || s == "DRY" || s == "KERING" || s == "OK" || s == "TIDAK ADA" ||
			s == "CLOSE" || s == "CLOSED" || s == "TERTUTUP" {
			return 0.0, true
		}
		if parsed, err := strconv.ParseFloat(s, 64); err == nil {
			return parsed, true
		}
		return 0.0, true
	default:
		return 0, false
	}
}

// Alias untuk kompatibilitas fungsi parseWaterLeakValue
func parseWaterLeakValue(v interface{}) (float64, bool) {
	return parseBinarySensorValue(v)
}

// Payload alert ESP32
type AlertPayload struct {
	Alert     string `json:"alert"`
	SensorPin int    `json:"sensor_pin"`
	Severity  string `json:"severity"`
	Device    string `json:"device"`
	Event     string `json:"event"`
}

func (s *MQTTSubscriber) Start() {
	cfg := config.AppConfig

	opts := mqtt.NewClientOptions()
	opts.AddBroker(cfg.MQTTBroker)
	clientID := fmt.Sprintf("%s-%d", cfg.MQTTClientID, time.Now().Unix())
	opts.SetClientID(clientID)
	opts.SetAutoReconnect(true)
	opts.SetMaxReconnectInterval(10 * time.Second)
	opts.SetKeepAlive(60 * time.Second)
	opts.SetPingTimeout(10 * time.Second)
	opts.SetConnectTimeout(10 * time.Second)

	opts.OnConnect = func(c mqtt.Client) {
		log.Printf("[MQTT] Berhasil terhubung ke Broker: %s", cfg.MQTTBroker)
		log.Printf("[MQTT] Mekanisme Time View aktif: Interval pencatatan histori telemetri normal diatur per %v (jadwal 6x4)", s.saveInterval)

		// Subscribe ke topic telemetri rutin
		if token := c.Subscribe(cfg.MQTTTopicTelemetry, 0, s.handleTelemetry); token.Wait() && token.Error() != nil {
			log.Printf("[MQTT] Gagal subscribe ke %s: %v", cfg.MQTTTopicTelemetry, token.Error())
		} else {
			log.Printf("[MQTT] Berlangganan (Subscribed) ke: %s", cfg.MQTTTopicTelemetry)
		}

		// Subscribe ke topic alerts
		if token := c.Subscribe(cfg.MQTTTopicAlert, 0, s.handleAlert); token.Wait() && token.Error() != nil {
			log.Printf("[MQTT] Gagal subscribe ke %s: %v", cfg.MQTTTopicAlert, token.Error())
		} else {
			log.Printf("[MQTT] Berlangganan (Subscribed) ke: %s", cfg.MQTTTopicAlert)
		}
	}

	opts.OnConnectionLost = func(c mqtt.Client, err error) {
		log.Printf("[MQTT] Koneksi terputus: %v. Mencoba rekoneksi otomatis...", err)
	}

	s.client = mqtt.NewClient(opts)
	go func() {
		if token := s.client.Connect(); token.Wait() && token.Error() != nil {
			log.Printf("[MQTT] Peringatan: Gagal koneksi awal ke broker (%v). Auto-reconnect berjalan.", token.Error())
		}
	}()
}

// Handler telemetri rutin
func (s *MQTTSubscriber) handleTelemetry(client mqtt.Client, msg mqtt.Message) {
	var payload TelemetryPayload
	if err := json.Unmarshal(msg.Payload(), &payload); err != nil {
		log.Printf("[MQTT ERROR] Gagal parse JSON telemetri: %v | Raw: %s", err, string(msg.Payload()))
		return
	}

	now := time.Now()
	if s.sensorService != nil {
		s.sensorService.RecordDeviceHeartbeat(now)
	}

	// Ekstrak data SHT 1 (Suhu & Kelembapan Ruang Server)
	sht1 := payload.RuangServer
	if sht1.Temp == nil && sht1.Hum == nil {
		sht1 = payload.Front
	}

	// Ekstrak data SHT 2 (Suhu & Kelembapan Rak Server)
	sht2 := payload.RakServer
	if sht2.Temp == nil && sht2.Hum == nil {
		sht2 = payload.Rear
	}

	// 0. Update In-Memory Live Cache & Proses Telemetri SHT (Suhu & Kelembapan)
	if s.sensorService != nil {
		if sht1.Temp != nil {
			s.sensorService.UpdateLiveReading("Suhu Ruang Server", *sht1.Temp, now)
		}
		if sht2.Temp != nil {
			s.sensorService.UpdateLiveReading("Suhu Rak Server", *sht2.Temp, now)
		}
		if sht1.Hum != nil {
			s.sensorService.UpdateLiveReading("Kelembapan Ruang Server", *sht1.Hum, now)
		}
		if sht2.Hum != nil {
			s.sensorService.UpdateLiveReading("Kelembapan Rak Server", *sht2.Hum, now)
		}
	}

	if sht1.Temp != nil {
		s.processSensorReading("Suhu Ruang Server", *sht1.Temp, 0, now)
	}
	if sht2.Temp != nil {
		s.processSensorReading("Suhu Rak Server", *sht2.Temp, 0, now)
	}
	if sht1.Hum != nil {
		s.processSensorReading("Kelembapan Ruang Server", *sht1.Hum, 0, now)
	}
	if sht2.Hum != nil {
		s.processSensorReading("Kelembapan Rak Server", *sht2.Hum, 0, now)
	}

	// 1. Deteksi Gerakan (PIR Bosch)
	motionStr := strings.TrimSpace(strings.ToUpper(payload.Motion))
	s.stateMu.Lock()
	if motionStr != "STANDBY" && motionStr != "" {
		s.lastMotionState = motionStr
	} else {
		s.lastMotionState = "STANDBY"
	}
	s.stateMu.Unlock()

	if motionStr == "MOTION_ACTIVE" || motionStr == "MOTION_DETECTED" || motionStr == "1" || strings.Contains(motionStr, "MOTION") {
		if s.sensorService != nil {
			s.sensorService.TriggerDetection("Deteksi Gerakan", now)
			dur := s.sensorService.GetActiveDuration("Deteksi Gerakan", now)
			s.processSensorReading("Deteksi Gerakan", 1.0, dur, now)
		}
	} else if motionStr == "STANDBY" || motionStr == "0" || motionStr == "NORMAL" || motionStr == "" {
		if s.sensorService != nil {
			s.sensorService.EndDetection("Deteksi Gerakan", now)
			s.processSensorReading("Deteksi Gerakan", 0.0, 0, now)
		}
	}

	// 2. Deteksi Getaran (SW-420)
	vibVal := payload.Vibration
	if vibVal == nil {
		vibVal = payload.Vib
	}
	if v, ok := parseBinarySensorValue(vibVal); ok {
		if v >= 1.0 {
			if s.sensorService != nil {
				s.sensorService.TriggerDetection("Deteksi Getaran", now)
				dur := s.sensorService.GetActiveDuration("Deteksi Getaran", now)
				s.processSensorReading("Deteksi Getaran", 1.0, dur, now)
			}
		} else {
			if s.sensorService != nil {
				s.sensorService.EndDetection("Deteksi Getaran", now)
				s.processSensorReading("Deteksi Getaran", 0.0, 0, now)
			}
		}
	}

	// 3. Pintu Ruang Server
	if payload.Door != nil {
		if v, ok := parseBinarySensorValue(payload.Door); ok {
			if v >= 1.0 {
				if s.sensorService != nil {
					s.sensorService.TriggerDetection("Pintu Ruang Server", now)
					dur := s.sensorService.GetActiveDuration("Pintu Ruang Server", now)
					s.processSensorReading("Pintu Ruang Server", 1.0, dur, now)
				}
			} else {
				if s.sensorService != nil {
					s.sensorService.EndDetection("Pintu Ruang Server", now)
					s.processSensorReading("Pintu Ruang Server", 0.0, 0, now)
				}
			}
		}
	}

	// 4. Deteksi Kebocoran Air
	waterVal := payload.WaterLeak
	if waterVal == nil {
		waterVal = payload.Water
	}
	if v, ok := parseBinarySensorValue(waterVal); ok {
		if s.sensorService != nil {
			s.sensorService.UpdateLiveReading("Deteksi Kebocoran Air", v, now)
		}
		s.processSensorReading("Deteksi Kebocoran Air", v, 0, now)
	}

	// 5. Deteksi Asap
	if payload.Smoke != nil {
		if v, ok := parseBinarySensorValue(payload.Smoke); ok {
			if s.sensorService != nil {
				s.sensorService.UpdateLiveReading("Deteksi Asap", v, now)
			}
			s.processSensorReading("Deteksi Asap", v, 0, now)
		}
	}
}

// evaluateSensorStatus mengevaluasi nilai dan durasi sensor terhadap ambang batas standar
func (s *MQTTSubscriber) evaluateSensorStatus(sensor *model.Sensor, val float64, dur float64) (string, float64, float64) {
	switch sensor.SensorType {
	case "Suhu":
		// Sesuai UI & Dokumen:
		// Normal: <= 26 °C
		// Peringatan: 27 - 29 °C
		// Kritis: >= 30 °C
		if val >= 30.0 {
			return "Kritis", 30.0, 100.0
		} else if val > 26.0 {
			return "Peringatan", 27.0, 29.0
		}
		return "Normal", 0.0, 26.0

	case "Kelembapan":
		// Sesuai UI & Dokumen:
		// Kritis: <= 29 %RH atau >= 71 %RH
		// Peringatan: 30 - 39 %RH atau 61 - 70 %RH
		// Normal: 40 - 60 %RH
		if val <= 29.0 {
			return "Kritis", 0.0, 29.0
		} else if val >= 71.0 {
			return "Kritis", 71.0, 100.0
		} else if val >= 30.0 && val < 40.0 {
			return "Peringatan", 30.0, 39.0
		} else if val > 60.0 && val <= 70.0 {
			return "Peringatan", 61.0, 70.0
		}
		return "Normal", 40.0, 60.0

	case "Asap":
		// Optical Smoke Detector:
		// Normal: 0 (Tidak ada asap)
		// Kritis: 1 (Asap Terdeteksi)
		if val >= 1.0 {
			return "Kritis", 1.0, 1.0
		}
		return "Normal", 0.0, 0.0

	case "Kebocoran Air":
		// Water Leak Sensor:
		// Normal: 0 (Kering)
		// Kritis: 1 (Air Terdeteksi)
		if val >= 1.0 {
			return "Kritis", 1.0, 1.0
		}
		return "Normal", 0.0, 0.0

	case "Pintu":
		// Reed Switch Pintu Ruang Server:
		// Normal: Tertutup atau Terbuka < 5 Menit (< 300s)
		// Peringatan: Terbuka >= 5 Menit (>= 300s)
		if val >= 1.0 {
			if dur >= 300.0 {
				return "Peringatan", 5.0, 100.0
			}
		}
		return "Normal", 0.0, 4.0

	case "Getaran":
		// Sensor SW-420 Getaran Rak Server:
		// Normal: Standby / getaran sesaat < 5 Detik
		// Kritis: Getaran berlanjut >= 5 Detik
		if val >= 1.0 {
			if dur >= 5.0 {
				return "Kritis", 5.0, 100.0
			}
		}
		return "Normal", 0.0, 4.0

	case "Gerakan":
		// PIR Bosch Deteksi Gerakan:
		// Normal: Standby / tidak terdeteksi (val = 0)
		// Kritis: Terdeteksi (val >= 1.0)
		if val >= 1.0 {
			return "Kritis", 1.0, 1.0
		}
		return "Normal", 0.0, 0.0

	default:
		return "Normal", 0.0, 100.0
	}
}

// getSensorUnit mengembalikan unit fisik sensor untuk pesan alert
func (s *MQTTSubscriber) getSensorUnit(sensor *model.Sensor) string {
	switch sensor.SensorType {
	case "Suhu":
		return "°C"
	case "Kelembapan":
		return "%"
	default:
		return ""
	}
}

// processSensorReading mengimplementasikan 4 Aturan Emas Penyimpanan Telemetri
func (s *MQTTSubscriber) processSensorReading(sensorName string, val float64, dur float64, now time.Time) {
	sensor, err := s.sensorRepo.GetSensorByName(sensorName)
	if err != nil || sensor == nil {
		return
	}

	currentStatus, minThresh, maxThresh := s.evaluateSensorStatus(sensor, val, dur)

	s.stateMu.Lock()
	prevStatus, statusExists := s.sensorStatus[sensor.ID]
	if !statusExists {
		prevStatus = "Normal"
		s.sensorStatus[sensor.ID] = "Normal"
	}

	lastSaved, hasSaved := s.lastSavedTime[sensor.ID]
	if !hasSaved {
		if latest, _ := s.sensorRepo.GetLatestTelemetry(sensor.ID.String()); latest != nil {
			lastSaved = latest.RecordedAt
			hasSaved = true
			s.lastSavedTime[sensor.ID] = lastSaved
		}
	}
	s.stateMu.Unlock()

	// ATURAN 1: Anomali Baru atau Pergantian Status (Normal -> Peringatan/Kritis, Peringatan -> Kritis, dll)
	if currentStatus != "Normal" && currentStatus != prevStatus {
		telemetry := model.SensorTelemetry{
			ID:          uuid.New(),
			SensorID:    sensor.ID,
			SensorValue: val,
			RecordedAt:  now,
		}
		_ = s.sensorRepo.SaveTelemetry(&telemetry)

		durInt := 0
		if sensor.SensorType == "Pintu" {
			durInt = int(dur / 60) // Durasi dalam satuan menit
		} else if sensor.SensorType == "Getaran" || sensor.SensorType == "Gerakan" {
			durInt = int(dur) // Durasi dalam satuan detik
		}

		alarm := model.Alarm{
			ID:                uuid.New(),
			SensorID:          sensor.ID,
			SensorTelemetryID: telemetry.ID,
			AlarmLevel:        currentStatus,
			Message:           utils.GenerateTelemetryMessage(sensor.SensorName, sensor.SensorType, val, durInt),
			Status:            "Aktif",
			TriggeredAt:       now,
		}
		_ = s.sensorRepo.SaveAlarm(&alarm)

		log.Printf("🚨 [ANOMALI BARU / PERGANTIAN STATUS] Sensor '%s': status berubah '%s' -> '%s' (nilai: %.2f). Baris baru tersimpan ke DB + Alarm/Telegram dipicu!",
			sensor.SensorName, prevStatus, currentStatus, val)

		s.handleNewAlarm(sensor, &alarm, val, s.getSensorUnit(sensor), minThresh, maxThresh)

		s.stateMu.Lock()
		s.sensorStatus[sensor.ID] = currentStatus
		s.lastSavedTime[sensor.ID] = now
		s.stateMu.Unlock()
		return
	}

	// ATURAN 2: Anomali Berkelanjutan (Status Tetap Peringatan / Kritis)
	// Khusus Gerakan dan Getaran: interval pencatatan per detik (1 detik) saat aktif.
	// Sensor lainnya: interval 1 menit sekali untuk riwayat & chart, TANPA memicu spam Telegram baru
	if currentStatus != "Normal" && currentStatus == prevStatus {
		s.stateMu.Lock()
		interval := s.anomalyInterval
		if sensor.SensorType == "Gerakan" || sensor.SensorType == "Getaran" {
			interval = 1 * time.Second
		}
		shouldSaveRepeat := !hasSaved || now.Sub(lastSaved) >= interval
		if shouldSaveRepeat {
			s.lastSavedTime[sensor.ID] = now
		}
		s.stateMu.Unlock()

		if shouldSaveRepeat {
			telemetry := model.SensorTelemetry{
				ID:          uuid.New(),
				SensorID:    sensor.ID,
				SensorValue: val,
				RecordedAt:  now,
			}
			_ = s.sensorRepo.SaveTelemetry(&telemetry)

			// Khusus Gerakan dan Getaran: catat baris alarm per detik untuk tracking durasi presisi
			if sensor.SensorType == "Gerakan" || sensor.SensorType == "Getaran" {
				durInt := int(dur)
				alarm := model.Alarm{
					ID:                uuid.New(),
					SensorID:          sensor.ID,
					SensorTelemetryID: telemetry.ID,
					AlarmLevel:        currentStatus,
					Message:           utils.GenerateTelemetryMessage(sensor.SensorName, sensor.SensorType, val, durInt),
					Status:            "Aktif",
					TriggeredAt:       now,
				}
				_ = s.sensorRepo.SaveAlarm(&alarm)
			}

			log.Printf("⏱️ [ANOMALI BERLANJUT] Sensor '%s' masih '%s' (nilai: %.2f). Disimpan ulang ke DB (interval %v) tanpa spam Telegram.",
				sensor.SensorName, currentStatus, val, interval)
		}
		return
	}

	// ATURAN 3: Pemulihan (Recovery) ke Normal
	// Seketika sensor kembali normal dari status anomali sebelumnya, langsung simpan 1 baris pemulihan ke database
	if currentStatus == "Normal" && prevStatus != "Normal" {
		telemetry := model.SensorTelemetry{
			ID:          uuid.New(),
			SensorID:    sensor.ID,
			SensorValue: val,
			RecordedAt:  now,
		}
		_ = s.sensorRepo.SaveTelemetry(&telemetry)

		// Catat keterangan pemulihan spesifik (misal: Suhu pada ruang server kembali normal, Pintu pada ruang server kembali tertutup, dll)
		recMsg := utils.GetNormalTelemetryMessage(sensor.SensorName, true)
		recAlarm := model.Alarm{
			ID:                uuid.New(),
			SensorID:          sensor.ID,
			SensorTelemetryID: telemetry.ID,
			AlarmLevel:        "Normal",
			Message:           recMsg,
			Status:            "Selesai",
			TriggeredAt:       now,
		}
		_ = s.sensorRepo.SaveAlarm(&recAlarm)

		s.stateMu.Lock()
		s.sensorStatus[sensor.ID] = "Normal"
		s.lastSavedTime[sensor.ID] = now
		s.stateMu.Unlock()

		log.Printf("✅ [PEMULIHAN NORMAL] Sensor '%s' telah pulih ke NORMAL dari '%s' (nilai: %.2f). Baris pemulihan langsung disimpan ke DB: '%s'!",
			sensor.SensorName, prevStatus, val, recMsg)
		return
	}

	// ATURAN 4: Kondisi Normal Berkelanjutan (Periodic Time View 4 Jam untuk SEMUA 9 SENSOR)
	// Jika status tetap normal, simpan snapshot secara berkala setiap 4 jam sekali
	if currentStatus == "Normal" {
		s.stateMu.Lock()
		shouldSaveSnapshot := !hasSaved || now.Sub(lastSaved) >= s.saveInterval
		if shouldSaveSnapshot {
			s.lastSavedTime[sensor.ID] = now
			s.sensorStatus[sensor.ID] = "Normal"
		}
		s.stateMu.Unlock()

		if shouldSaveSnapshot {
			telemetry := model.SensorTelemetry{
				ID:          uuid.New(),
				SensorID:    sensor.ID,
				SensorValue: val,
				RecordedAt:  now,
			}
			_ = s.sensorRepo.SaveTelemetry(&telemetry)

			log.Printf("📊 [TIME VIEW 4 JAM] Snapshot berkala tersimpan ke database untuk sensor '%s' (nilai: %.2f, interval: %v)",
				sensor.SensorName, val, s.saveInterval)
		}
		return
	}
}

// Handler alert event sensor
func (s *MQTTSubscriber) handleAlert(client mqtt.Client, msg mqtt.Message) {
	var alert AlertPayload
	if err := json.Unmarshal(msg.Payload(), &alert); err != nil {
		log.Printf("[MQTT ERROR] Gagal parse JSON alert: %v", err)
		return
	}

	now := time.Now()
	if s.sensorService != nil {
		s.sensorService.RecordDeviceHeartbeat(now)
	}

	// Jika event Device Online
	if alert.Event == "DEVICE_ONLINE" {
		log.Printf("[ALERT MQTT] Perangkat IoT (%s) terhubung dan online!", alert.Device)
		return
	}

	switch alert.Alert {
	case "VIBRATION_DETECTED":
		if s.sensorService != nil {
			s.sensorService.TriggerDetection("Deteksi Getaran", now)
			dur := s.sensorService.GetActiveDuration("Deteksi Getaran", now)
			s.processSensorReading("Deteksi Getaran", 1.0, dur, now)
		}
	case "VIBRATION_STOPPED", "VIBRATION_NORMAL", "VIBRATION_STANDBY":
		if s.sensorService != nil {
			s.sensorService.EndDetection("Deteksi Getaran", now)
			s.processSensorReading("Deteksi Getaran", 0.0, 0, now)
		}

	case "MOTION_DETECTED":
		if s.sensorService != nil {
			s.sensorService.TriggerDetection("Deteksi Gerakan", now)
			dur := s.sensorService.GetActiveDuration("Deteksi Gerakan", now)
			s.processSensorReading("Deteksi Gerakan", 1.0, dur, now)
		}
	case "MOTION_STANDBY", "MOTION_STOPPED", "MOTION_NORMAL":
		if s.sensorService != nil {
			s.sensorService.EndDetection("Deteksi Gerakan", now)
			s.processSensorReading("Deteksi Gerakan", 0.0, 0, now)
		}

	case "SMOKE_DETECTED":
		log.Printf("[ALERT MQTT] 🔥 ASAP TERDETEKSI DI RUANG SERVER (Optical Smoke Detector)!")
		if s.sensorService != nil {
			s.sensorService.UpdateLiveReading("Deteksi Asap", 1.0, now)
		}
		s.processSensorReading("Deteksi Asap", 1.0, 0, now)

	case "SMOKE_SAFE", "SMOKE_NORMAL", "SMOKE_CLEARED":
		log.Printf("[ALERT MQTT] 🟢 Asap teratasi / kembali normal.")
		if s.sensorService != nil {
			s.sensorService.UpdateLiveReading("Deteksi Asap", 0.0, now)
		}
		s.processSensorReading("Deteksi Asap", 0.0, 0, now)

	case "WATER_LEAK", "WATER_LEAK_DETECTED", "WATER_DETECTED", "LEAK_DETECTED":
		log.Printf("[ALERT MQTT] 🌊 KEBOCORAN AIR TERDETEKSI DI RUANG SERVER!")
		if s.sensorService != nil {
			s.sensorService.UpdateLiveReading("Deteksi Kebocoran Air", 1.0, now)
		}
		s.processSensorReading("Deteksi Kebocoran Air", 1.0, 0, now)

	case "WATER_NORMAL", "WATER_SAFE", "WATER_CLEARED":
		log.Printf("[ALERT MQTT] 🟢 Kebocoran air teratasi / kembali kering.")
		if s.sensorService != nil {
			s.sensorService.UpdateLiveReading("Deteksi Kebocoran Air", 0.0, now)
		}
		s.processSensorReading("Deteksi Kebocoran Air", 0.0, 0, now)

	case "DOOR_OPEN", "DOOR_OPENED":
		if s.sensorService != nil {
			s.sensorService.TriggerDetection("Pintu Ruang Server", now)
			dur := s.sensorService.GetActiveDuration("Pintu Ruang Server", now)
			s.processSensorReading("Pintu Ruang Server", 1.0, dur, now)
		}
	case "DOOR_CLOSED", "DOOR_NORMAL":
		if s.sensorService != nil {
			s.sensorService.EndDetection("Pintu Ruang Server", now)
			s.processSensorReading("Pintu Ruang Server", 0.0, 0, now)
		}
	}
}

// handleNewAlarm mengelola pengiriman notifikasi Telegram dan pembuatan Helpdesk Ticket untuk alarm baru
func (s *MQTTSubscriber) handleNewAlarm(sensor *model.Sensor, alarm *model.Alarm, value float64, unit string, minVal, maxVal float64) {
	ticketNumber := ""

	isHighSeverity := (alarm.AlarmLevel == "Kritis")

	// Hanya level Kritis yang dibuatkan tiket Helpdesk
	if isHighSeverity {
		// Cek apakah sudah ada tiket helpdesk yang masih berstatus aktif (Terbuka atau Diproses) untuk sensor ini
		activeTicket, err := s.sensorRepo.GetActiveTicketForSensor(sensor.ID.String())
		if err == nil && activeTicket != nil {
			// Sudah ada tiket aktif sebelumnya untuk sensor ini, JANGAN buat tiket baru
			ticketNumber = activeTicket.TicketNumber
			log.Printf("ℹ️ [HELPDESK] Sensor '%s' sudah memiliki tiket aktif (#%s, status: %s). Melewati pembuatan tiket baru.",
				sensor.SensorName, activeTicket.TicketNumber, activeTicket.Status)
		} else {
			// Belum ada tiket aktif (atau tiket lama sudah selesai), buat tiket baru
			ticketNumber = fmt.Sprintf("HD-%s", time.Now().Format("20060102150405"))

			desc := fmt.Sprintf("%s. Harap segera ditindaklanjuti.", alarm.Message)
			if alarm.Message == "" {
				desc = fmt.Sprintf("Sistem mendeteksi bahaya pada %s dengan nilai: %.2f. Harap segera ditindaklanjuti.", sensor.SensorName, value)
			}
			ticket := model.HelpdeskTicket{
				ID:           uuid.New(),
				TicketNumber: ticketNumber,
				AlarmID:      alarm.ID,
				Title:        fmt.Sprintf("[%s] %s Terdeteksi - Segera Lakukan Pengecekan!", alarm.AlarmLevel, sensor.SensorName),
				Description:  desc,
				Status:       "Terbuka",
				CreatedAt:    time.Now(),
			}
			err := s.sensorRepo.CreateHelpdeskTicket(&ticket)
			if err != nil {
				log.Printf("Gagal membuat helpdesk ticket: %v", err)
			} else {
				log.Printf("Berhasil membuat helpdesk ticket baru untuk sensor '%s' (#%s)", sensor.SensorName, ticketNumber)
			}
		}
	}

	// Kirim notifikasi Telegram untuk anomali baru (Peringatan, Kritis)
	go telegram.SendSensorAlert(sensor.SensorName, value, unit, alarm.AlarmLevel, minVal, maxVal, ticketNumber)

	// Daftarkan tiket Kritis ke worker pengingat berkala
	if GlobalReminderService != nil && ticketNumber != "" && isHighSeverity {
		GlobalReminderService.RegisterActiveTicket(ticketNumber, sensor.SensorName, value, unit, alarm.AlarmLevel, minVal, maxVal, alarm.TriggeredAt)
	}
}

