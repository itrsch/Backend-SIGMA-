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
	sensorRepo           *repository.SensorRepository
	sensorService        *SensorService
	notificationService  *NotificationService
	client               mqtt.Client
	stateMu              sync.Mutex
	lastSavedTime        map[uuid.UUID]time.Time
	sensorStatus         map[uuid.UUID]string
	notifiedLevel        map[uuid.UUID]string
	pendingRecoverySince map[uuid.UUID]time.Time
	saveInterval         time.Duration
	anomalyInterval      time.Duration
	recoveryDwell        time.Duration
	lastMotionState      string
	offlineRecorded      bool
	stopWatchdog         chan struct{}
	stopOnce             sync.Once
	onOfflineHook        func(now time.Time)
}

// Pasang layanan notifikasi web pada MQTT subscriber
func (s *MQTTSubscriber) SetNotificationService(svc *NotificationService) {
	s.notificationService = svc
}

func NewMQTTSubscriber(sensorRepo *repository.SensorRepository, sensorService *SensorService) *MQTTSubscriber {
	// Interval default penyimpanan rutin kondisi normal (4 jam)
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

	// Interval penyimpanan ulang saat anomali berlanjut (15 menit)
	anomalyInterval := 15 * time.Minute
	if customAnomalyMin := os.Getenv("TELEMETRY_ANOMALY_INTERVAL_MINUTES"); customAnomalyMin != "" {
		if m, err := strconv.Atoi(customAnomalyMin); err == nil && m > 0 {
			anomalyInterval = time.Duration(m) * time.Minute
		}
	} else if customAnomalySec := os.Getenv("TELEMETRY_ANOMALY_INTERVAL_SECONDS"); customAnomalySec != "" {
		if s, err := strconv.Atoi(customAnomalySec); err == nil && s > 0 {
			anomalyInterval = time.Duration(s) * time.Second
		}
	}

	// Durasi konfirmasi pemulihan sensor analog sebelum dinyatakan Normal (default 2 menit)
	recoveryDwell := time.Duration(model.SensorRecoveryDwellSeconds) * time.Second
	if customDwellSec := os.Getenv("SENSOR_RECOVERY_DWELL_SECONDS"); customDwellSec != "" {
		if sec, err := strconv.Atoi(customDwellSec); err == nil && sec >= 0 {
			recoveryDwell = time.Duration(sec) * time.Second
		}
	}

	return &MQTTSubscriber{
		sensorRepo:           sensorRepo,
		sensorService:        sensorService,
		lastSavedTime:        make(map[uuid.UUID]time.Time),
		sensorStatus:         make(map[uuid.UUID]string),
		notifiedLevel:        make(map[uuid.UUID]string),
		pendingRecoverySince: make(map[uuid.UUID]time.Time),
		saveInterval:         interval,
		anomalyInterval:      anomalyInterval,
		recoveryDwell:        recoveryDwell,
		lastMotionState:      "STANDBY",
		stopWatchdog:         make(chan struct{}),
	}
}

// Payload telemetri ESP32
type SHTData struct {
	Temp *float64 `json:"temp"`
	Hum  *float64 `json:"hum"`
}

type TelemetryPayload struct {
	RuangServer     SHTData     `json:"RuangServer"`
	RakServer       SHTData     `json:"RakServer"`
	Front           SHTData     `json:"front"`
	Rear            SHTData     `json:"rear"`
	Motion          string      `json:"motion"`
	Vibration       interface{} `json:"vibration"`
	Vib             interface{} `json:"vib"`
	VibrationPlafon interface{} `json:"vibration_plafon"`
	VibrationRak    interface{} `json:"vibration_rak"`
	Water           interface{} `json:"water"`
	WaterLeak       interface{} `json:"water_leak"`
	Door            interface{} `json:"door"`
	Smoke           interface{} `json:"smoke"`
	Link            string      `json:"link"`
	IP              string      `json:"ip"`
}

// Daftar kanonis kedua sensor getaran fisik pada ESP32-S3 (Plafon GPIO 38 & Rak GPIO 17)
var vibrationSensorNames = []string{
	"Deteksi Getaran Plafon",
	"Deteksi Getaran Rak",
}

// Daftar sensor yang catu dayanya bergantung pada PSU 12V Panel Box
var psu12vDependentSensorNames = []string{
	"Deteksi Asap",
	"Deteksi Gerakan",
	"Deteksi Kebocoran Air",
}

// Petakan payload alert getaran ESP32-S3 berdasarkan location atau sensor_pin
func resolveVibrationSensorName(location string, sensorPin int) string {
	loc := strings.ToLower(strings.TrimSpace(location))
	switch {
	case strings.Contains(loc, "plafon") || sensorPin == 38:
		return "Deteksi Getaran Plafon"
	case strings.Contains(loc, "rak") || sensorPin == 17:
		return "Deteksi Getaran Rak"
	default:
		return "Deteksi Getaran Plafon"
	}
}

// Parse nilai sensor biner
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
		if s == "AMAN" || s == "STANDBY" || s == "NORMAL" || s == "0" || s == "DRY" || s == "KERING" || s == "OK" || s == "TIDAK ADA" ||
			s == "CLOSE" || s == "CLOSED" || s == "TERTUTUP" || strings.Contains(s, "CLEARED") || strings.Contains(s, "SAFE") ||
			strings.Contains(s, "STOPPED") || strings.Contains(s, "NORMAL") {
			return 0.0, true
		}
		if strings.Contains(s, "LEAK") || s == "TERDETEKSI" || s == "WET" || s == "1" || s == "BASAH" || s == "DANGER" || s == "ALARM" ||
			strings.Contains(s, "SMOKE") || strings.Contains(s, "FIRE") || s == "OPEN" || s == "TERBUKA" || strings.Contains(s, "MOTION") ||
			strings.Contains(s, "VIBRAT") || s == "ACTIVE" {
			return 1.0, true
		}
		if parsed, err := strconv.ParseFloat(s, 64); err == nil {
			return parsed, true
		}
		return 0.0, true
	default:
		return 0, false
	}
}

func parseWaterLeakValue(v interface{}) (float64, bool) {
	return parseBinarySensorValue(v)
}

// Payload alert ESP32
type AlertPayload struct {
	Alert     string `json:"alert"`
	Location  string `json:"location"`
	SensorPin int    `json:"sensor_pin"`
	Severity  string `json:"severity"`
	Device    string `json:"device"`
	Event     string `json:"event"`
	Link      string `json:"link"`
	IP        string `json:"ip"`
	Broker    string `json:"broker"`
}

func (s *MQTTSubscriber) Start() {
	cfg := config.AppConfig
	if strings.TrimSpace(cfg.MQTTBroker) == "" {
		log.Println("[MQTT] Subscriber nonaktif (MQTT_BROKER belum disetel)")
		return
	}

	opts := mqtt.NewClientOptions()
	opts.AddBroker(cfg.MQTTBroker)
	clientID := fmt.Sprintf("%s-%d", cfg.MQTTClientID, time.Now().Unix())
	opts.SetClientID(clientID)
	opts.SetAutoReconnect(true)
	opts.SetMaxReconnectInterval(10 * time.Second)
	opts.SetKeepAlive(60 * time.Second)
	opts.SetPingTimeout(10 * time.Second)
	opts.SetConnectTimeout(10 * time.Second)
	if cfg.MQTTUser != "" {
		opts.SetUsername(cfg.MQTTUser)
	}
	if cfg.MQTTPassword != "" {
		opts.SetPassword(cfg.MQTTPassword)
	}

	opts.OnConnect = func(c mqtt.Client) {
		if token := c.Subscribe(cfg.MQTTTopicTelemetry, 0, s.handleTelemetry); token.Wait() && token.Error() != nil {
			log.Printf("[MQTT] Gagal subscribe ke %s: %v", cfg.MQTTTopicTelemetry, token.Error())
		}
		if token := c.Subscribe(cfg.MQTTTopicAlert, 0, s.handleAlert); token.Wait() && token.Error() != nil {
			log.Printf("[MQTT] Gagal subscribe ke %s: %v", cfg.MQTTTopicAlert, token.Error())
		}
		log.Printf("[MQTT] Terhubung ke broker %s (topics=[%s, %s], normal=%v, anomali=%v)",
			cfg.MQTTBroker, cfg.MQTTTopicTelemetry, cfg.MQTTTopicAlert, s.saveInterval, s.anomalyInterval)
	}

	opts.OnConnectionLost = func(c mqtt.Client, err error) {
		log.Printf("[MQTT] Koneksi terputus (%v), mencoba rekoneksi otomatis", err)
	}

	s.client = mqtt.NewClient(opts)
	go func() {
		if token := s.client.Connect(); token.Wait() && token.Error() != nil {
			log.Printf("[MQTT] Koneksi awal ke broker tertunda (%v), auto-reconnect aktif", token.Error())
		}
	}()

	// Jalankan watchdog offline aktif setiap 10 detik untuk mencatat transisi Online -> Offline ke database
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				s.CheckOfflineWatchdog(time.Now())
			case <-s.stopWatchdog:
				return
			}
		}
	}()
}

// Tutup koneksi MQTT dan hentikan watchdog dengan aman saat server berhenti
func (s *MQTTSubscriber) Stop() {
	s.stopOnce.Do(func() {
		if s.stopWatchdog != nil {
			close(s.stopWatchdog)
		}
	})
	if s.client != nil && s.client.IsConnected() {
		s.client.Disconnect(250)
	}
}

// Catat heartbeat dan reset penanda offline ketika perangkat kembali mengirim data
func (s *MQTTSubscriber) markDeviceOnline(now time.Time) {
	if s.sensorService != nil {
		s.sensorService.RecordDeviceHeartbeat(now)
	}
	s.stateMu.Lock()
	wasOffline := s.offlineRecorded
	s.offlineRecorded = false
	s.stateMu.Unlock()
	if wasOffline {
		if s.sensorService != nil {
			s.sensorService.SetPSU12VLost(false)
		}
		log.Printf("[MQTT] Perangkat IoT kembali online")
	}
}

var analogSensorNames = []string{
	"Suhu Ruang Server",
	"Suhu Rak Server",
	"Kelembapan Ruang Server",
	"Kelembapan Rak Server",
}

// Periksa apakah perangkat IoT (atau probe analog individual) melewati batas offline 30 detik
func (s *MQTTSubscriber) CheckOfflineWatchdog(now time.Time) bool {
	if s.sensorService == nil {
		return false
	}
	lastHB := s.sensorService.LastDeviceHeartbeat()
	if lastHB.IsZero() {
		return false
	}

	// Kasus 1: Seluruh perangkat ESP32-S3 terputus > 30 detik
	if now.Sub(lastHB) > DeviceOfflineTimeout {
		s.stateMu.Lock()
		if s.offlineRecorded {
			s.stateMu.Unlock()
			return false
		}
		s.offlineRecorded = true
		s.stateMu.Unlock()

		s.triggerDeviceOffline(now)
		return true
	}

	// Kasus 2: ESP32-S3 online, tetapi probe sensor analog tertentu (SHT31) berhenti mengirim data (null) > 30 detik
	if s.sensorRepo != nil {
		for _, name := range analogSensorNames {
			live, exists := s.sensorService.GetLiveReading(name)
			if !exists || now.Sub(live.UpdatedAt) <= DeviceOfflineTimeout {
				continue
			}
			if sensor, err := s.sensorRepo.GetSensorByName(name); err == nil && sensor != nil {
				if s.persistSingleSensorOffline(*sensor, now) {
					log.Printf("[MQTT OFFLINE] Probe sensor '%s' tidak mengirim data > %v, tercatat offline", sensor.SensorName, DeviceOfflineTimeout)
				}
			}
		}
	}

	return false
}

// Cek apakah sensor boleh dicatat Offline (mencegah 2 baris Offline bersebelahan di Riwayat Sensor)
func (s *MQTTSubscriber) shouldRecordOffline(sensorID uuid.UUID) bool {
	s.stateMu.Lock()
	prevStatus, exists := s.sensorStatus[sensorID]
	s.stateMu.Unlock()

	if !exists && s.sensorRepo != nil {
		if latestLevel, err := s.sensorRepo.GetLatestAlarmLevel(sensorID); err == nil {
			prevStatus = latestLevel
			s.stateMu.Lock()
			s.sensorStatus[sensorID] = prevStatus
			s.stateMu.Unlock()
		}
	}

	return prevStatus != model.DeviceStatusOffline
}

// Simpan 1 baris riwayat Offline untuk 1 sensor secara idempoten (skip bila status terakhir sudah Offline)
func (s *MQTTSubscriber) persistSingleSensorOffline(sensor model.Sensor, now time.Time) bool {
	if !s.shouldRecordOffline(sensor.ID) {
		return false
	}

	tel := model.SensorTelemetry{
		ID:          uuid.New(),
		SensorID:    sensor.ID,
		SensorValue: 0,
		RecordedAt:  now,
	}
	alarm := model.Alarm{
		ID:                uuid.New(),
		SensorID:          sensor.ID,
		SensorTelemetryID: tel.ID,
		AlarmLevel:        model.DeviceStatusOffline,
		Message:           utils.GetDeviceStatusTelemetryMessage(sensor.SensorName, model.DeviceStatusOffline, false),
		Status:            model.AlarmStatusAktif,
		TriggeredAt:       now,
	}
	if err := s.sensorRepo.SaveTelemetryAndAlarmTransaction(&tel, &alarm); err != nil {
		log.Printf("[MQTT ERROR] Gagal mencatat status offline sensor '%s': %v", sensor.SensorName, err)
		return false
	}

	s.stateMu.Lock()
	s.sensorStatus[sensor.ID] = model.DeviceStatusOffline
	s.lastSavedTime[sensor.ID] = now
	delete(s.pendingRecoverySince, sensor.ID)
	s.stateMu.Unlock()
	return true
}

// Eksekusi pencatatan status Offline ke database (atau hook pengujian)
func (s *MQTTSubscriber) triggerDeviceOffline(now time.Time) {
	if s.onOfflineHook != nil {
		s.onOfflineHook(now)
		return
	}
	s.persistOfflineRecords(now)
}

// Simpan 1 baris riwayat telemetri & alarm Offline untuk setiap sensor yang belum berstatus Offline
func (s *MQTTSubscriber) persistOfflineRecords(now time.Time) {
	if s.sensorRepo == nil {
		return
	}
	sensors, err := s.sensorRepo.GetAllSensorsWithConfig()
	if err != nil || len(sensors) == 0 {
		return
	}

	recorded := 0
	for _, sensor := range sensors {
		if s.persistSingleSensorOffline(sensor, now) {
			recorded++
		}
	}

	if recorded > 0 {
		log.Printf("[MQTT OFFLINE] Perangkat IoT tidak mengirim data > %v, tercatat offline untuk %d sensor", DeviceOfflineTimeout, recorded)
	}
}

// Handler telemetri rutin
func (s *MQTTSubscriber) handleTelemetry(client mqtt.Client, msg mqtt.Message) {
	var payload TelemetryPayload
	if err := json.Unmarshal(msg.Payload(), &payload); err != nil {
		log.Printf("[MQTT ERROR] Gagal parse JSON telemetri: %v | Raw: %s", err, string(msg.Payload()))
		return
	}

	now := time.Now()
	s.markDeviceOnline(now)

	sht1 := payload.RuangServer
	if sht1.Temp == nil && sht1.Hum == nil {
		sht1 = payload.Front
	}

	sht2 := payload.RakServer
	if sht2.Temp == nil && sht2.Hum == nil {
		sht2 = payload.Rear
	}

	// Update live cache di memori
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

	// Deteksi Gerakan (diredam selama PSU 12V mati agar tetap Offline)
	psu12vLost := s.sensorService != nil && s.sensorService.IsPSU12VLost()
	if psu12vLost {
		s.stateMu.Lock()
		s.lastMotionState = "STANDBY"
		s.stateMu.Unlock()
	} else {
		motionStr := strings.TrimSpace(strings.ToUpper(payload.Motion))
		s.stateMu.Lock()
		if motionStr != "STANDBY" && motionStr != "" {
			s.lastMotionState = motionStr
		} else {
			s.lastMotionState = "STANDBY"
		}
		s.stateMu.Unlock()

		if s.sensorService != nil && s.sensorService.IsSensorInMaintenance("Gerakan", "Deteksi Gerakan") {
			s.sensorService.SuppressMaintenanceSensor("Deteksi Gerakan", now)
			s.processSensorReading("Deteksi Gerakan", 0.0, 0, now)
		} else if motionStr == "MOTION_ACTIVE" || motionStr == "MOTION_DETECTED" || motionStr == "ACTIVE" || motionStr == "1" || strings.Contains(motionStr, "MOTION") {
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
	}

	// Deteksi Getaran Plafon (GPIO 38) & Deteksi Getaran Rak (GPIO 17)
	vibrationValues := map[string]interface{}{
		"Deteksi Getaran Plafon": payload.VibrationPlafon,
		"Deteksi Getaran Rak":    payload.VibrationRak,
	}
	if payload.VibrationPlafon == nil && payload.VibrationRak == nil {
		genericVib := payload.Vibration
		if genericVib == nil {
			genericVib = payload.Vib
		}
		if genericVib != nil {
			vibrationValues["Deteksi Getaran Plafon"] = genericVib
		}
	}

	for _, sensorName := range vibrationSensorNames {
		if v, ok := parseBinarySensorValue(vibrationValues[sensorName]); ok {
			if s.sensorService != nil && s.sensorService.IsSensorInMaintenance("Getaran", sensorName) {
				s.sensorService.SuppressMaintenanceSensor(sensorName, now)
				s.processSensorReading(sensorName, 0.0, 0, now)
			} else if v >= 1.0 {
				if s.sensorService != nil {
					s.sensorService.TriggerDetection(sensorName, now)
					dur := s.sensorService.GetActiveDuration(sensorName, now)
					s.processSensorReading(sensorName, 1.0, dur, now)
				}
			} else {
				if s.sensorService != nil {
					s.sensorService.EndDetection(sensorName, now)
					s.processSensorReading(sensorName, 0.0, 0, now)
				}
			}
		} else if s.sensorService != nil {
			// Firmware ESP32-S3 mengirim getaran via interrupt alert (VIBRATION_DETECTED) tanpa field vibration di telemetri rutin
			if s.sensorService.IsSensorInMaintenance("Getaran", sensorName) {
				s.sensorService.SuppressMaintenanceSensor(sensorName, now)
				s.processSensorReading(sensorName, 0.0, 0, now)
			} else if !s.sensorService.IsDetectionActive(sensorName, now) {
				s.sensorService.EndDetection(sensorName, now)
				s.processSensorReading(sensorName, 0.0, 0, now)
			}
		}
	}

	// Pintu Ruang Server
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

	// Deteksi Kebocoran Air (diredam selama PSU 12V mati agar tetap Offline)
	if !psu12vLost {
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
	}

	// Deteksi Asap (diredam selama PSU 12V mati agar tetap Offline)
	if !psu12vLost && payload.Smoke != nil {
		if v, ok := parseBinarySensorValue(payload.Smoke); ok {
			if s.sensorService != nil {
				s.sensorService.UpdateLiveReading("Deteksi Asap", v, now)
			}
			s.processSensorReading("Deteksi Asap", v, 0, now)
		}
	}
}

// Evaluasi nilai dan durasi sensor dengan hysteresis deadband untuk mencegah flapping
func (s *MQTTSubscriber) evaluateSensorStatusWithHysteresis(sensor *model.Sensor, val float64, dur float64, prevStatus string) (string, float64, float64) {
	if s.sensorRepo != nil {
		if configs, err := s.sensorRepo.GetConfigurationsBySensorID(sensor.ID.String()); err == nil && len(configs) > 0 {
			return EvaluateSensorWithHysteresis(sensor.SensorType, val, dur, configs, prevStatus)
		}
	}
	return EvaluateSensorWithHysteresis(sensor.SensorType, val, dur, nil, prevStatus)
}

// Konfirmasi stabilitas pemulihan sensor analog selama durasi dwell sebelum dinyatakan Normal
func (s *MQTTSubscriber) shouldConfirmAnalogRecovery(sensorID uuid.UUID, sensorType, prevStatus, currentStatus string, now time.Time) bool {
	if sensorType != "Suhu" && sensorType != "Kelembapan" {
		return true
	}

	s.stateMu.Lock()
	defer s.stateMu.Unlock()

	if s.pendingRecoverySince == nil {
		s.pendingRecoverySince = make(map[uuid.UUID]time.Time)
	}

	if currentStatus == model.SeverityNormal && (prevStatus == model.SeverityPeringatan || prevStatus == model.SeverityKritis) {
		if s.recoveryDwell <= 0 {
			delete(s.pendingRecoverySince, sensorID)
			return true
		}
		since, exists := s.pendingRecoverySince[sensorID]
		if !exists {
			s.pendingRecoverySince[sensorID] = now
			return false
		}
		if now.Sub(since) < s.recoveryDwell {
			return false
		}
		delete(s.pendingRecoverySince, sensorID)
		return true
	}

	// Reset timer pemulihan jika kondisi kembali keluar dari zona aman
	delete(s.pendingRecoverySince, sensorID)
	return true
}

// Peringkat keparahan anomali untuk mencegah notifikasi ganda dalam 1 episode bahaya
func anomalySeverityRank(status string) int {
	switch status {
	case model.SeverityPeringatan:
		return 1
	case model.SeverityKritis:
		return 2
	default:
		return 0
	}
}

// Cek dan klaim hak kirim notifikasi untuk level keparahan tertentu dalam episode anomali aktif
func (s *MQTTSubscriber) claimAnomalyEpisodeNotification(sensorID uuid.UUID, currentStatus string) bool {
	newRank := anomalySeverityRank(currentStatus)
	if newRank == 0 {
		return false
	}

	s.stateMu.Lock()
	defer s.stateMu.Unlock()

	if s.notifiedLevel == nil {
		s.notifiedLevel = make(map[uuid.UUID]string)
	}
	if newRank <= anomalySeverityRank(s.notifiedLevel[sensorID]) {
		return false
	}
	s.notifiedLevel[sensorID] = currentStatus
	return true
}

// Reset penanda episode notifikasi setelah sensor pulih kembali ke kondisi Normal
func (s *MQTTSubscriber) resetAnomalyEpisodeNotification(sensorID uuid.UUID) {
	s.stateMu.Lock()
	delete(s.notifiedLevel, sensorID)
	s.stateMu.Unlock()
}

// Ambil satuan sensor untuk pesan alert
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

// Proses pembacaan sensor sesuai aturan penyimpanan telemetri
func (s *MQTTSubscriber) processSensorReading(sensorName string, val float64, dur float64, now time.Time) {
	if s.sensorRepo == nil {
		return
	}
	sensor, err := s.sensorRepo.GetSensorByName(sensorName)
	if err != nil || sensor == nil {
		return
	}

	// Abaikan pembacaan sensor Asap, Gerakan & Kebocoran Air selama PSU 12V mati
	if s.sensorService != nil && s.sensorService.IsSensorPSU12VOffline(sensor.SensorType, sensor.SensorName) {
		s.sensorService.ClearSensorDetectionLatch(sensor.SensorName)
		return
	}

	// Catat setiap sampel suhu & kelembapan ke ringkasan tren 10 menit (Continuous Rollup)
	if sensor.SensorType == "Suhu" || sensor.SensorType == "Kelembapan" {
		if err := s.sensorRepo.RecordTrendSample(sensor.ID, val, now); err != nil {
			log.Printf("[TREND ERROR] Gagal memperbarui ringkasan tren sensor '%s': %v", sensor.SensorName, err)
		}
	}

	isMaintenance := s.sensorService != nil && s.sensorService.IsSensorInMaintenance(sensor.SensorType, sensor.SensorName)
	if isMaintenance {
		val = 0.0
		dur = 0.0
		s.sensorService.SuppressMaintenanceSensor(sensor.SensorName, now)
	}

	s.stateMu.Lock()
	prevStatus, statusExists := s.sensorStatus[sensor.ID]
	if !statusExists {
		prevStatus, err = s.sensorRepo.GetLatestAlarmLevel(sensor.ID)
		if err != nil {
			s.stateMu.Unlock()
			log.Printf("[MQTT ERROR] Gagal memuat status alarm sensor %q: %v", sensorName, err)
			return
		}
		s.sensorStatus[sensor.ID] = prevStatus
		if anomalySeverityRank(prevStatus) > 0 {
			if s.notifiedLevel == nil {
				s.notifiedLevel = make(map[uuid.UUID]string)
			}
			s.notifiedLevel[sensor.ID] = prevStatus
		}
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

	currentStatus, minThresh, maxThresh := s.evaluateSensorStatusWithHysteresis(sensor, val, dur, prevStatus)
	if isMaintenance {
		currentStatus = model.SeverityNormal
	}

	// Tahan transisi pemulihan Normal untuk sensor analog sampai stabil melewati dwell time
	if !isMaintenance && !s.shouldConfirmAnalogRecovery(sensor.ID, sensor.SensorType, prevStatus, currentStatus, now) {
		return
	}

	// Aturan 1: Anomali baru atau pergantian tingkat keparahan
	if currentStatus != model.SeverityNormal && currentStatus != prevStatus {
		telemetry := model.SensorTelemetry{
			ID:          uuid.New(),
			SensorID:    sensor.ID,
			SensorValue: val,
			RecordedAt:  now,
		}

		alarm := model.Alarm{
			ID:                uuid.New(),
			SensorID:          sensor.ID,
			SensorTelemetryID: telemetry.ID,
			AlarmLevel:        currentStatus,
			Message:           utils.GenerateTelemetryMessage(sensor.SensorName, sensor.SensorType, val, int(dur)),
			Status:            model.AlarmStatusAktif,
			TriggeredAt:       now,
		}

		// Simpan telemetri, alarm, dan tiket helpdesk dalam satu transaksi database
		ticketNumber, createdNewTicket, txErr := s.sensorRepo.SaveAnomalyTransaction(&telemetry, &alarm, sensor.SensorName, val)
		if txErr != nil {
			log.Printf("[MQTT ERROR] Gagal menyimpan transaksi anomali sensor '%s': %v", sensor.SensorName, txErr)
			return
		}

		shouldNotify := s.claimAnomalyEpisodeNotification(sensor.ID, currentStatus)

		if currentStatus == model.SeverityKritis && !createdNewTicket && ticketNumber != "" {
			log.Printf("[ANOMALI BERULANG] Sensor '%s' masih memiliki tiket terbuka #%s, tidak membuat tiket baru (nilai: %.2f)",
				sensor.SensorName, ticketNumber, val)
			if shouldNotify {
				go telegram.SendSensorAlert(sensor.SensorName, val, s.getSensorUnit(sensor), alarm.AlarmLevel, minThresh, maxThresh, "")
				if s.notificationService != nil {
					s.notificationService.NotifySensorStatus(sensor, alarm.AlarmLevel, alarm.Message, now)
				}
			}
		} else {
			log.Printf("[ANOMALI BARU] Sensor '%s': status berubah '%s' -> '%s' (nilai: %.2f)",
				sensor.SensorName, prevStatus, currentStatus, val)

			// Kirim notifikasi Telegram & Web hanya 1x per level keparahan dalam 1 episode anomali hingga pulih Normal
			if shouldNotify {
				s.dispatchAlarmNotification(sensor, &alarm, val, s.getSensorUnit(sensor), minThresh, maxThresh, ticketNumber)
				if s.notificationService != nil {
					s.notificationService.NotifySensorStatus(sensor, alarm.AlarmLevel, alarm.Message, now)
				}
			} else if GlobalReminderService != nil && ticketNumber != "" && alarm.AlarmLevel == model.SeverityKritis {
				GlobalReminderService.RegisterActiveTicket(ticketNumber, sensor.SensorName, val, s.getSensorUnit(sensor), alarm.AlarmLevel, minThresh, maxThresh, alarm.TriggeredAt)
			}

			// Buat notifikasi tiket baru khusus Super Admin & IT Support jika tiket baru terbentuk
			if s.notificationService != nil && createdNewTicket && ticketNumber != "" {
				ticketID := s.sensorRepo.GetTicketIDByNumber(ticketNumber)
				s.notificationService.NotifyTicketEvent(ticketID, ticketNumber, "Dibuat", model.TicketStatusAktif, sensor.SensorName, alarm.Message, now)
			}
		}

		s.stateMu.Lock()
		s.sensorStatus[sensor.ID] = currentStatus
		s.lastSavedTime[sensor.ID] = now
		s.stateMu.Unlock()
		return
	}

	// Aturan 2: Anomali berkelanjutan pada level yang sama (Interval 15 menit)
	if currentStatus != model.SeverityNormal && currentStatus == prevStatus {
		s.stateMu.Lock()
		interval := s.anomalyInterval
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

			repeatMsg := utils.GenerateTelemetryMessage(sensor.SensorName, sensor.SensorType, val, int(dur))
			repeatAlarm := model.Alarm{
				ID:                uuid.New(),
				SensorID:          sensor.ID,
				SensorTelemetryID: telemetry.ID,
				AlarmLevel:        currentStatus,
				Message:           repeatMsg,
				Status:            model.AlarmStatusAktif,
				TriggeredAt:       now,
			}

			// Simpan telemetri dan alarm anomali berlanjut secara atomik tanpa membuat tiket baru
			if err := s.sensorRepo.SaveTelemetryAndAlarmTransaction(&telemetry, &repeatAlarm); err != nil {
				log.Printf("[MQTT ERROR] Gagal menyimpan anomali berlanjut sensor '%s': %v", sensor.SensorName, err)
				return
			}

			log.Printf("[ANOMALI BERLANJUT] Sensor '%s' masih '%s' setelah 15 menit (nilai: %.2f) — tercatat di database tanpa mengirim ulang notifikasi",
				sensor.SensorName, currentStatus, val)
		}
		return
	}

	// Aturan 3: Pemulihan kembali ke kondisi Normal (termasuk dari Offline -> Online Normal)
	if currentStatus == model.SeverityNormal && prevStatus != model.SeverityNormal {
		telemetry := model.SensorTelemetry{
			ID:          uuid.New(),
			SensorID:    sensor.ID,
			SensorValue: val,
			RecordedAt:  now,
		}

		isFromOffline := prevStatus == model.DeviceStatusOffline
		recMsg := utils.GetNormalTelemetryMessage(sensor.SensorName, !isFromOffline)
		recAlarm := model.Alarm{
			ID:                uuid.New(),
			SensorID:          sensor.ID,
			SensorTelemetryID: telemetry.ID,
			AlarmLevel:        model.SeverityNormal,
			Message:           recMsg,
			Status:            model.AlarmStatusSelesai,
			TriggeredAt:       now,
		}

		if err := s.sensorRepo.SaveTelemetryAndAlarmTransaction(&telemetry, &recAlarm); err != nil {
			log.Printf("[MQTT ERROR] Gagal menyimpan pemulihan sensor '%s': %v", sensor.SensorName, err)
			return
		}

		s.stateMu.Lock()
		s.sensorStatus[sensor.ID] = model.SeverityNormal
		delete(s.notifiedLevel, sensor.ID)
		s.lastSavedTime[sensor.ID] = now
		s.stateMu.Unlock()

		log.Printf("[PEMULIHAN NORMAL] Sensor '%s' pulih ke Normal dari '%s' (nilai: %.2f)",
			sensor.SensorName, prevStatus, val)

		// Kirim notifikasi pemulihan ke Telegram & Web khusus dari bahaya (Peringatan/Kritis),
		// agar tidak membanjiri 10 pesan sekaligus saat perangkat ESP32 kembali online dari Offline.
		if !isFromOffline {
			go telegram.SendSensorRecoveryAlert(sensor.SensorName, val, s.getSensorUnit(sensor))
			if s.notificationService != nil {
				s.notificationService.NotifySensorStatus(sensor, model.SeverityNormal, recMsg, now)
			}
		}
		return
	}

	// Aturan 4: Kondisi Normal berkelanjutan (simpan per interval 4 jam)
	if currentStatus == model.SeverityNormal {
		s.stateMu.Lock()
		shouldSaveSnapshot := !hasSaved || now.Sub(lastSaved) >= s.saveInterval
		if shouldSaveSnapshot {
			s.lastSavedTime[sensor.ID] = now
			s.sensorStatus[sensor.ID] = model.SeverityNormal
		}
		s.stateMu.Unlock()

		if shouldSaveSnapshot {
			telemetry := model.SensorTelemetry{
				ID:          uuid.New(),
				SensorID:    sensor.ID,
				SensorValue: val,
				RecordedAt:  now,
			}
			if err := s.sensorRepo.SaveTelemetry(&telemetry); err != nil {
				log.Printf("[MQTT ERROR] Gagal menyimpan snapshot berkala sensor '%s': %v", sensor.SensorName, err)
				return
			}

			log.Printf("[TIME VIEW] Snapshot berkala tersimpan untuk sensor '%s' (nilai: %.2f)",
				sensor.SensorName, val)
		}
		return
	}
}

// Catat sensor Asap, Gerakan & Kebocoran Air sebagai Offline saat PSU 12V panel box mati
func (s *MQTTSubscriber) handlePSU12VLost(now time.Time) {
	if s.sensorService != nil {
		s.sensorService.SetPSU12VLost(true)
	}
	s.stateMu.Lock()
	s.lastMotionState = "STANDBY"
	s.stateMu.Unlock()

	recorded := 0
	if s.sensorRepo != nil {
		for _, name := range psu12vDependentSensorNames {
			if sensor, err := s.sensorRepo.GetSensorByName(name); err == nil && sensor != nil {
				if s.persistSingleSensorOffline(*sensor, now) {
					recorded++
				}
			}
		}
	}
	log.Printf("[ALERT MQTT] PSU 12V Panel Box mati (PSU_12V_LOST), sensor Asap, Gerakan & Kebocoran Air offline (recorded=%d)", recorded)
}

// Pulihkan sensor Asap, Gerakan & Kebocoran Air saat PSU 12V panel box kembali normal
func (s *MQTTSubscriber) handlePSU12VRestored(now time.Time) {
	if s.sensorService != nil {
		s.sensorService.SetPSU12VLost(false)
		s.sensorService.UpdateLiveReading("Deteksi Asap", 0.0, now)
		s.sensorService.UpdateLiveReading("Deteksi Kebocoran Air", 0.0, now)
		if s.sensorService.IsSensorInMaintenance("Gerakan", "Deteksi Gerakan") {
			s.sensorService.SuppressMaintenanceSensor("Deteksi Gerakan", now)
		} else {
			s.sensorService.EndDetection("Deteksi Gerakan", now)
		}
	}
	s.stateMu.Lock()
	s.lastMotionState = "STANDBY"
	s.stateMu.Unlock()

	if s.sensorRepo != nil {
		for _, name := range psu12vDependentSensorNames {
			s.processSensorReading(name, 0.0, 0, now)
		}
	}
	log.Printf("[ALERT MQTT] PSU 12V Panel Box kembali normal (PSU_12V_RESTORED)")
}

// Handler alert event sensor
func (s *MQTTSubscriber) handleAlert(client mqtt.Client, msg mqtt.Message) {
	var alert AlertPayload
	if err := json.Unmarshal(msg.Payload(), &alert); err != nil {
		log.Printf("[MQTT ERROR] Gagal parse JSON alert: %v", err)
		return
	}

	now := time.Now()

	// Dukungan MQTT LWT (Last Will & Testament) jika broker mengirim event DEVICE_OFFLINE
	if strings.EqualFold(strings.TrimSpace(alert.Event), "DEVICE_OFFLINE") {
		log.Printf("[ALERT MQTT] Perangkat IoT (%s) terputus (DEVICE_OFFLINE)", alert.Device)
		s.stateMu.Lock()
		alreadyRecorded := s.offlineRecorded
		s.offlineRecorded = true
		s.stateMu.Unlock()
		if !alreadyRecorded {
			s.triggerDeviceOffline(now)
		}
		return
	}

	s.markDeviceOnline(now)

	if alert.Event == "DEVICE_ONLINE" {
		log.Printf("[ALERT MQTT] Perangkat IoT (%s) terhubung dan online", alert.Device)
		return
	}

	switch strings.ToUpper(strings.TrimSpace(alert.Alert)) {
	case "PSU_12V_LOST":
		s.handlePSU12VLost(now)
		return

	case "PSU_12V_RESTORED":
		s.handlePSU12VRestored(now)
		return

	case "VIBRATION_DETECTED":
		if s.sensorService != nil {
			targetName := resolveVibrationSensorName(alert.Location, alert.SensorPin)
			if s.sensorService.IsSensorInMaintenance("Getaran", targetName) {
				s.sensorService.SuppressMaintenanceSensor(targetName, now)
				s.processSensorReading(targetName, 0.0, 0, now)
			} else {
				s.sensorService.TriggerDetection(targetName, now)
				dur := s.sensorService.GetActiveDuration(targetName, now)
				s.processSensorReading(targetName, 1.0, dur, now)
			}
		}
	case "VIBRATION_STOPPED", "VIBRATION_NORMAL", "VIBRATION_STANDBY":
		if s.sensorService != nil {
			targets := vibrationSensorNames
			if strings.TrimSpace(alert.Location) != "" || alert.SensorPin != 0 {
				targets = []string{resolveVibrationSensorName(alert.Location, alert.SensorPin)}
			}
			for _, targetName := range targets {
				if s.sensorService.IsSensorInMaintenance("Getaran", targetName) {
					s.sensorService.SuppressMaintenanceSensor(targetName, now)
				} else {
					s.sensorService.EndDetection(targetName, now)
				}
				s.processSensorReading(targetName, 0.0, 0, now)
			}
		}

	case "MOTION_DETECTED":
		if s.sensorService != nil {
			if s.sensorService.IsPSU12VLost() {
				return
			}
			if s.sensorService.IsSensorInMaintenance("Gerakan", "Deteksi Gerakan") {
				s.sensorService.SuppressMaintenanceSensor("Deteksi Gerakan", now)
				s.processSensorReading("Deteksi Gerakan", 0.0, 0, now)
			} else {
				s.sensorService.TriggerDetection("Deteksi Gerakan", now)
				dur := s.sensorService.GetActiveDuration("Deteksi Gerakan", now)
				s.processSensorReading("Deteksi Gerakan", 1.0, dur, now)
			}
		}
	case "MOTION_STANDBY", "MOTION_STOPPED", "MOTION_NORMAL":
		if s.sensorService != nil {
			if s.sensorService.IsPSU12VLost() {
				return
			}
			if s.sensorService.IsSensorInMaintenance("Gerakan", "Deteksi Gerakan") {
				s.sensorService.SuppressMaintenanceSensor("Deteksi Gerakan", now)
			} else {
				s.sensorService.EndDetection("Deteksi Gerakan", now)
			}
			s.processSensorReading("Deteksi Gerakan", 0.0, 0, now)
		}

	case "SMOKE_DETECTED":
		if s.sensorService != nil && s.sensorService.IsPSU12VLost() {
			return
		}
		log.Printf("[ALERT MQTT] Asap terdeteksi di ruang server")
		if s.sensorService != nil {
			s.sensorService.UpdateLiveReading("Deteksi Asap", 1.0, now)
		}
		s.processSensorReading("Deteksi Asap", 1.0, 0, now)

	case "SMOKE_SAFE", "SMOKE_NORMAL", "SMOKE_CLEARED":
		if s.sensorService != nil && s.sensorService.IsPSU12VLost() {
			return
		}
		log.Printf("[ALERT MQTT] Asap teratasi / kembali normal")
		if s.sensorService != nil {
			s.sensorService.UpdateLiveReading("Deteksi Asap", 0.0, now)
		}
		s.processSensorReading("Deteksi Asap", 0.0, 0, now)

	case "WATER_LEAK", "WATER_LEAK_DETECTED", "WATER_DETECTED", "LEAK_DETECTED":
		if s.sensorService != nil && s.sensorService.IsPSU12VLost() {
			return
		}
		log.Printf("[ALERT MQTT] Kebocoran air terdeteksi di ruang server")
		if s.sensorService != nil {
			s.sensorService.UpdateLiveReading("Deteksi Kebocoran Air", 1.0, now)
		}
		s.processSensorReading("Deteksi Kebocoran Air", 1.0, 0, now)

	case "WATER_NORMAL", "WATER_SAFE", "WATER_CLEARED", "WATER_LEAK_CLEARED", "LEAK_CLEARED":
		if s.sensorService != nil && s.sensorService.IsPSU12VLost() {
			return
		}
		log.Printf("[ALERT MQTT] Kebocoran air teratasi / kembali kering")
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

// Kirim notifikasi Telegram dan daftarkan pengingat tiket
func (s *MQTTSubscriber) dispatchAlarmNotification(sensor *model.Sensor, alarm *model.Alarm, value float64, unit string, minVal, maxVal float64, ticketNumber string) {
	go telegram.SendSensorAlert(sensor.SensorName, value, unit, alarm.AlarmLevel, minVal, maxVal, ticketNumber)

	if GlobalReminderService != nil && ticketNumber != "" && alarm.AlarmLevel == model.SeverityKritis {
		GlobalReminderService.RegisterActiveTicket(ticketNumber, sensor.SensorName, value, unit, alarm.AlarmLevel, minVal, maxVal, alarm.TriggeredAt)
	}
}
