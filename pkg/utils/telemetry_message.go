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
		return fmt.Sprintf("Suhu pada ruang server mencapai %s °C", formattedVal)

	case "Suhu Rak Server":
		formattedVal := fmt.Sprintf("%.1f", val)
		if val == math.Trunc(val) {
			formattedVal = fmt.Sprintf("%.0f", val)
		}
		return fmt.Sprintf("Suhu pada rak server mencapai %s °C", formattedVal)

	case "Kelembapan Ruang Server":
		formattedVal := fmt.Sprintf("%.1f", val)
		if val == math.Trunc(val) {
			formattedVal = fmt.Sprintf("%.0f", val)
		}
		return fmt.Sprintf("Kelembapan pada ruang server mencapai %s %%", formattedVal)

	case "Kelembapan Rak Server":
		formattedVal := fmt.Sprintf("%.1f", val)
		if val == math.Trunc(val) {
			formattedVal = fmt.Sprintf("%.0f", val)
		}
		return fmt.Sprintf("Kelembapan pada rak server mencapai %s %%", formattedVal)

	case "Pintu Ruang Server":
		if durationSec >= 60 {
			return fmt.Sprintf("Pintu ruang server terbuka selama %d menit", durationSec/60)
		}
		return "Pintu ruang server terbuka"

	case "Deteksi Gerakan":
		if durationSec > 0 {
			return fmt.Sprintf("Terdeteksi gerakan pada ruang server selama %d detik", durationSec)
		}
		return "Terdeteksi gerakan pada ruang server"

	case "Deteksi Getaran":
		if durationSec > 0 {
			return fmt.Sprintf("Terdeteksi getaran pada ruang server selama %d detik", durationSec)
		}
		return "Terdeteksi getaran pada ruang server"

	case "Deteksi Kebocoran Air":
		return "Terdeteksi kebocoran air pada ruang server"

	case "Deteksi Asap":
		return "Terdeteksi asap pada ruang server"

	default:
		return fmt.Sprintf("Aktivitas pada %s terdeteksi (Nilai: %.1f)", sensorName, val)
	}
}

// GetDeviceStatusTelemetryMessage menghasilkan pesan operasional saat sensor berstatus Offline, Online, atau Online setelah gangguan
func GetDeviceStatusTelemetryMessage(sensorName string, status string, isRecovery bool) string {
	switch sensorName {
	case "Suhu Ruang Server":
		if status == "Offline" {
			return "Suhu pada ruang server offline"
		}
		return "Suhu pada ruang server online"

	case "Suhu Rak Server":
		if status == "Offline" {
			return "Suhu pada rak server offline"
		}
		return "Suhu pada rak server online"

	case "Kelembapan Ruang Server":
		if status == "Offline" {
			return "Kelembapan pada ruang server offline"
		}
		return "Kelembapan pada ruang server online"

	case "Kelembapan Rak Server":
		if status == "Offline" {
			return "Kelembapan pada rak server offline"
		}
		return "Kelembapan pada rak server online"

	case "Pintu Ruang Server":
		if status == "Offline" {
			return "Pintu pada ruang server offline"
		}
		return "Pintu pada ruang server online"

	case "Deteksi Gerakan":
		if status == "Offline" {
			return "Deteksi gerakan pada ruang server offline"
		}
		return "Deteksi gerakan pada ruang server online"

	case "Deteksi Getaran":
		if status == "Offline" {
			return "Deteksi getaran pada ruang server offline"
		}
		return "Deteksi getaran pada ruang server online"

	case "Deteksi Asap":
		if status == "Offline" {
			return "Deteksi asap pada ruang server offline"
		}
		return "Deteksi asap pada ruang server online"

	case "Deteksi Kebocoran Air":
		if status == "Offline" {
			return "Deteksi kebocoran air pada ruang server offline"
		}
		return "Deteksi kebocoran air pada ruang server online"

	default:
		if status == "Offline" {
			return fmt.Sprintf("%s pada ruang server offline", sensorName)
		}
		return fmt.Sprintf("%s pada ruang server online", sensorName)
	}
}

// GetNormalTelemetryMessage menghasilkan keterangan pesan operasional saat sensor dalam kondisi Normal atau Pulih Normal (Recovery)
func GetNormalTelemetryMessage(sensorName string, isRecovery bool) string {
	switch sensorName {
	case "Suhu Ruang Server":
		return "Suhu pada ruang server normal"

	case "Suhu Rak Server":
		return "Suhu pada rak server normal"

	case "Kelembapan Ruang Server":
		return "Kelembapan pada ruang server normal"

	case "Kelembapan Rak Server":
		return "Kelembapan pada rak server normal"

	case "Pintu Ruang Server":
		return "Pintu pada ruang server tertutup"

	case "Deteksi Gerakan":
		return "Tidak terdeteksi gerakan pada ruang server"

	case "Deteksi Getaran":
		return "Tidak terdeteksi getaran pada ruang server"

	case "Deteksi Asap":
		return "Tidak terdeteksi asap pada ruang server"

	case "Deteksi Kebocoran Air":
		return "Tidak terdeteksi kebocoran air pada ruang server"

	default:
		return fmt.Sprintf("%s normal", sensorName)
	}
}
