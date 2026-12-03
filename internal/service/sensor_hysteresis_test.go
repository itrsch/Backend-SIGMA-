package service

import (
	"testing"
	"time"

	"server-room-auth/internal/model"

	"github.com/google/uuid"
)

func testDefaultTempConfigs() []model.SensorConfiguration {
	return []model.SensorConfiguration{
		{MinThreshold: 0, MaxThreshold: 26, SeverityLevel: model.SeverityNormal},
		{MinThreshold: 27, MaxThreshold: 29, SeverityLevel: model.SeverityPeringatan},
		{MinThreshold: 30, MaxThreshold: 100, SeverityLevel: model.SeverityKritis},
	}
}

func testDefaultHumidityConfigs() []model.SensorConfiguration {
	return []model.SensorConfiguration{
		{MinThreshold: 0, MaxThreshold: 29, SeverityLevel: model.SeverityKritis},
		{MinThreshold: 30, MaxThreshold: 39, SeverityLevel: model.SeverityPeringatan},
		{MinThreshold: 40, MaxThreshold: 60, SeverityLevel: model.SeverityNormal},
		{MinThreshold: 61, MaxThreshold: 70, SeverityLevel: model.SeverityPeringatan},
		{MinThreshold: 71, MaxThreshold: 100, SeverityLevel: model.SeverityKritis},
	}
}

func TestHysteresis_TemperatureBoundaryFlappingAndCritical(t *testing.T) {
	cfgs := testDefaultTempConfigs()

	// Normal -> Peringatan harus instan pada 27.0°C
	status, _, _ := EvaluateSensorWithHysteresis("Suhu", 27.0, 0, cfgs, model.SeverityNormal)
	if status != model.SeverityPeringatan {
		t.Fatalf("27.0°C dari Normal diharapkan Peringatan, didapat %s", status)
	}

	// Osilasi tipis di bawah 27.0°C (26.9..26.6°C) tetap ditahan Peringatan (deadband 0.5°C)
	for _, v := range []float64{26.9, 26.8, 26.7, 26.6} {
		status, _, _ = EvaluateSensorWithHysteresis("Suhu", v, 0, cfgs, model.SeverityPeringatan)
		if status != model.SeverityPeringatan {
			t.Errorf("%.1f°C dari Peringatan seharusnya tetap ditahan Peringatan, didapat %s", v, status)
		}
	}

	// Turun melewati deadband (<= 26.5°C) baru turun ke Normal
	for _, v := range []float64{26.5, 26.4, 25.0} {
		status, _, _ = EvaluateSensorWithHysteresis("Suhu", v, 0, cfgs, model.SeverityPeringatan)
		if status != model.SeverityNormal {
			t.Errorf("%.1f°C dari Peringatan diharapkan Normal, didapat %s", v, status)
		}
	}

	// Eskalasi Peringatan -> Kritis harus instan pada 30.0°C
	status, _, _ = EvaluateSensorWithHysteresis("Suhu", 30.0, 0, cfgs, model.SeverityPeringatan)
	if status != model.SeverityKritis {
		t.Fatalf("30.0°C dari Peringatan diharapkan Kritis, didapat %s", status)
	}

	// Osilasi tipis di bawah 30.0°C (29.9..29.6°C) tetap ditahan Kritis
	for _, v := range []float64{29.9, 29.8, 29.6} {
		status, _, _ = EvaluateSensorWithHysteresis("Suhu", v, 0, cfgs, model.SeverityKritis)
		if status != model.SeverityKritis {
			t.Errorf("%.1f°C dari Kritis seharusnya tetap Kritis, didapat %s", v, status)
		}
	}

	// Turun <= 29.5°C baru turun ke Peringatan; turun <= 26.5°C langsung ke Normal
	status, _, _ = EvaluateSensorWithHysteresis("Suhu", 29.5, 0, cfgs, model.SeverityKritis)
	if status != model.SeverityPeringatan {
		t.Errorf("29.5°C dari Kritis diharapkan Peringatan, didapat %s", status)
	}
	status, _, _ = EvaluateSensorWithHysteresis("Suhu", 26.8, 0, cfgs, model.SeverityKritis)
	if status != model.SeverityPeringatan {
		t.Errorf("26.8°C dari Kritis masih di dalam deadband Peringatan, diharapkan Peringatan, didapat %s", status)
	}
	status, _, _ = EvaluateSensorWithHysteresis("Suhu", 26.5, 0, cfgs, model.SeverityKritis)
	if status != model.SeverityNormal {
		t.Errorf("26.5°C dari Kritis diharapkan Normal, didapat %s", status)
	}
}

func TestHysteresis_HumidityBothSides(t *testing.T) {
	cfgs := testDefaultHumidityConfigs()

	// Batas atas: Peringatan di 61%, tetap ditahan di 60.5% & 59.5%, pulih di <= 59%
	if st, _, _ := EvaluateSensorWithHysteresis("Kelembapan", 61.0, 0, cfgs, model.SeverityNormal); st != model.SeverityPeringatan {
		t.Fatalf("61%% dari Normal diharapkan Peringatan, didapat %s", st)
	}
	if st, _, _ := EvaluateSensorWithHysteresis("Kelembapan", 60.0, 0, cfgs, model.SeverityPeringatan); st != model.SeverityPeringatan {
		t.Errorf("60%% dari Peringatan atas seharusnya tetap Peringatan, didapat %s", st)
	}
	if st, _, _ := EvaluateSensorWithHysteresis("Kelembapan", 59.0, 0, cfgs, model.SeverityPeringatan); st != model.SeverityNormal {
		t.Errorf("59%% dari Peringatan atas diharapkan Normal, didapat %s", st)
	}

	// Batas bawah: Peringatan di 39%, tetap ditahan di 40.5% & 41.5%, pulih di >= 42%
	if st, _, _ := EvaluateSensorWithHysteresis("Kelembapan", 39.0, 0, cfgs, model.SeverityNormal); st != model.SeverityPeringatan {
		t.Fatalf("39%% dari Normal diharapkan Peringatan, didapat %s", st)
	}
	if st, _, _ := EvaluateSensorWithHysteresis("Kelembapan", 41.0, 0, cfgs, model.SeverityPeringatan); st != model.SeverityPeringatan {
		t.Errorf("41%% dari Peringatan bawah seharusnya tetap Peringatan, didapat %s", st)
	}
	if st, _, _ := EvaluateSensorWithHysteresis("Kelembapan", 42.0, 0, cfgs, model.SeverityPeringatan); st != model.SeverityNormal {
		t.Errorf("42%% dari Peringatan bawah diharapkan Normal, didapat %s", st)
	}

	// Kritis atas & bawah tetap ditahan deadband 2%
	if st, _, _ := EvaluateSensorWithHysteresis("Kelembapan", 70.0, 0, cfgs, model.SeverityKritis); st != model.SeverityKritis {
		t.Errorf("70%% dari Kritis atas seharusnya tetap Kritis, didapat %s", st)
	}
	if st, _, _ := EvaluateSensorWithHysteresis("Kelembapan", 69.0, 0, cfgs, model.SeverityKritis); st != model.SeverityPeringatan {
		t.Errorf("69%% dari Kritis atas diharapkan Peringatan, didapat %s", st)
	}
	if st, _, _ := EvaluateSensorWithHysteresis("Kelembapan", 31.0, 0, cfgs, model.SeverityKritis); st != model.SeverityKritis {
		t.Errorf("31%% dari Kritis bawah seharusnya tetap Kritis, didapat %s", st)
	}
	if st, _, _ := EvaluateSensorWithHysteresis("Kelembapan", 32.0, 0, cfgs, model.SeverityKritis); st != model.SeverityPeringatan {
		t.Errorf("32%% dari Kritis bawah diharapkan Peringatan, didapat %s", st)
	}
}

func TestRecoveryDwell_ResetOnBounceAndConfirmAfterTwoMinutes(t *testing.T) {
	sub := NewMQTTSubscriber(nil, nil)
	sub.recoveryDwell = 2 * time.Minute
	sensorID := uuid.New()
	t0 := time.Date(2026, 12, 3, 14, 0, 0, 0, time.UTC)

	// Mulai masuk zona pulih bersih di t=00:00 -> harus ditahan
	if sub.shouldConfirmAnalogRecovery(sensorID, "Suhu", model.SeverityPeringatan, model.SeverityNormal, t0) {
		t.Fatalf("pemulihan di detik ke-0 seharusnya belum terkonfirmasi")
	}

	// 13 detik sebelum 2 menit (t=01:47) masih ditahan
	if sub.shouldConfirmAnalogRecovery(sensorID, "Suhu", model.SeverityPeringatan, model.SeverityNormal, t0.Add(107*time.Second)) {
		t.Fatalf("pemulihan di detik ke-107 seharusnya masih ditahan")
	}

	// Tiba-tiba suhu naik kembali ke Peringatan di t=01:48 -> timer harus reset!
	if !sub.shouldConfirmAnalogRecovery(sensorID, "Suhu", model.SeverityPeringatan, model.SeverityPeringatan, t0.Add(108*time.Second)) {
		t.Fatalf("status tetap Peringatan tidak boleh ditahan oleh dwell pemulihan")
	}

	// Turun lagi ke Normal di t=01:55 -> hitungan 2 menit wajib dimulai ulang dari 01:55
	tRetry := t0.Add(115 * time.Second)
	if sub.shouldConfirmAnalogRecovery(sensorID, "Suhu", model.SeverityPeringatan, model.SeverityNormal, tRetry) {
		t.Fatalf("setelah reset, timer 2 menit harus mulai dari awal")
	}

	// Pada t=03:54 (119 detik sejak tRetry) masih ditahan
	if sub.shouldConfirmAnalogRecovery(sensorID, "Suhu", model.SeverityPeringatan, model.SeverityNormal, tRetry.Add(119*time.Second)) {
		t.Fatalf("119 detik setelah tRetry seharusnya belum terkonfirmasi")
	}

	// Pada t=03:55 (genap 120 detik sejak tRetry) baru terkonfirmasi pulih Normal
	if !sub.shouldConfirmAnalogRecovery(sensorID, "Suhu", model.SeverityPeringatan, model.SeverityNormal, tRetry.Add(120*time.Second)) {
		t.Fatalf("genap 120 detik stabil seharusnya terkonfirmasi pulih Normal")
	}
}

func TestRecoveryDwell_AppliesToCriticalAndSkipsOfflineOrBinary(t *testing.T) {
	sub := NewMQTTSubscriber(nil, nil)
	sub.recoveryDwell = 2 * time.Minute
	t0 := time.Date(2026, 12, 3, 14, 0, 0, 0, time.UTC)

	// Kritis -> Normal pada Suhu juga wajib menunggu dwell 2 menit
	tempID := uuid.New()
	if sub.shouldConfirmAnalogRecovery(tempID, "Suhu", model.SeverityKritis, model.SeverityNormal, t0) {
		t.Errorf("pemulihan dari Kritis ke Normal seharusnya menunggu dwell 2 menit")
	}
	if !sub.shouldConfirmAnalogRecovery(tempID, "Suhu", model.SeverityKritis, model.SeverityNormal, t0.Add(2*time.Minute)) {
		t.Errorf("pemulihan dari Kritis ke Normal seharusnya terkonfirmasi setelah 2 menit")
	}

	// Offline -> Normal pada Suhu langsung pulih tanpa dwell
	offlineID := uuid.New()
	if !sub.shouldConfirmAnalogRecovery(offlineID, "Suhu", model.DeviceStatusOffline, model.SeverityNormal, t0) {
		t.Errorf("pemulihan dari Offline ke Normal tidak boleh ditahan dwell")
	}

	// Sensor biner (Asap/Gerakan/Air) langsung pulih tanpa dwell
	smokeID := uuid.New()
	if !sub.shouldConfirmAnalogRecovery(smokeID, "Asap", model.SeverityKritis, model.SeverityNormal, t0) {
		t.Errorf("sensor biner Asap tidak boleh ditahan dwell pemulihan")
	}
}
