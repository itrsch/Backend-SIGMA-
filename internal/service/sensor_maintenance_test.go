package service

import (
	"testing"
	"time"

	"server-room-auth/internal/model"
)

func TestIsMaintenanceTargetSensor(t *testing.T) {
	// Hanya sensor Getaran (VBR-01 Plafon, VBR-02 Rak) dan Gerakan (MOV-01) yang boleh masuk mode Maintenance
	targetCases := []struct {
		sensorType string
		sensorName string
		expected   bool
	}{
		{"Getaran", "Deteksi Getaran Plafon", true},
		{"Getaran", "Deteksi Getaran Rak", true},
		{"Gerakan", "Deteksi Gerakan", true},
		{"Suhu", "Suhu Ruang Server", false},
		{"Suhu", "Suhu Rak Server", false},
		{"Kelembapan", "Kelembapan Ruang Server", false},
		{"Kelembapan", "Kelembapan Rak Server", false},
		{"Asap", "Deteksi Asap", false},
		{"Pintu", "Pintu Ruang Server", false},
		{"Kebocoran Air", "Deteksi Kebocoran Air", false},
	}

	for _, tc := range targetCases {
		got := IsMaintenanceTargetSensor(tc.sensorType, tc.sensorName)
		if got != tc.expected {
			t.Errorf("IsMaintenanceTargetSensor(%q, %q) = %v, diharapkan %v",
				tc.sensorType, tc.sensorName, got, tc.expected)
		}
	}
}

func TestResolveVibrationSensorName(t *testing.T) {
	cases := []struct {
		location  string
		sensorPin int
		want      string
	}{
		{"plafon", 38, "Deteksi Getaran Plafon"},
		{"rak_server", 17, "Deteksi Getaran Rak"},
		{"", 38, "Deteksi Getaran Plafon"},
		{"", 17, "Deteksi Getaran Rak"},
		{"ATAS_PLAFON", 0, "Deteksi Getaran Plafon"},
		{"RAK", 0, "Deteksi Getaran Rak"},
	}

	for _, tc := range cases {
		got := resolveVibrationSensorName(tc.location, tc.sensorPin)
		if got != tc.want {
			t.Errorf("resolveVibrationSensorName(%q, %d) = %q, want %q", tc.location, tc.sensorPin, got, tc.want)
		}
	}
}

func TestSensorInMaintenanceAndLatchSuppression(t *testing.T) {
	svc := NewSensorService(nil)
	now := time.Now()

	// 1. Sebelum ada user fingerprint masuk (occupied = false)
	occupiedFalse := false
	svc.occupiedOverride = &occupiedFalse

	if svc.IsSensorInMaintenance("Getaran", "Deteksi Getaran Plafon") {
		t.Fatalf("Deteksi Getaran Plafon tidak boleh Maintenance saat tidak ada user di dalam ruang server")
	}
	if svc.IsSensorInMaintenance("Getaran", "Deteksi Getaran Rak") {
		t.Fatalf("Deteksi Getaran Rak tidak boleh Maintenance saat tidak ada user di dalam ruang server")
	}
	if svc.IsSensorInMaintenance("Gerakan", "Deteksi Gerakan") {
		t.Fatalf("Deteksi Gerakan tidak boleh Maintenance saat tidak ada user di dalam ruang server")
	}

	// Simulasikan deteksi gerakan saat ruangan kosong -> harus ter-latch Kritis
	svc.TriggerDetection("Deteksi Gerakan", now)
	val, status := svc.EvaluateDurationSensor("Deteksi Gerakan", now)
	if val != 1.0 || status != model.SeverityKritis {
		t.Fatalf("Saat ruangan kosong, deteksi gerakan harus bernilai 1.0 & Kritis, didapat val=%.1f, status=%s", val, status)
	}

	// 2. Saat user fingerprint masuk dan belum keluar (occupied = true)
	occupiedTrue := true
	svc.occupiedOverride = &occupiedTrue

	if !svc.IsSensorInMaintenance("Getaran", "Deteksi Getaran Plafon") {
		t.Errorf("Deteksi Getaran Plafon wajib berstatus Maintenance saat ada user di dalam ruang server")
	}
	if !svc.IsSensorInMaintenance("Getaran", "Deteksi Getaran Rak") {
		t.Errorf("Deteksi Getaran Rak wajib berstatus Maintenance saat ada user di dalam ruang server")
	}
	if !svc.IsSensorInMaintenance("Gerakan", "Deteksi Gerakan") {
		t.Errorf("Deteksi Gerakan wajib berstatus Maintenance saat ada user di dalam ruang server")
	}
	if svc.IsSensorInMaintenance("Suhu", "Suhu Ruang Server") {
		t.Errorf("Suhu Ruang Server tidak boleh berstatus Maintenance meskipun ada user di dalam ruang server")
	}
	if svc.IsSensorInMaintenance("Pintu", "Pintu Ruang Server") {
		t.Errorf("Pintu Ruang Server tidak boleh berstatus Maintenance meskipun ada user di dalam ruang server")
	}

	// 3. Saat IoT mengirim deteksi fisik selama Maintenance, SuppressMaintenanceSensor wajib meredam nilai ke 0.0 dan menghapus latch
	svc.SuppressMaintenanceSensor("Deteksi Gerakan", now.Add(1*time.Minute))
	reading, exists := svc.GetLiveReading("Deteksi Gerakan")
	if !exists {
		t.Fatalf("LiveReading Deteksi Gerakan harus tetap tercatat heartbeat-nya")
	}
	if reading.Value != 0.0 || reading.ActiveSince != nil || reading.LatchedStatus != "" {
		t.Errorf("SuppressMaintenanceSensor gagal meredam latch: %+v", reading)
	}

	// 4. Saat user fingerprint keluar (occupied = false), sensor tidak boleh membawa sisa latch palsu
	svc.occupiedOverride = &occupiedFalse
	valAfterExit, statusAfterExit := svc.EvaluateDurationSensor("Deteksi Gerakan", now.Add(2*time.Minute))
	if valAfterExit != 0.0 || statusAfterExit != model.SeverityNormal {
		t.Errorf("Setelah fingerprint keluar, sensor harus kembali ke Normal (0.0), didapat val=%.1f, status=%s",
			valAfterExit, statusAfterExit)
	}

	// 5. Jika setelah user keluar terjadi gerakan baru, sensor wajib langsung mendeteksi Kritis kembali
	tAfterExit := now.Add(3 * time.Minute)
	svc.TriggerDetection("Deteksi Gerakan", tAfterExit)
	valNew, statusNew := svc.EvaluateDurationSensor("Deteksi Gerakan", tAfterExit)
	if valNew != 1.0 || statusNew != model.SeverityKritis {
		t.Errorf("Deteksi gerakan setelah user keluar harus kembali memicu Kritis (1.0), didapat val=%.1f, status=%s",
			valNew, statusNew)
	}
}

func TestServerAccessAutoTimeoutConstantAndNilSafeReaper(t *testing.T) {
	if model.ServerAccessAutoTimeoutHours != 8 {
		t.Errorf("ServerAccessAutoTimeoutHours diharapkan 8 jam, didapat: %d", model.ServerAccessAutoTimeoutHours)
	}

	accessSvc := NewServerAccessService(nil)
	closed, err := accessSvc.ReapExpiredAccessSessions()
	if err != nil || closed != 0 {
		t.Errorf("ReapExpiredAccessSessions nil-safe gagal: closed=%d, err=%v", closed, err)
	}
}

func TestESP32S3PayloadParsingAndHeartbeat(t *testing.T) {
	// 1. Verifikasi seluruh nilai string biner dari firmware ESP32-S3
	cases := []struct {
		raw      interface{}
		expected float64
	}{
		{"SMOKE_DETECTED", 1.0},
		{"SMOKE_CLEARED", 0.0},
		{"LEAK", 1.0},
		{"WATER_LEAK_DETECTED", 1.0},
		{"WATER_LEAK_CLEARED", 0.0},
		{"ACTIVE", 1.0},
		{"STANDBY", 0.0},
		{"OPEN", 1.0},
		{"CLOSED", 0.0},
		{"NORMAL", 0.0},
	}

	for _, tc := range cases {
		val, ok := parseBinarySensorValue(tc.raw)
		if !ok || val != tc.expected {
			t.Errorf("parseBinarySensorValue(%v) = (%v, %v), diharapkan (%v, true)", tc.raw, val, ok, tc.expected)
		}
	}

	// 2. Verifikasi EndDetection menjaga heartbeat UpdatedAt tetap Online meskipun sensor tidak sedang aktif (CLOSED / STANDBY)
	svc := NewSensorService(nil)
	now := time.Now()
	svc.EndDetection("Pintu Ruang Server", now)
	svc.EndDetection("Deteksi Gerakan", now)
	svc.EndDetection("Deteksi Getaran Plafon", now)
	svc.EndDetection("Deteksi Getaran Rak", now)

	for _, name := range []string{"Pintu Ruang Server", "Deteksi Gerakan", "Deteksi Getaran Plafon", "Deteksi Getaran Rak"} {
		reading, exists := svc.GetLiveReading(name)
		if !exists {
			t.Fatalf("Heartbeat %s harus tersimpan di liveData saat EndDetection dipanggil", name)
		}
		if reading.Value != 0.0 || !reading.UpdatedAt.Equal(now) {
			t.Errorf("LiveReading %s tidak sesuai: %+v", name, reading)
		}
	}

	// 3. Verifikasi pintu dibuka sebentar (< 5 menit) lalu ditutup langsung kembali ke 0.0 (Tertutup)
	svc.TriggerDetection("Pintu Ruang Server", now)
	if !svc.IsDetectionActive("Pintu Ruang Server", now.Add(2*time.Second)) {
		t.Errorf("Pintu Ruang Server harus terdeteksi aktif dalam window")
	}
	openReading, _ := svc.GetLiveReading("Pintu Ruang Server")
	if openReading.Value != 1.0 || openReading.LatchedStatus != model.SeverityPeringatan {
		t.Errorf("Pintu saat terbuka harus bernilai 1.0 dan status Peringatan real-time, didapat: %+v", openReading)
	}

	svc.EndDetection("Pintu Ruang Server", now.Add(10*time.Second))
	doorReading, _ := svc.GetLiveReading("Pintu Ruang Server")
	if doorReading.Value != 0.0 || doorReading.LatchedStatus != "" {
		t.Errorf("Pintu yang dibuka < 5 menit lalu ditutup harus langsung bernilai 0.0 tanpa latch: %+v", doorReading)
	}

	// 4. Verifikasi aturan pencatatan database/alarm tetap menunggu 5 menit (300 detik)
	pintuConfigs := []model.SensorConfiguration{
		{SeverityLevel: model.SeverityNormal, MinThreshold: 0, MaxThreshold: 4},
		{SeverityLevel: model.SeverityPeringatan, MinThreshold: 5, MaxThreshold: 100},
	}
	// Terbuka 30 detik (< 5 menit) -> pencatatan database tetap Normal (tidak ada alarm/tiket/telegram)
	statShort, _, _ := EvaluateSensorWithConfigs("Pintu", 1.0, 30.0, pintuConfigs)
	if statShort != model.SeverityNormal {
		t.Errorf("Pencatatan pintu terbuka < 5 menit harus Normal, didapat: %s", statShort)
	}
	// Terbuka 310 detik (>= 5 menit) -> pencatatan database baru Peringatan
	statLong, _, _ := EvaluateSensorWithConfigs("Pintu", 1.0, 310.0, pintuConfigs)
	if statLong != model.SeverityPeringatan {
		t.Errorf("Pencatatan pintu terbuka >= 5 menit harus Peringatan, didapat: %s", statLong)
	}
}
