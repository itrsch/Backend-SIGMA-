package service

import (
	"testing"
	"time"
)

func TestSensorCodeMap(t *testing.T) {
	expected := map[string]string{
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

	for sensorName, code := range expected {
		if SensorCodeMap[sensorName] != code {
			t.Errorf("SensorCodeMap[%s] = %s; want %s", sensorName, SensorCodeMap[sensorName], code)
		}
		if CodeToSensorNameMap[code] != sensorName {
			t.Errorf("CodeToSensorNameMap[%s] = %s; want %s", code, CodeToSensorNameMap[code], sensorName)
		}
	}
}

func TestFormatSensorThreshold(t *testing.T) {
	tests := []struct {
		name          string
		expectedItems int
	}{
		{
			name:          "Suhu Ruang Server",
			expectedItems: 3,
		},
		{
			name:          "Kelembapan Ruang Server",
			expectedItems: 3,
		},
		{
			name:          "Deteksi Asap",
			expectedItems: 2,
		},
		{
			name:          "Pintu Ruang Server",
			expectedItems: 3,
		},
		{
			name:          "Deteksi Getaran",
			expectedItems: 3,
		},
		{
			name:          "Deteksi Kebocoran Air",
			expectedItems: 2,
		},
		{
			name:          "Deteksi Gerakan",
			expectedItems: 3,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			items := formatSensorThreshold(tt.name)
			if len(items) != tt.expectedItems {
				t.Errorf("formatSensorThreshold(%s) items len = %d; want %d", tt.name, len(items), tt.expectedItems)
			}
		})
	}
}

func TestDurationSensorEvaluation(t *testing.T) {
	svc := &SensorService{}
	now := time.Now()

	// 1. Noise gerakan (< 3 detik) -> Status Normal
	svc.TriggerDetection("Deteksi Gerakan", now)
	val, status := svc.EvaluateDurationSensor("Deteksi Gerakan", now.Add(1*time.Second))
	if status != "Normal" {
		t.Errorf("EvaluateDurationSensor (<3s) status = %s; want Normal", status)
	}
	if val != 0.0 {
		t.Errorf("EvaluateDurationSensor (<3s) val = %f; want 0.0", val)
	}

	// 2. Gerakan berkelanjutan (3.5 detik) -> Status Peringatan
	val, status = svc.EvaluateDurationSensor("Deteksi Gerakan", now.Add(3500*time.Millisecond))
	if status != "Peringatan" {
		t.Errorf("EvaluateDurationSensor (3.5s) status = %s; want Peringatan", status)
	}
	if val != 1.0 {
		t.Errorf("EvaluateDurationSensor (3.5s) val = %f; want 1.0", val)
	}

	// 3. Gerakan berkelanjutan (5.5 detik) -> Status Kritis
	val, status = svc.EvaluateDurationSensor("Deteksi Gerakan", now.Add(5500*time.Millisecond))
	if status != "Kritis" {
		t.Errorf("EvaluateDurationSensor (5.5s) status = %s; want Kritis", status)
	}
	if val != 1.0 {
		t.Errorf("EvaluateDurationSensor (5.5s) val = %f; want 1.0", val)
	}
}
