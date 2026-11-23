package service

import (
	"testing"
	"time"

	"server-room-auth/internal/model"
)

func TestIsMaintenanceTargetSensor(t *testing.T) {
	// Hanya sensor Getaran (VBR-01) dan Gerakan (MOV-01) yang boleh masuk mode Maintenance
	targetCases := []struct {
		sensorType string
		sensorName string
		expected   bool
	}{
		{"Getaran", "Deteksi Getaran", true},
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

func TestSensorInMaintenanceAndLatchSuppression(t *testing.T) {
	svc := NewSensorService(nil)
	now := time.Now()

	// 1. Sebelum ada user fingerprint masuk (occupied = false)
	occupiedFalse := false
	svc.occupiedOverride = &occupiedFalse

	if svc.IsSensorInMaintenance("Getaran", "Deteksi Getaran") {
		t.Fatalf("Deteksi Getaran tidak boleh Maintenance saat tidak ada user di dalam ruang server")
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

	if !svc.IsSensorInMaintenance("Getaran", "Deteksi Getaran") {
		t.Errorf("Deteksi Getaran wajib berstatus Maintenance saat ada user di dalam ruang server")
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
