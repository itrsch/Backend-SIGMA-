package utils

import (
	"fmt"
	"math"
)

// GenerateTelemetryMessage menghasilkan pesan sistem telemetri yang alami (natural Indonesian)
// sesuai format operasional ruang server dan standar sistem monitoring.
func GenerateTelemetryMessage(sensorName, _ string, val float64, durationSec int) string {
	switch sensorName {
	case "Suhu Ruang Server":
		formattedVal := fmt.Sprintf("%.1f", val)
		if val == math.Trunc(val) {
			formattedVal = fmt.Sprintf("%.0f", val)
		}
		return fmt.Sprintf("Suhu ruang server mencapai %s°C", formattedVal)

	case "Suhu Rak Server":
		formattedVal := fmt.Sprintf("%.1f", val)
		if val == math.Trunc(val) {
			formattedVal = fmt.Sprintf("%.0f", val)
		}
		return fmt.Sprintf("Suhu rak server mencapai %s°C", formattedVal)

	case "Kelembapan Ruang Server":
		formattedVal := fmt.Sprintf("%.0f", val)
		return fmt.Sprintf("Kelembapan ruang server mencapai %s%%", formattedVal)

	case "Kelembapan Rak Server":
		formattedVal := fmt.Sprintf("%.0f", val)
		return fmt.Sprintf("Kelembapan rak server mencapai %s%%", formattedVal)

	case "Pintu Ruang Server":
		if durationSec > 0 {
			return fmt.Sprintf("Pintu ruang server terbuka selama %d detik", durationSec)
		}
		return "Pintu ruang server terbuka"

	case "Deteksi Gerakan":
		if durationSec > 0 {
			return fmt.Sprintf("Gerakan di ruang server terdeteksi selama %d detik", durationSec)
		}
		return "Gerakan di ruang server terdeteksi"

	case "Deteksi Getaran":
		if durationSec > 0 {
			return fmt.Sprintf("Getaran di ruang server terdeteksi selama %d detik", durationSec)
		}
		return "Getaran di ruang server terdeteksi"

	case "Deteksi Kebocoran Air":
		return "Terdeteksi genangan air di ruang server"

	case "Deteksi Asap":
		return "Terdeteksi indikasi asap di ruang server"

	default:
		return fmt.Sprintf("Aktivitas pada %s terdeteksi (Nilai: %.1f)", sensorName, val)
	}
}
