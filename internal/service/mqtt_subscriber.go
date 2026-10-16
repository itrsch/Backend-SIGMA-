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
	sensorRepo       *repository.SensorRepository
	sensorService    *SensorService
	client           mqtt.Client
	lastSavedMu      sync.Mutex
	lastSavedTime    map[uuid.UUID]time.Time
	saveInterval     time.Duration
	lastMotionState  string
	lastVibAlertTime time.Time
	firstVibTime     time.Time
	activeBreachMu   sync.Mutex
	breachLevels     map[uuid.UUID]string
}

func NewMQTTSubscriber(sensorRepo *repository.SensorRepository, sensorService *SensorService) *MQTTSubscriber {
	// Interval default sesuai instruksi Pak Agung: 6x4 (6 kali sehari = tiap 4 jam)
	interval := 4 * time.Hour

	// Mendukung pengujian custom lewat environment variable jika dibutuhkan (misal saat dev/testing)
	if customMin := os.Getenv("TELEMETRY_INTERVAL_MINUTES"); customMin != "" {
		if m, err := strconv.Atoi(customMin); err == nil && m > 0 {
			interval = time.Duration(m) * time.Minute
		}
	} else if customHours := os.Getenv("TELEMETRY_INTERVAL_HOURS"); customHours != "" {
		if h, err := strconv.Atoi(customHours); err == nil && h > 0 {
			interval = time.Duration(h) * time.Hour
		}
	}

	return &MQTTSubscriber{
		sensorRepo:      sensorRepo,
		sensorService:   sensorService,
		lastSavedTime:   make(map[uuid.UUID]time.Time),
		breachLevels:    make(map[uuid.UUID]string),
		saveInterval:    interval,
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
	Link        string      `json:"link"`
	IP          string      `json:"ip"`
}

// Parse nilai sensor kebocoran air
func parseWaterLeakValue(v interface{}) (float64, bool) {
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
		if strings.Contains(s, "LEAK") || s == "TERDETEKSI" || s == "WET" || s == "1" || s == "BASAH" || s == "DANGER" || s == "ALARM" {
			return 1.0, true
		}
		if s == "AMAN" || s == "STANDBY" || s == "NORMAL" || s == "0" || s == "DRY" || s == "KERING" || s == "OK" || s == "TIDAK ADA" {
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

	// 0. Update In-Memory Live Cache agar Dashboard selalu menampilkan data real-time detik ini juga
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

		motionStr := strings.TrimSpace(strings.ToUpper(payload.Motion))
		if motionStr == "MOTION_ACTIVE" || motionStr == "MOTION_DETECTED" || motionStr == "1" || strings.Contains(motionStr, "MOTION") {
			s.sensorService.TriggerDetection("Sensor Gerakan", now)
		} else if motionStr == "STANDBY" || motionStr == "0" || motionStr == "NORMAL" || motionStr == "" {
			s.sensorService.EndDetection("Sensor Gerakan", now)
		}
	}

	// 1. Proses Suhu (Suhu Ruang Server & Suhu Rak Server) dengan sistem Time View & Emergency Bypass
	if sht1.Temp != nil {
		s.processSensorReading("Suhu Ruang Server", *sht1.Temp, now)
	}
	if sht2.Temp != nil {
		s.processSensorReading("Suhu Rak Server", *sht2.Temp, now)
	}

	// 2. Proses Kelembapan (Kelembapan Ruang Server & Kelembapan Rak Server) dengan sistem Time View & Emergency Bypass
	if sht1.Hum != nil {
		s.processSensorReading("Kelembapan Ruang Server", *sht1.Hum, now)
	}
	if sht2.Hum != nil {
		s.processSensorReading("Kelembapan Rak Server", *sht2.Hum, now)
	}

	// 3. Update status Motion Sensor (PIR Bosch)
	s.lastSavedMu.Lock()
	currentState := payload.Motion
	if currentState != "STANDBY" {
		s.lastMotionState = currentState
	} else {
		s.lastMotionState = "STANDBY"
	}
	s.lastSavedMu.Unlock()

	// Catatan: Telemetri dan Alarm gerakan hanya dicatat ke database jika durasi gerakan memenuhi ambang batas (>= 3s)

	// 4. Evaluasi durasi gerakan berkelanjutan untuk memicu alarm jika melebihi ambang batas
	if payload.Motion != "STANDBY" && s.sensorService != nil {
		motionDur := s.sensorService.GetActiveDuration("Sensor Gerakan", now)
		motionSensor, err := s.sensorRepo.GetSensorByType("MOTION")
		if err == nil && motionSensor != nil {
			s.activeBreachMu.Lock()
			currentLevel := s.breachLevels[motionSensor.ID]
			s.activeBreachMu.Unlock()

			// Kasus A: Eskalasi otomatis ke CRITICAL jika gerakan berlanjut >= 5 detik
			if motionDur >= 5.0 && currentLevel != "CRITICAL" && currentLevel != "EMERGENCY" {
				s.activeBreachMu.Lock()
				s.breachLevels[motionSensor.ID] = "CRITICAL"
				s.activeBreachMu.Unlock()

				telemetry := model.SensorTelemetry{
					ID:          uuid.New(),
					SensorID:    motionSensor.ID,
					SensorValue: 1.0,
					RecordedAt:  now,
				}
				_ = s.sensorRepo.SaveTelemetry(&telemetry)

				alarm := model.Alarm{
					ID:                uuid.New(),
					SensorID:          motionSensor.ID,
					SensorTelemetryID: telemetry.ID,
					AlarmLevel:        "CRITICAL",
					Message:           utils.GenerateTelemetryMessage(motionSensor.SensorName, motionSensor.SensorType, 1.0, int(motionDur)),
					Status:            "ACTIVE",
					TriggeredAt:       now,
				}
				_ = s.sensorRepo.SaveAlarm(&alarm)
				log.Printf("🚨 [ESKALASI ALARM KRITIS] Gerakan terdeteksi berlanjut >= 5 detik (%.1f detik)!", motionDur)
				s.handleNewAlarm(motionSensor, &alarm, 1.0, "", 0, 0)
			} else if motionDur >= 3.0 && currentLevel == "" {
				// Kasus B: Peringatan awal WARNING jika gerakan 3-4 detik
				s.activeBreachMu.Lock()
				s.breachLevels[motionSensor.ID] = "WARNING"
				s.activeBreachMu.Unlock()

				telemetry := model.SensorTelemetry{
					ID:          uuid.New(),
					SensorID:    motionSensor.ID,
					SensorValue: 1.0,
					RecordedAt:  now,
				}
				_ = s.sensorRepo.SaveTelemetry(&telemetry)

				alarm := model.Alarm{
					ID:                uuid.New(),
					SensorID:          motionSensor.ID,
					SensorTelemetryID: telemetry.ID,
					AlarmLevel:        "WARNING",
					Message:           utils.GenerateTelemetryMessage(motionSensor.SensorName, motionSensor.SensorType, 1.0, int(motionDur)),
					Status:            "ACTIVE",
					TriggeredAt:       now,
				}
				_ = s.sensorRepo.SaveAlarm(&alarm)
				log.Printf("⚠️ [ALARM PERINGATAN] Gerakan terdeteksi 3-4 detik (%.1f detik)!", motionDur)
				s.handleNewAlarm(motionSensor, &alarm, 1.0, "", 0, 0)
			}
		}
	} else if payload.Motion == "STANDBY" || payload.Motion == "0" {
		motionSensor, err := s.sensorRepo.GetSensorByType("MOTION")
		if err == nil && motionSensor != nil {
			s.activeBreachMu.Lock()
			s.breachLevels[motionSensor.ID] = ""
			s.activeBreachMu.Unlock()
		}
	}

	// 5. Update Live Cache dan proses Telemetri untuk Kebocoran Air
	if val, ok := parseWaterLeakValue(payload.WaterLeak); ok {
		if s.sensorService != nil {
			s.sensorService.UpdateLiveReading("Kebocoran Air", val, now)
		}
		s.processSensorReading("Kebocoran Air", val, now)
	} else if val, ok := parseWaterLeakValue(payload.Water); ok {
		if s.sensorService != nil {
			s.sensorService.UpdateLiveReading("Kebocoran Air", val, now)
		}
		s.processSensorReading("Kebocoran Air", val, now)
	}

	// 6. Update Live Cache dan proses Sensor Getaran jika ada di payload telemetri
	vibVal := payload.Vibration
	if vibVal == nil {
		vibVal = payload.Vib
	}
	if v, ok := parseWaterLeakValue(vibVal); ok {
		if v >= 1.0 {
			if s.sensorService != nil {
				s.sensorService.TriggerDetection("Sensor Getaran", now)
			}
		}
	}
}

// Evaluasi pembacaan sensor dan threshold
func (s *MQTTSubscriber) processSensorReading(sensorName string, val float64, now time.Time) {
	sensor, err := s.sensorRepo.GetSensorByName(sensorName)
	if err != nil || sensor == nil {
		return
	}

	// Ambil konfigurasi batas sensor
	configs, _ := s.sensorRepo.GetConfigurationsBySensorID(sensor.ID.String())
	var breachedConfig *model.SensorConfiguration

	if sensor.SensorType == "TEMPERATURE" {
		// Sesuai UI:
		// Normal: <= 26 °C
		// Peringatan: 27 - 29 °C
		// Kritis: >= 30 °C
		var targetSeverity string
		if val >= 30.0 {
			targetSeverity = "CRITICAL"
		} else if val > 26.0 {
			targetSeverity = "WARNING"
		}

		if targetSeverity != "" {
			for i := range configs {
				if configs[i].SeverityLevel == targetSeverity {
					breachedConfig = &configs[i]
					break
				}
			}
			if breachedConfig == nil {
				breachedConfig = &model.SensorConfiguration{
					SeverityLevel: targetSeverity,
					MinThreshold:  27,
					MaxThreshold:  29,
				}
				if targetSeverity == "CRITICAL" {
					breachedConfig.MinThreshold = 30
					breachedConfig.MaxThreshold = 100
				}
			}
		}
	} else if sensor.SensorType == "HUMIDITY" {
		// Sesuai UI:
		// Kritis: <= 29 %RH atau >= 71 %RH
		// Peringatan: 30 - 39 %RH atau 61 - 70 %RH
		var targetSeverity string
		if val <= 29.0 || val >= 71.0 {
			targetSeverity = "CRITICAL"
		} else if (val >= 30.0 && val < 40.0) || (val > 60.0 && val <= 70.0) {
			targetSeverity = "WARNING"
		}

		if targetSeverity != "" {
			for i := range configs {
				if configs[i].SeverityLevel == targetSeverity {
					breachedConfig = &configs[i]
					break
				}
			}
			if breachedConfig == nil {
				breachedConfig = &model.SensorConfiguration{
					SeverityLevel: targetSeverity,
					MinThreshold:  30,
					MaxThreshold:  39,
				}
				if targetSeverity == "CRITICAL" {
					breachedConfig.MinThreshold = 0
					breachedConfig.MaxThreshold = 29
				}
			}
		}
	} else {
		for i := range configs {
			if val < configs[i].MinThreshold || val > configs[i].MaxThreshold {
				breachedConfig = &configs[i]
				break
			}
		}
	}

	s.activeBreachMu.Lock()
	currentLevel := s.breachLevels[sensor.ID]
	s.activeBreachMu.Unlock()

	// KASUS 1: Pelanggaran Ambang Batas (Kondisi Kritis / Darurat) -> BYPASS INTERVAL
	if breachedConfig != nil {
		targetLevel := breachedConfig.SeverityLevel
		// Picu alarm jika belum aktif ATAU eskalasi dari WARNING -> CRITICAL
		shouldTrigger := (currentLevel == "") || (currentLevel == "WARNING" && targetLevel == "CRITICAL")

		if shouldTrigger {
			s.activeBreachMu.Lock()
			s.breachLevels[sensor.ID] = targetLevel
			s.activeBreachMu.Unlock()

			telemetry := model.SensorTelemetry{
				ID:          uuid.New(),
				SensorID:    sensor.ID,
				SensorValue: val,
				RecordedAt:  now,
			}
			_ = s.sensorRepo.SaveTelemetry(&telemetry)

			alarm := model.Alarm{
				ID:                uuid.New(),
				SensorID:          sensor.ID,
				SensorTelemetryID: telemetry.ID,
				AlarmLevel:        targetLevel,
				Message:           utils.GenerateTelemetryMessage(sensor.SensorName, sensor.SensorType, val, 0),
				Status:            "ACTIVE",
				TriggeredAt:       now,
			}
			_ = s.sensorRepo.SaveAlarm(&alarm)

			log.Printf("🚨 [ALARM BARU] Sensor '%s' bernilai %.2f melanggar ambang batas [%.2f - %.2f] (Level: %s). Langsung disimpan ke database!",
				sensor.SensorName, val, breachedConfig.MinThreshold, breachedConfig.MaxThreshold, targetLevel)

			unit := ""
			switch sensor.SensorType {
			case "TEMPERATURE":
				unit = "°C"
			case "HUMIDITY":
				unit = "%RH"
			}
			s.handleNewAlarm(sensor, &alarm, val, unit, breachedConfig.MinThreshold, breachedConfig.MaxThreshold)

			s.lastSavedMu.Lock()
			s.lastSavedTime[sensor.ID] = now
			s.lastSavedMu.Unlock()
			return
		}
		// Jika sensor saat ini masih dalam kondisi breach yang sama, tahan agar tidak spam
		return
	} else {
		// KONDISI NORMAL: Sensor telah kembali dalam ambang batas aman
		if currentLevel != "" {
			s.activeBreachMu.Lock()
			s.breachLevels[sensor.ID] = ""
			s.activeBreachMu.Unlock()
		}
	}

	// KASUS 2: Kondisi Normal -> Ikuti Time View (Jadwal snapshot per interval, misal per 4 jam)
	// CATATAN: Snapshot Time View periodik HANYA berlaku untuk sensor Suhu dan Kelembapan.
	// Sensor non-suhu/kelembapan (Kebocoran Air, Asap, Gerakan, Getaran, Pintu)
	// TIDAK disimpan secara periodik saat normal, melainkan HANYA disimpan riwayatnya saat mendeteksi anomali.
	if sensor.SensorType != "TEMPERATURE" && sensor.SensorType != "HUMIDITY" {
		return
	}

	s.lastSavedMu.Lock()
	lastTime, exists := s.lastSavedTime[sensor.ID]
	shouldSavePeriodic := !exists || now.Sub(lastTime) >= s.saveInterval
	if shouldSavePeriodic {
		s.lastSavedTime[sensor.ID] = now
	}
	s.lastSavedMu.Unlock()

	if shouldSavePeriodic {
		telemetry := model.SensorTelemetry{
			ID:          uuid.New(),
			SensorID:    sensor.ID,
			SensorValue: val,
			RecordedAt:  now,
		}
		_ = s.sensorRepo.SaveTelemetry(&telemetry)
		log.Printf("📊 [TIME VIEW] Snapshot tersimpan ke database untuk %s: %.2f (Interval: %v)",
			sensor.SensorName, val, s.saveInterval)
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

	// Jika Alert Getaran (SW-420)
	if alert.Alert == "VIBRATION_DETECTED" {
		if s.sensorService != nil {
			s.sensorService.TriggerDetection("Sensor Getaran", now)
		}

		vibSensor, err := s.sensorRepo.GetSensorByType("VIBRATION")
		if err == nil && vibSensor != nil {
			dur := 0.0
			if s.sensorService != nil {
				dur = s.sensorService.GetActiveDuration("Sensor Getaran", now)
			}

			// Evaluasi alarm getaran berdasarkan durasi:
			// Normal: < 3 detik (TIDAK MENCATAT APA-APA KE SISTEM/DATABASE)
			// Peringatan: 3 - 4 detik
			// Kritis: >= 5 detik
			s.activeBreachMu.Lock()
			currentLevel := s.breachLevels[vibSensor.ID]
			s.activeBreachMu.Unlock()

			// Reset status breach jika getaran sudah selesai/kembali normal di bawah 3 detik
			if dur < 3.0 && currentLevel != "" {
				s.activeBreachMu.Lock()
				s.breachLevels[vibSensor.ID] = ""
				s.activeBreachMu.Unlock()
			}

			// Kasus A: Eskalasi otomatis ke CRITICAL jika getaran berlanjut >= 5 detik
			if dur >= 5.0 && currentLevel != "CRITICAL" && currentLevel != "EMERGENCY" {
				s.activeBreachMu.Lock()
				s.breachLevels[vibSensor.ID] = "CRITICAL"
				s.activeBreachMu.Unlock()

				telemetry := model.SensorTelemetry{
					ID:          uuid.New(),
					SensorID:    vibSensor.ID,
					SensorValue: 1.0,
					RecordedAt:  now,
				}
				_ = s.sensorRepo.SaveTelemetry(&telemetry)

				alarm := model.Alarm{
					ID:                uuid.New(),
					SensorID:          vibSensor.ID,
					SensorTelemetryID: telemetry.ID,
					AlarmLevel:        "CRITICAL",
					Message:           utils.GenerateTelemetryMessage(vibSensor.SensorName, vibSensor.SensorType, 1.0, int(dur)),
					Status:            "ACTIVE",
					TriggeredAt:       now,
				}
				_ = s.sensorRepo.SaveAlarm(&alarm)
				log.Printf("🚨 [ESKALASI ALARM KRITIS] Getaran rak intens/berkelanjutan (%.1f detik)!\n", dur)
				s.handleNewAlarm(vibSensor, &alarm, 1.0, "", 0, 0)
			} else if dur >= 3.0 && dur < 5.0 && currentLevel == "" {
				// Kasus B: Peringatan awal WARNING jika getaran 3-4 detik
				s.activeBreachMu.Lock()
				s.breachLevels[vibSensor.ID] = "WARNING"
				s.activeBreachMu.Unlock()

				telemetry := model.SensorTelemetry{
					ID:          uuid.New(),
					SensorID:    vibSensor.ID,
					SensorValue: 1.0,
					RecordedAt:  now,
				}
				_ = s.sensorRepo.SaveTelemetry(&telemetry)

				alarm := model.Alarm{
					ID:                uuid.New(),
					SensorID:          vibSensor.ID,
					SensorTelemetryID: telemetry.ID,
					AlarmLevel:        "WARNING",
					Message:           utils.GenerateTelemetryMessage(vibSensor.SensorName, vibSensor.SensorType, 1.0, int(dur)),
					Status:            "ACTIVE",
					TriggeredAt:       now,
				}
				_ = s.sensorRepo.SaveAlarm(&alarm)
				log.Printf("⚠️ [ALARM PERINGATAN] Getaran rak terdeteksi 3-4 detik (%.1f detik)!\n", dur)
				s.handleNewAlarm(vibSensor, &alarm, 1.0, "", 0, 0)
			}
		}
	}

	// Jika Alert Gerakan (PIR Bosch)
	if alert.Alert == "MOTION_DETECTED" {
		if s.sensorService != nil {
			s.sensorService.TriggerDetection("Sensor Gerakan", now)
		}

		motionSensor, err := s.sensorRepo.GetSensorByType("MOTION")
		if err == nil && motionSensor != nil {
			dur := 0.0
			if s.sensorService != nil {
				dur = s.sensorService.GetActiveDuration("Sensor Gerakan", now)
			}

			s.activeBreachMu.Lock()
			currentLevel := s.breachLevels[motionSensor.ID]
			s.activeBreachMu.Unlock()

			// Reset status breach jika gerakan sudah selesai/kembali normal di bawah 3 detik
			if dur < 3.0 && currentLevel != "" {
				s.activeBreachMu.Lock()
				s.breachLevels[motionSensor.ID] = ""
				s.activeBreachMu.Unlock()
			}

			if dur >= 5.0 && currentLevel != "CRITICAL" && currentLevel != "EMERGENCY" {
				s.activeBreachMu.Lock()
				s.breachLevels[motionSensor.ID] = "CRITICAL"
				s.activeBreachMu.Unlock()

				telemetry := model.SensorTelemetry{
					ID:          uuid.New(),
					SensorID:    motionSensor.ID,
					SensorValue: 1.0,
					RecordedAt:  now,
				}
				_ = s.sensorRepo.SaveTelemetry(&telemetry)

				alarm := model.Alarm{
					ID:                uuid.New(),
					SensorID:          motionSensor.ID,
					SensorTelemetryID: telemetry.ID,
					AlarmLevel:        "CRITICAL",
					Message:           utils.GenerateTelemetryMessage(motionSensor.SensorName, motionSensor.SensorType, 1.0, int(dur)),
					Status:            "ACTIVE",
					TriggeredAt:       now,
				}
				_ = s.sensorRepo.SaveAlarm(&alarm)
				log.Printf("🚨 [ESKALASI ALARM KRITIS] Gerakan terdeteksi berlanjut >= 5 detik (%.1f detik)!\n", dur)
				s.handleNewAlarm(motionSensor, &alarm, 1.0, "", 0, 0)
			} else if dur >= 3.0 && dur < 5.0 && currentLevel == "" {
				s.activeBreachMu.Lock()
				s.breachLevels[motionSensor.ID] = "WARNING"
				s.activeBreachMu.Unlock()

				telemetry := model.SensorTelemetry{
					ID:          uuid.New(),
					SensorID:    motionSensor.ID,
					SensorValue: 1.0,
					RecordedAt:  now,
				}
				_ = s.sensorRepo.SaveTelemetry(&telemetry)

				alarm := model.Alarm{
					ID:                uuid.New(),
					SensorID:          motionSensor.ID,
					SensorTelemetryID: telemetry.ID,
					AlarmLevel:        "WARNING",
					Message:           utils.GenerateTelemetryMessage(motionSensor.SensorName, motionSensor.SensorType, 1.0, int(dur)),
					Status:            "ACTIVE",
					TriggeredAt:       now,
				}
				_ = s.sensorRepo.SaveAlarm(&alarm)
				log.Printf("⚠️ [ALARM PERINGATAN] Gerakan terdeteksi 3-4 detik (%.1f detik)!\n", dur)
				s.handleNewAlarm(motionSensor, &alarm, 1.0, "", 0, 0)
			}
		}
	}

	// Jika Alert Asap (Optical Smoke Detector)
	switch alert.Alert {
	case "SMOKE_DETECTED":
		log.Printf("[ALERT MQTT] 🔥 ASAP TERDETEKSI DI RUANG SERVER (Optical Smoke Detector)!")

		if s.sensorService != nil {
			s.sensorService.UpdateLiveReading("Deteksi Asap", 1.0, now)
		}

		smokeSensor, err := s.sensorRepo.GetSensorByType("SMOKE")
		if err == nil && smokeSensor != nil {
			telemetry := model.SensorTelemetry{
				ID:          uuid.New(),
				SensorID:    smokeSensor.ID,
				SensorValue: 1.0,
				RecordedAt:  now,
			}
			_ = s.sensorRepo.SaveTelemetry(&telemetry)

			s.activeBreachMu.Lock()
			currentLevel := s.breachLevels[smokeSensor.ID]
			s.activeBreachMu.Unlock()

			if currentLevel == "" {
				s.activeBreachMu.Lock()
				s.breachLevels[smokeSensor.ID] = "EMERGENCY"
				s.activeBreachMu.Unlock()

				alarm := model.Alarm{
					ID:                uuid.New(),
					SensorID:          smokeSensor.ID,
					SensorTelemetryID: telemetry.ID,
					AlarmLevel:        "EMERGENCY",
					Message:           utils.GenerateTelemetryMessage(smokeSensor.SensorName, smokeSensor.SensorType, 1.0, 0),
					Status:            "ACTIVE",
					TriggeredAt:       now,
				}
				_ = s.sensorRepo.SaveAlarm(&alarm)
				fmt.Printf("🔥 ALARM DARURAT BARU: Deteksi Asap Kebakaran!\n")
				s.handleNewAlarm(smokeSensor, &alarm, 1.0, "", 0, 0)
			}
		}
	case "SMOKE_SAFE", "SMOKE_NORMAL", "SMOKE_CLEARED":
		smokeSensor, err := s.sensorRepo.GetSensorByType("SMOKE")
		if err == nil && smokeSensor != nil {
			s.activeBreachMu.Lock()
			s.breachLevels[smokeSensor.ID] = ""
			s.activeBreachMu.Unlock()
		}
	}

	// Jika Alert Kebocoran Air (Water Leak Detector)
	switch alert.Alert {
	case "WATER_LEAK", "WATER_LEAK_DETECTED", "WATER_DETECTED", "LEAK_DETECTED":
		log.Printf("[ALERT MQTT] 🌊 KEBOCORAN AIR TERDETEKSI DI RUANG SERVER!")

		if s.sensorService != nil {
			s.sensorService.UpdateLiveReading("Kebocoran Air", 1.0, now)
		}

		waterSensor, err := s.sensorRepo.GetSensorByType("WATER_LEAK")
		if err == nil && waterSensor != nil {
			telemetry := model.SensorTelemetry{
				ID:          uuid.New(),
				SensorID:    waterSensor.ID,
				SensorValue: 1.0,
				RecordedAt:  now,
			}
			_ = s.sensorRepo.SaveTelemetry(&telemetry)

			s.activeBreachMu.Lock()
			currentLevel := s.breachLevels[waterSensor.ID]
			s.activeBreachMu.Unlock()

			if currentLevel == "" {
				s.activeBreachMu.Lock()
				s.breachLevels[waterSensor.ID] = "CRITICAL"
				s.activeBreachMu.Unlock()

				alarm := model.Alarm{
					ID:                uuid.New(),
					SensorID:          waterSensor.ID,
					SensorTelemetryID: telemetry.ID,
					AlarmLevel:        "CRITICAL",
					Message:           utils.GenerateTelemetryMessage(waterSensor.SensorName, waterSensor.SensorType, 1.0, 0),
					Status:            "ACTIVE",
					TriggeredAt:       now,
				}
				_ = s.sensorRepo.SaveAlarm(&alarm)
				fmt.Printf("🌊 ALARM KRITIS BARU: Deteksi Kebocoran Air!\n")
				s.handleNewAlarm(waterSensor, &alarm, 1.0, "", 0, 0)
			}
		}
	case "WATER_NORMAL", "WATER_SAFE", "WATER_CLEARED":
		if s.sensorService != nil {
			s.sensorService.UpdateLiveReading("Kebocoran Air", 0.0, now)
		}
		waterSensor, err := s.sensorRepo.GetSensorByType("WATER_LEAK")
		if err == nil && waterSensor != nil {
			s.activeBreachMu.Lock()
			s.breachLevels[waterSensor.ID] = ""
			s.activeBreachMu.Unlock()
		}
	}
}

// handleNewAlarm mengelola pengiriman notifikasi Telegram dan pembuatan Helpdesk Ticket untuk alarm baru
func (s *MQTTSubscriber) handleNewAlarm(sensor *model.Sensor, alarm *model.Alarm, value float64, unit string, minVal, maxVal float64) {
	ticketNumber := ""

	// Hanya level CRITICAL dan EMERGENCY yang dibuatkan tiket Helpdesk
	if alarm.AlarmLevel == "CRITICAL" || alarm.AlarmLevel == "EMERGENCY" {
		// Cek apakah sudah ada tiket helpdesk yang masih berstatus aktif (OPEN atau IN_PROGRESS) untuk sensor ini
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
				Status:       "OPEN",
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

	// Kirim notifikasi Telegram untuk anomali baru (WARNING, CRITICAL, EMERGENCY)
	go telegram.SendSensorAlert(sensor.SensorName, value, unit, alarm.AlarmLevel, minVal, maxVal, ticketNumber)

	// Daftarkan tiket CRITICAL / EMERGENCY ke worker pengingat berkala
	if GlobalReminderService != nil && ticketNumber != "" && (alarm.AlarmLevel == "CRITICAL" || alarm.AlarmLevel == "EMERGENCY") {
		GlobalReminderService.RegisterActiveTicket(ticketNumber, sensor.SensorName, value, unit, alarm.AlarmLevel, minVal, maxVal, alarm.TriggeredAt)
	}
}

