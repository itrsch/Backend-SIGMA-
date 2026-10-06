package service

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strconv"
	"sync"
	"time"

	"server-room-auth/internal/config"
	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"
	"server-room-auth/pkg/telegram"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/google/uuid"
)

type MQTTSubscriber struct {
	sensorRepo      *repository.SensorRepository
	sensorService   *SensorService
	client          mqtt.Client
	lastSavedMu     sync.Mutex
	lastSavedTime   map[uuid.UUID]time.Time
	saveInterval    time.Duration
	lastMotionState string
	lastVibAlertTime time.Time
	firstVibTime     time.Time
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
		saveInterval:    interval,
		lastMotionState: "STANDBY",
	}
}

// Struct penampung payload telemetri dari ESP32
type SHTData struct {
	Temp *float64 `json:"temp"`
	Hum  *float64 `json:"hum"`
}

type TelemetryPayload struct {
	Front  SHTData `json:"front"`
	Rear   SHTData `json:"rear"`
	Motion string  `json:"motion"`
	IP     string  `json:"ip"`
}

// Struct penampung payload alert dari ESP32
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
	opts.SetClientID(cfg.MQTTClientID)
	opts.SetAutoReconnect(true)
	opts.SetMaxReconnectInterval(10 * time.Second)
	opts.SetKeepAlive(60 * time.Second)
	opts.SetPingTimeout(2 * time.Second)
	opts.SetConnectTimeout(5 * time.Second)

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

// Handler pesan telemetri rutin (Suhu, Kelembaban, Status Motion)
func (s *MQTTSubscriber) handleTelemetry(client mqtt.Client, msg mqtt.Message) {
	var payload TelemetryPayload
	if err := json.Unmarshal(msg.Payload(), &payload); err != nil {
		log.Printf("[MQTT ERROR] Gagal parse JSON telemetri: %v", err)
		return
	}

	// Tampilkan log ke terminal secara live untuk sensor depan & belakang
	var tempF, tempR, humF, humR float64
	if payload.Front.Temp != nil {
		tempF = *payload.Front.Temp
	}
	if payload.Rear.Temp != nil {
		tempR = *payload.Rear.Temp
	}
	if payload.Front.Hum != nil {
		humF = *payload.Front.Hum
	}
	if payload.Rear.Hum != nil {
		humR = *payload.Rear.Hum
	}

	motionStatus := "TIDAK ADA"
	if payload.Motion != "STANDBY" {
		motionStatus = "TERDETEKSI!"
	}

	log.Printf("[MQTT TELEMETRY] Suhu (R1: %.2f°C, R2: %.2f°C) | Kelembaban (R1: %.2f%%, R2: %.2f%%) | Gerakan: %s",
		tempF, tempR, humF, humR, motionStatus)

	now := time.Now()

	// 0. Update In-Memory Live Cache agar Dashboard selalu menampilkan data real-time detik ini juga
	if s.sensorService != nil {
		if payload.Front.Temp != nil {
			s.sensorService.UpdateLiveReading("Suhu Ruangan 1", *payload.Front.Temp, now)
		}
		if payload.Rear.Temp != nil {
			s.sensorService.UpdateLiveReading("Suhu Ruangan 2", *payload.Rear.Temp, now)
		}
		if payload.Front.Hum != nil {
			s.sensorService.UpdateLiveReading("Kelembapan Ruangan 1", *payload.Front.Hum, now)
		}
		if payload.Rear.Hum != nil {
			s.sensorService.UpdateLiveReading("Kelembapan Ruangan 2", *payload.Rear.Hum, now)
		}
		if payload.Motion != "STANDBY" && payload.Motion != "" && payload.Motion != "0" {
			s.sensorService.TriggerDetection("Sensor Gerakan", now)
		} else if payload.Motion == "STANDBY" || payload.Motion == "0" {
			s.sensorService.EndDetection("Sensor Gerakan", now)
		}
	}

	// 1. Proses Suhu (Suhu Ruangan 1 & Suhu Ruangan 2) dengan sistem Time View & Emergency Bypass
	if payload.Front.Temp != nil {
		s.processSensorReading("Suhu Ruangan 1", *payload.Front.Temp, now)
	}
	if payload.Rear.Temp != nil {
		s.processSensorReading("Suhu Ruangan 2", *payload.Rear.Temp, now)
	}

	// 2. Proses Kelembapan (Kelembapan Ruangan 1 & Kelembapan Ruangan 2) dengan sistem Time View & Emergency Bypass
	if payload.Front.Hum != nil {
		s.processSensorReading("Kelembapan Ruangan 1", *payload.Front.Hum, now)
	}
	if payload.Rear.Hum != nil {
		s.processSensorReading("Kelembapan Ruangan 2", *payload.Rear.Hum, now)
	}

	// 3. Proses Motion Sensor (PIR Bosch) - catat ke database jika terjadi perubahan dari STANDBY ke GERAKAN
	s.lastSavedMu.Lock()
	currentState := payload.Motion
	shouldSaveMotion := currentState != "STANDBY" && s.lastMotionState == "STANDBY"
	if currentState != "STANDBY" {
		s.lastMotionState = currentState
	} else {
		s.lastMotionState = "STANDBY"
	}
	s.lastSavedMu.Unlock()

	// Resolusi alarm jika tidak ada gerakan
	if payload.Motion == "STANDBY" || payload.Motion == "0" {
		motionSensor, err := s.sensorRepo.GetSensorByType("MOTION")
		if err == nil && motionSensor != nil {
			activeAlarms, _ := s.sensorRepo.GetActiveAlarmsForSensor(motionSensor.ID.String())
			for _, al := range activeAlarms {
				al.Status = "RESOLVED"
				_ = s.sensorRepo.UpdateAlarm(&al)
				log.Printf("✅ [ALARM PULIH] Sensor Gerakan kembali STANDBY. Status Alarm di-RESOLVED.")
			}
		}
	}

	if shouldSaveMotion {
		motionSensor, err := s.sensorRepo.GetSensorByType("MOTION")
		if err == nil && motionSensor != nil {
			_ = s.sensorRepo.SaveTelemetry(&model.SensorTelemetry{
				ID:          uuid.New(),
				SensorID:    motionSensor.ID,
				SensorValue: 1.0,
				RecordedAt:  now,
			})
			log.Printf("🚶 [GERAKAN TERDETEKSI] Sensor Gerakan mencatat aktivitas di ruang server!")
		}
	}

	// 4. Evaluasi durasi gerakan berkelanjutan untuk memicu alarm jika melebihi ambang batas
	if payload.Motion != "STANDBY" && s.sensorService != nil {
		motionDur := s.sensorService.GetActiveDuration("Sensor Gerakan", now)
		motionSensor, err := s.sensorRepo.GetSensorByType("MOTION")
		if err == nil && motionSensor != nil {
			if motionDur >= 5.0 {
				active, _ := s.sensorRepo.HasActiveAlarm(motionSensor.ID.String(), "CRITICAL")
				if !active {
					alarm := model.Alarm{
						ID:          uuid.New(),
						SensorID:    motionSensor.ID,
						AlarmLevel:  "CRITICAL",
						Status:      "ACTIVE",
						TriggeredAt: now,
					}
					_ = s.sensorRepo.SaveAlarm(&alarm)
					log.Printf("🚨 [ALARM KRITIS] Gerakan terdeteksi berlanjut >= 5 detik (%.1f detik)!", motionDur)
					s.handleNewAlarm(motionSensor, &alarm, 1.0, "", 0, 0)
				}
			} else if motionDur >= 3.0 {
				active, _ := s.sensorRepo.HasActiveAlarm(motionSensor.ID.String(), "WARNING")
				if !active {
					_ = s.sensorRepo.SaveAlarm(&model.Alarm{
						ID:          uuid.New(),
						SensorID:    motionSensor.ID,
						AlarmLevel:  "WARNING",
						Status:      "ACTIVE",
						TriggeredAt: now,
					})
					log.Printf("⚠️ [ALARM PERINGATAN] Gerakan terdeteksi 3-4 detik (%.1f detik)!", motionDur)
				}
			}
		}
	}
}

// processSensorReading menangani logika Time View (rutin tiap interval) serta bypass darurat jika melanggar ambang batas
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

	// KASUS 1: Pelanggaran Ambang Batas (Kondisi Kritis / Darurat) -> BYPASS INTERVAL
	if breachedConfig != nil {
		active, _ := s.sensorRepo.HasActiveAlarm(sensor.ID.String(), breachedConfig.SeverityLevel)
		if !active {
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
				AlarmLevel:        breachedConfig.SeverityLevel,
				Status:            "ACTIVE",
				TriggeredAt:       now,
			}
			_ = s.sensorRepo.SaveAlarm(&alarm)

			log.Printf("🚨 [ALARM BARU] Sensor '%s' bernilai %.2f melanggar ambang batas [%.2f - %.2f] (Level: %s). Langsung disimpan ke database!",
				sensor.SensorName, val, breachedConfig.MinThreshold, breachedConfig.MaxThreshold, breachedConfig.SeverityLevel)

			unit := ""
			if sensor.SensorType == "TEMPERATURE" {
				unit = "°C"
			} else if sensor.SensorType == "HUMIDITY" {
				unit = "%RH"
			}
			s.handleNewAlarm(sensor, &alarm, val, unit, breachedConfig.MinThreshold, breachedConfig.MaxThreshold)

			s.lastSavedMu.Lock()
			s.lastSavedTime[sensor.ID] = now
			s.lastSavedMu.Unlock()
			return
		}
	} else {
		// KONDISI NORMAL: Cek apakah sebelumnya ada alarm aktif yang perlu dipulihkan
		activeAlarms, _ := s.sensorRepo.GetActiveAlarmsForSensor(sensor.ID.String())
		for _, al := range activeAlarms {
			al.Status = "RESOLVED"
			_ = s.sensorRepo.UpdateAlarm(&al)
			log.Printf("✅ [ALARM PULIH] Sensor '%s' kembali normal (%.2f). Status Alarm di-RESOLVED.", sensor.SensorName, val)
		}
	}

	// KASUS 2: Kondisi Normal -> Ikuti Time View (Jadwal snapshot per interval, misal per 4 jam)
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

// Handler pesan alert (Getaran SW-420, Motion Alert, Device Online)
func (s *MQTTSubscriber) handleAlert(client mqtt.Client, msg mqtt.Message) {
	var alert AlertPayload
	if err := json.Unmarshal(msg.Payload(), &alert); err != nil {
		log.Printf("[MQTT ERROR] Gagal parse JSON alert: %v", err)
		return
	}

	now := time.Now()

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

			telemetry := model.SensorTelemetry{
				ID:          uuid.New(),
				SensorID:    vibSensor.ID,
				SensorValue: 1.0,
				RecordedAt:  now,
			}
			_ = s.sensorRepo.SaveTelemetry(&telemetry)

			// Evaluasi alarm getaran berdasarkan durasi:
			// Normal: <= 2 detik, Peringatan: 3 - 4 detik, Kritis: >= 5 detik
			if dur >= 5.0 {
				active, _ := s.sensorRepo.HasActiveAlarm(vibSensor.ID.String(), "CRITICAL")
				if !active {
					alarm := model.Alarm{
						ID:                uuid.New(),
						SensorID:          vibSensor.ID,
						SensorTelemetryID: telemetry.ID,
						AlarmLevel:        "CRITICAL",
						Status:            "ACTIVE",
						TriggeredAt:       now,
					}
					_ = s.sensorRepo.SaveAlarm(&alarm)
					log.Printf("🚨 [ALARM KRITIS] Getaran rak intens/berkelanjutan (%.1f detik)!\n", dur)
					s.handleNewAlarm(vibSensor, &alarm, 1.0, "", 0, 0)
				}
			} else if dur >= 3.0 {
				active, _ := s.sensorRepo.HasActiveAlarm(vibSensor.ID.String(), "WARNING")
				if !active {
					alarm := model.Alarm{
						ID:                uuid.New(),
						SensorID:          vibSensor.ID,
						SensorTelemetryID: telemetry.ID,
						AlarmLevel:        "WARNING",
						Status:            "ACTIVE",
						TriggeredAt:       now,
					}
					_ = s.sensorRepo.SaveAlarm(&alarm)
					log.Printf("⚠️ [ALARM PERINGATAN] Getaran rak terdeteksi 3-4 detik (%.1f detik)!\n", dur)
				}
			} else {
				log.Printf("[ALERT MQTT] Getaran sesaat terdeteksi (%.1f detik) - Masih batas Normal (<= 2 detik)", dur)
			}
		}
	}

	// Jika Alert Gerakan (PIR Bosch)
	if alert.Alert == "MOTION_DETECTED" {
		log.Printf("[ALERT MQTT] GERAKAN TERDETEKSI DI RUANG SERVER (PIR Bosch)!")

		if s.sensorService != nil {
			s.sensorService.TriggerDetection("Sensor Gerakan", now)
		}

		motionSensor, err := s.sensorRepo.GetSensorByType("MOTION")
		if err == nil && motionSensor != nil {
			dur := 0.0
			if s.sensorService != nil {
				dur = s.sensorService.GetActiveDuration("Sensor Gerakan", now)
			}

			telemetry := model.SensorTelemetry{
				ID:          uuid.New(),
				SensorID:    motionSensor.ID,
				SensorValue: 1.0,
				RecordedAt:  now,
			}
			_ = s.sensorRepo.SaveTelemetry(&telemetry)

			if dur >= 5.0 {
				active, _ := s.sensorRepo.HasActiveAlarm(motionSensor.ID.String(), "CRITICAL")
				if !active {
					alarm := model.Alarm{
						ID:          uuid.New(),
						SensorID:    motionSensor.ID,
						AlarmLevel:  "CRITICAL",
						Status:      "ACTIVE",
						TriggeredAt: now,
					}
					_ = s.sensorRepo.SaveAlarm(&alarm)
					log.Printf("🚨 [ALARM KRITIS] Gerakan terdeteksi berlanjut >= 5 detik (%.1f detik)!\n", dur)
					s.handleNewAlarm(motionSensor, &alarm, 1.0, "", 0, 0)
				}
			} else if dur >= 3.0 {
				active, _ := s.sensorRepo.HasActiveAlarm(motionSensor.ID.String(), "WARNING")
				if !active {
					_ = s.sensorRepo.SaveAlarm(&model.Alarm{
						ID:          uuid.New(),
						SensorID:    motionSensor.ID,
						AlarmLevel:  "WARNING",
						Status:      "ACTIVE",
						TriggeredAt: now,
					})
					log.Printf("⚠️ [ALARM PERINGATAN] Gerakan terdeteksi 3-4 detik (%.1f detik)!\n", dur)
				}
			}
		}
	}

	// Jika Alert Asap (Optical Smoke Detector)
	if alert.Alert == "SMOKE_DETECTED" {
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

			active, _ := s.sensorRepo.HasActiveAlarm(smokeSensor.ID.String(), "EMERGENCY")
			if !active {
				alarm := model.Alarm{
					ID:                uuid.New(),
					SensorID:          smokeSensor.ID,
					SensorTelemetryID: telemetry.ID,
					AlarmLevel:        "EMERGENCY",
					Status:            "ACTIVE",
					TriggeredAt:       now,
				}
				_ = s.sensorRepo.SaveAlarm(&alarm)
				fmt.Printf("🔥 ALARM DARURAT BARU: Deteksi Asap Kebakaran!\n")
				s.handleNewAlarm(smokeSensor, &alarm, 1.0, "", 0, 0)
			}
		}
	}
}

// handleNewAlarm mengelola pengiriman notifikasi Telegram dan pembuatan Helpdesk Ticket untuk alarm baru
func (s *MQTTSubscriber) handleNewAlarm(sensor *model.Sensor, alarm *model.Alarm, value float64, unit string, minVal, maxVal float64) {
	ticketNumber := ""

	// Hanya level CRITICAL dan EMERGENCY yang dibuatkan tiket Helpdesk
	if alarm.AlarmLevel == "CRITICAL" || alarm.AlarmLevel == "EMERGENCY" {
		ticketNumber = fmt.Sprintf("HD-%s", time.Now().Format("20060102150405"))

		activeTicket, _ := s.sensorRepo.HasActiveTicketForAlarm(alarm.ID.String())
		if !activeTicket {
			ticket := model.HelpdeskTicket{
				ID:           uuid.New(),
				TicketNumber: ticketNumber,
				AlarmID:      alarm.ID,
				Title:        fmt.Sprintf("[%s] %s Terdeteksi - Segera Lakukan Pengecekan!", alarm.AlarmLevel, sensor.SensorName),
				Description:  fmt.Sprintf("Sistem mendeteksi anomali pada %s dengan nilai: %.2f. Harap segera ditindaklanjuti.", sensor.SensorName, value),
				Status:       "OPEN",
				CreatedAt:    time.Now(),
			}
			err := s.sensorRepo.CreateHelpdeskTicket(&ticket)
			if err != nil {
				log.Printf("Gagal membuat helpdesk ticket: %v", err)
			} else {
				log.Printf("Berhasil membuat helpdesk ticket untuk alarm %s (#%s)", alarm.ID.String(), ticketNumber)
			}
		}
	}

	// Kirim notifikasi Telegram untuk seluruh level anomali (WARNING, CRITICAL, EMERGENCY)
	go telegram.SendSensorAlert(sensor.SensorName, value, unit, alarm.AlarmLevel, minVal, maxVal, ticketNumber)
}

