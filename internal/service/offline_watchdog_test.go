package service

import (
	"testing"
	"time"

	"server-room-auth/internal/model"

	"github.com/google/uuid"
)

func TestSensorService_IsDeviceOnline_30SecondTimeout(t *testing.T) {
	svc := NewSensorService(nil)
	t0 := time.Date(2026, 12, 1, 13, 0, 0, 0, time.UTC)

	if svc.IsDeviceOnline(t0) {
		t.Fatalf("harus offline saat belum pernah ada heartbeat")
	}

	svc.RecordDeviceHeartbeat(t0)

	if !svc.IsDeviceOnline(t0.Add(29 * time.Second)) {
		t.Fatalf("harus online pada detik ke-29")
	}
	if !svc.IsDeviceOnline(t0.Add(30 * time.Second)) {
		t.Fatalf("harus tetap online tepat pada batas 30 detik")
	}
	if svc.IsDeviceOnline(t0.Add(31 * time.Second)) {
		t.Fatalf("harus offline setelah melewati 30 detik tanpa data")
	}
}

func TestMQTTSubscriber_CheckOfflineWatchdog_EdgeTriggeredNoSpam(t *testing.T) {
	sensorSvc := NewSensorService(nil)
	sub := NewMQTTSubscriber(nil, sensorSvc)

	offlineCalls := 0
	sub.onOfflineHook = func(now time.Time) {
		offlineCalls++
	}

	t0 := time.Date(2026, 12, 1, 13, 0, 0, 0, time.UTC)

	// Cold boot tanpa heartbeat: tidak boleh mencatat offline palsu
	if sub.CheckOfflineWatchdog(t0) {
		t.Fatalf("watchdog tidak boleh terpicu saat cold boot tanpa heartbeat")
	}
	if offlineCalls != 0 {
		t.Fatalf("offlineCalls harus 0 saat cold boot, dapat %d", offlineCalls)
	}

	// Perangkat mulai mengirim data (Online)
	sub.markDeviceOnline(t0)

	// Masih dalam batas 30 detik -> Online
	if sub.CheckOfflineWatchdog(t0.Add(25 * time.Second)) {
		t.Fatalf("watchdog tidak boleh terpicu pada detik ke-25")
	}

	// Melewati 30 detik -> terpicu tepat 1x
	if !sub.CheckOfflineWatchdog(t0.Add(31 * time.Second)) {
		t.Fatalf("watchdog harus terpicu pada detik ke-31")
	}
	if offlineCalls != 1 {
		t.Fatalf("offlineCalls harus 1, dapat %d", offlineCalls)
	}

	// Tetap offline -> tidak boleh spam pencatatan ulang
	if sub.CheckOfflineWatchdog(t0.Add(60 * time.Second)) {
		t.Fatalf("watchdog tidak boleh mencatat ulang saat masih offline")
	}
	if sub.CheckOfflineWatchdog(t0.Add(120 * time.Second)) {
		t.Fatalf("watchdog tidak boleh mencatat ulang pada detik ke-120")
	}
	if offlineCalls != 1 {
		t.Fatalf("offlineCalls harus tetap 1, dapat %d", offlineCalls)
	}

	// Perangkat pulih kembali online
	sub.markDeviceOnline(t0.Add(150 * time.Second))
	if sub.CheckOfflineWatchdog(t0.Add(170 * time.Second)) {
		t.Fatalf("watchdog tidak boleh terpicu setelah perangkat kembali online")
	}

	// Perangkat putus lagi > 30 detik -> tercatat 1x untuk insiden putus kedua
	if !sub.CheckOfflineWatchdog(t0.Add(185 * time.Second)) {
		t.Fatalf("watchdog harus terpicu lagi untuk insiden putus baru")
	}
	if offlineCalls != 2 {
		t.Fatalf("offlineCalls harus 2, dapat %d", offlineCalls)
	}
}

func TestIsEventOnlySensorType(t *testing.T) {
	analogTypes := []string{"Suhu", "Kelembapan"}
	for _, st := range analogTypes {
		if isEventOnlySensorType(st) {
			t.Errorf("sensor analog %q tidak boleh dianggap event-only", st)
		}
	}

	eventTypes := []string{"Asap", "Kebocoran Air", "Pintu", "Gerakan", "Getaran"}
	for _, st := range eventTypes {
		if !isEventOnlySensorType(st) {
			t.Errorf("sensor biner/event %q harus dianggap event-only", st)
		}
	}
}

func TestShouldRecordOffline_PreventsConsecutiveDuplicateOffline(t *testing.T) {
	sub := NewMQTTSubscriber(nil, NewSensorService(nil))
	sensorID := uuid.New()

	// Awalnya belum Offline -> boleh dicatat Offline
	if !sub.shouldRecordOffline(sensorID) {
		t.Fatalf("sensor yang belum berstatus Offline harus boleh dicatat Offline")
	}

	// Setelah status tercatat Offline -> wajib ditolak agar tidak ada 2 baris Offline bersebelahan
	sub.sensorStatus[sensorID] = model.DeviceStatusOffline
	if sub.shouldRecordOffline(sensorID) {
		t.Fatalf("sensor yang status terakhirnya sudah Offline tidak boleh dicatat Offline lagi")
	}

	// Setelah sensor pulih kembali ke Normal -> baru boleh dicatat Offline lagi pada pemutusan berikutnya
	sub.sensorStatus[sensorID] = model.SeverityNormal
	if !sub.shouldRecordOffline(sensorID) {
		t.Fatalf("sensor yang sudah pulih Normal harus boleh dicatat Offline lagi jika putus kembali")
	}
}
