package service

import (
	"testing"
	"time"

	"server-room-auth/internal/model"
)

type mockMQTTMsg struct {
	topic   string
	payload []byte
}

func (m mockMQTTMsg) Duplicate() bool   { return false }
func (m mockMQTTMsg) Qos() byte         { return 0 }
func (m mockMQTTMsg) Retained() bool    { return false }
func (m mockMQTTMsg) Topic() string     { return m.topic }
func (m mockMQTTMsg) MessageID() uint16 { return 0 }
func (m mockMQTTMsg) Payload() []byte   { return m.payload }
func (m mockMQTTMsg) Ack()              {}

func TestIsPSU12VDependentSensor(t *testing.T) {
	cases := []struct {
		sensorType string
		sensorName string
		expected   bool
	}{
		{"Asap", "Deteksi Asap", true},
		{"Gerakan", "Deteksi Gerakan", true},
		{"Kebocoran Air", "Deteksi Kebocoran Air", true},
		{"Suhu", "Suhu Ruang Server", false},
		{"Suhu", "Suhu Rak Server", false},
		{"Kelembapan", "Kelembapan Ruang Server", false},
		{"Kelembapan", "Kelembapan Rak Server", false},
		{"Pintu", "Pintu Ruang Server", false},
		{"Getaran", "Deteksi Getaran Plafon", false},
		{"Getaran", "Deteksi Getaran Rak", false},
	}

	for _, tc := range cases {
		if got := IsPSU12VDependentSensor(tc.sensorType, tc.sensorName); got != tc.expected {
			t.Errorf("IsPSU12VDependentSensor(%q, %q) = %v, diharapkan %v", tc.sensorType, tc.sensorName, got, tc.expected)
		}
	}
}

func TestSensorService_PSU12VLost_ClearsLatchAndOverridesMaintenance(t *testing.T) {
	svc := NewSensorService(nil)
	now := time.Now()

	// Simulasikan latch aktif pada Asap, Gerakan & Kebocoran Air sebelum PSU 12V mati
	svc.UpdateLiveReading("Deteksi Asap", 1.0, now)
	svc.TriggerDetection("Deteksi Gerakan", now)
	svc.UpdateLiveReading("Deteksi Kebocoran Air", 1.0, now)

	// Simulasikan ada petugas di dalam ruangan (mode Maintenance aktif)
	occupied := true
	svc.occupiedOverride = &occupied

	svc.SetPSU12VLost(true)

	if !svc.IsPSU12VLost() {
		t.Fatalf("IsPSU12VLost harus true setelah SetPSU12VLost(true)")
	}
	if !svc.IsSensorPSU12VOffline("Asap", "Deteksi Asap") {
		t.Errorf("Deteksi Asap harus Offline saat PSU 12V mati")
	}
	if !svc.IsSensorPSU12VOffline("Gerakan", "Deteksi Gerakan") {
		t.Errorf("Deteksi Gerakan harus Offline saat PSU 12V mati meski mode Maintenance aktif")
	}
	if !svc.IsSensorPSU12VOffline("Kebocoran Air", "Deteksi Kebocoran Air") {
		t.Errorf("Deteksi Kebocoran Air harus Offline saat PSU 12V mati")
	}
	if svc.IsSensorPSU12VOffline("Getaran", "Deteksi Getaran Plafon") {
		t.Errorf("Deteksi Getaran Plafon tidak boleh terdampak PSU 12V mati")
	}

	for _, name := range []string{"Deteksi Asap", "Deteksi Gerakan", "Deteksi Kebocoran Air"} {
		reading, exists := svc.GetLiveReading(name)
		if !exists {
			t.Fatalf("reading %s harus ada di liveData", name)
		}
		if reading.Value != 0.0 || reading.ActiveSince != nil || reading.LatchedStatus != "" {
			t.Errorf("latch %s harus bersih saat PSU 12V mati, didapat: %+v", name, reading)
		}
	}

	// Pulihkan PSU 12V
	svc.SetPSU12VLost(false)
	if svc.IsPSU12VLost() {
		t.Fatalf("IsPSU12VLost harus false setelah SetPSU12VLost(false)")
	}
	if svc.IsSensorPSU12VOffline("Asap", "Deteksi Asap") ||
		svc.IsSensorPSU12VOffline("Gerakan", "Deteksi Gerakan") ||
		svc.IsSensorPSU12VOffline("Kebocoran Air", "Deteksi Kebocoran Air") {
		t.Errorf("sensor tidak boleh lagi berstatus PSU 12V offline setelah pulih")
	}
}

func TestMQTTSubscriber_PSU12VLostAndRestored_SuppressesTelemetryAndAlerts(t *testing.T) {
	sensorSvc := NewSensorService(nil)
	sub := NewMQTTSubscriber(nil, sensorSvc)

	// 1. Terima alert PSU_12V_LOST
	sub.handleAlert(nil, mockMQTTMsg{
		topic:   "server_room/alerts",
		payload: []byte(`{"alert":"PSU_12V_LOST","severity":"WARNING"}`),
	})

	if !sensorSvc.IsPSU12VLost() {
		t.Fatalf("PSU 12V harus berstatus lost setelah menerima PSU_12V_LOST")
	}
	if !sensorSvc.IsDeviceOnline(time.Now()) {
		t.Fatalf("perangkat ESP32 harus tetap dianggap online saat menerima alert PSU_12V_LOST")
	}

	// 2. Telemetri rutin selama PSU_12V_LOST: sensor lain tetap terupdate, Asap, Gerakan & Kebocoran Air diredam
	sub.handleTelemetry(nil, mockMQTTMsg{
		topic:   "server_room/telemetry",
		payload: []byte(`{"RuangServer":{"temp":24.5,"hum":50.0},"smoke":"NORMAL","motion":"STANDBY","water_leak":"DRY","door":"CLOSED"}`),
	})

	if !sensorSvc.IsPSU12VLost() {
		t.Fatalf("telemetri rutin tidak boleh mengubah status PSU 12V lost")
	}
	tempReading, ok := sensorSvc.GetLiveReading("Suhu Ruang Server")
	if !ok || tempReading.Value != 24.5 {
		t.Errorf("Suhu Ruang Server harus tetap terupdate normal (24.5), didapat: %+v (ok=%v)", tempReading, ok)
	}
	if _, exists := sensorSvc.GetLiveReading("Deteksi Asap"); exists {
		t.Errorf("Deteksi Asap tidak boleh diupdate dari telemetri selama PSU_12V_LOST")
	}
	if _, exists := sensorSvc.GetLiveReading("Deteksi Gerakan"); exists {
		t.Errorf("Deteksi Gerakan tidak boleh diupdate dari telemetri selama PSU_12V_LOST")
	}
	if _, exists := sensorSvc.GetLiveReading("Deteksi Kebocoran Air"); exists {
		t.Errorf("Deteksi Kebocoran Air tidak boleh diupdate dari telemetri selama PSU_12V_LOST")
	}

	// 3. Alert SMOKE_DETECTED, MOTION_DETECTED & WATER_LEAK_DETECTED selama PSU_12V_LOST wajib diabaikan
	sub.handleAlert(nil, mockMQTTMsg{
		topic:   "server_room/alerts",
		payload: []byte(`{"alert":"SMOKE_DETECTED","severity":"CRITICAL"}`),
	})
	sub.handleAlert(nil, mockMQTTMsg{
		topic:   "server_room/alerts",
		payload: []byte(`{"alert":"MOTION_DETECTED","severity":"CRITICAL"}`),
	})
	sub.handleAlert(nil, mockMQTTMsg{
		topic:   "server_room/alerts",
		payload: []byte(`{"alert":"WATER_LEAK_DETECTED","severity":"CRITICAL"}`),
	})

	if _, exists := sensorSvc.GetLiveReading("Deteksi Asap"); exists {
		t.Errorf("SMOKE_DETECTED harus diabaikan selama PSU_12V_LOST")
	}
	if _, exists := sensorSvc.GetLiveReading("Deteksi Gerakan"); exists {
		t.Errorf("MOTION_DETECTED harus diabaikan selama PSU_12V_LOST")
	}
	if _, exists := sensorSvc.GetLiveReading("Deteksi Kebocoran Air"); exists {
		t.Errorf("WATER_LEAK_DETECTED harus diabaikan selama PSU_12V_LOST")
	}

	// 4. Terima alert PSU_12V_RESTORED -> ketiga sensor kembali normal
	sub.handleAlert(nil, mockMQTTMsg{
		topic:   "server_room/alerts",
		payload: []byte(`{"alert":"PSU_12V_RESTORED","severity":"INFO"}`),
	})

	if sensorSvc.IsPSU12VLost() {
		t.Fatalf("PSU 12V harus kembali normal setelah menerima PSU_12V_RESTORED")
	}
	smokeReading, ok := sensorSvc.GetLiveReading("Deteksi Asap")
	if !ok || smokeReading.Value != 0.0 {
		t.Errorf("Deteksi Asap harus kembali bernilai 0.0 setelah PSU_12V_RESTORED, didapat: %+v (ok=%v)", smokeReading, ok)
	}
	motionReading, ok := sensorSvc.GetLiveReading("Deteksi Gerakan")
	if !ok || motionReading.Value != 0.0 {
		t.Errorf("Deteksi Gerakan harus kembali bernilai 0.0 setelah PSU_12V_RESTORED, didapat: %+v (ok=%v)", motionReading, ok)
	}
	waterReading, ok := sensorSvc.GetLiveReading("Deteksi Kebocoran Air")
	if !ok || waterReading.Value != 0.0 {
		t.Errorf("Deteksi Kebocoran Air harus kembali bernilai 0.0 setelah PSU_12V_RESTORED, didapat: %+v (ok=%v)", waterReading, ok)
	}

	// 5. Setelah pulih, SMOKE_DETECTED & WATER_LEAK_DETECTED harus kembali berfungsi normal
	sub.handleAlert(nil, mockMQTTMsg{
		topic:   "server_room/alerts",
		payload: []byte(`{"alert":"SMOKE_DETECTED","severity":"CRITICAL"}`),
	})
	smokeAfterRestore, ok := sensorSvc.GetLiveReading("Deteksi Asap")
	if !ok || smokeAfterRestore.Value != 1.0 || smokeAfterRestore.LatchedStatus != model.SeverityKritis {
		t.Errorf("Deteksi Asap harus kembali mendeteksi Kritis setelah PSU pulih, didapat: %+v (ok=%v)", smokeAfterRestore, ok)
	}
	sub.handleAlert(nil, mockMQTTMsg{
		topic:   "server_room/alerts",
		payload: []byte(`{"alert":"WATER_LEAK_DETECTED","severity":"CRITICAL"}`),
	})
	waterAfterRestore, ok := sensorSvc.GetLiveReading("Deteksi Kebocoran Air")
	if !ok || waterAfterRestore.Value != 1.0 || waterAfterRestore.LatchedStatus != model.SeverityKritis {
		t.Errorf("Deteksi Kebocoran Air harus kembali mendeteksi Kritis setelah PSU pulih, didapat: %+v (ok=%v)", waterAfterRestore, ok)
	}
}

func TestMQTTSubscriber_PSU12VResetAfterFullDeviceOffline(t *testing.T) {
	sensorSvc := NewSensorService(nil)
	sub := NewMQTTSubscriber(nil, sensorSvc)
	sub.onOfflineHook = func(now time.Time) {}

	sub.handleAlert(nil, mockMQTTMsg{
		topic:   "server_room/alerts",
		payload: []byte(`{"alert":"PSU_12V_LOST","severity":"WARNING"}`),
	})
	if !sensorSvc.IsPSU12VLost() {
		t.Fatalf("PSU 12V harus lost sebelum DEVICE_OFFLINE")
	}

	// ESP32 ikut mati total
	sub.handleAlert(nil, mockMQTTMsg{
		topic:   "server_room/alerts",
		payload: []byte(`{"event":"DEVICE_OFFLINE","device":"esp32-s3"}`),
	})

	// ESP32 menyala kembali setelah listrik pulih
	sub.markDeviceOnline(time.Now())
	if sensorSvc.IsPSU12VLost() {
		t.Fatalf("flag PSU 12V lost harus direset saat ESP32 pulih dari offline total")
	}
}
