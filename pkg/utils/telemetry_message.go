package utils

import (
	"fmt"
	"math"
	"strings"
)

// GenerateTelemetryMessage menghasilkan pesan sistem telemetri yang alami (natural Indonesian)
// sesuai format operasional ruang server dan standar sistem monitoring.
func GenerateTelemetryMessage(sensorName, sensorType string, val float64, durationSec int) string {
	lowerName := strings.ToLower(strings.TrimSpace(sensorName))
	lowerType := strings.ToLower(strings.TrimSpace(sensorType))

	// 1. Suhu (Ruang Server & Rak Server)
	if strings.Contains(lowerName, "suhu") || lowerType == "temperature" {
		formattedVal := fmt.Sprintf("%.1f", val)
		if val == math.Trunc(val) {
			formattedVal = fmt.Sprintf("%.0f", val)
		}
		if strings.Contains(lowerName, "rak") {
			return fmt.Sprintf("Suhu rak server mencapai %s°C", formattedVal)
		}
		return fmt.Sprintf("Suhu ruang server mencapai %s°C", formattedVal)
	}

	// 2. Kelembapan (Ruang Server & Rak Server)
	if strings.Contains(lowerName, "kelembapan") || strings.Contains(lowerName, "kelembaban") || lowerType == "humidity" {
		formattedVal := fmt.Sprintf("%.0f", val)
		if strings.Contains(lowerName, "rak") {
			return fmt.Sprintf("Kelembapan rak server mencapai %s%%", formattedVal)
		}
		return fmt.Sprintf("Kelembapan ruang server mencapai %s%%", formattedVal)
	}

	// 3. Pintu Ruang Server
	if strings.Contains(lowerName, "pintu") || lowerType == "door" {
		if durationSec > 0 {
			return fmt.Sprintf("Pintu ruang server terbuka selama %d detik", durationSec)
		}
		return "Pintu ruang server terbuka"
	}

	// 4. Gerakan (Motion / PIR)
	if strings.Contains(lowerName, "gerak") || lowerType == "motion" {
		if durationSec > 0 {
			return fmt.Sprintf("Gerakan di ruang server terdeteksi selama %d detik", durationSec)
		}
		return "Gerakan di ruang server terdeteksi"
	}

	// 5. Getaran (Vibration / SW-420)
	if strings.Contains(lowerName, "getar") || lowerType == "vibration" {
		if durationSec > 0 {
			return fmt.Sprintf("Getaran di ruang server terdeteksi selama %d detik", durationSec)
		}
		return "Getaran di ruang server terdeteksi"
	}

	// 6. Kebocoran Air (Water Leak)
	if strings.Contains(lowerName, "bocor") || strings.Contains(lowerName, "air") || lowerType == "water_leak" {
		return "Terdeteksi genangan air di ruang server"
	}

	// 7. Deteksi Asap (Smoke)
	if strings.Contains(lowerName, "asap") || lowerType == "smoke" {
		return "Terdeteksi indikasi asap di ruang server"
	}

	// Fallback
	return fmt.Sprintf("Aktivitas pada %s terdeteksi (Nilai: %.1f)", sensorName, val)
}
