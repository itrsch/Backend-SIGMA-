package telegram

import (
	"strings"
	"testing"
	"time"

	"server-room-auth/internal/model"
)

func TestBuildAlertMessage_AllSensorsAndReminder(t *testing.T) {
	loc := time.FixedZone("WIB", 7*3600)
	ts := time.Date(2026, 11, 25, 11, 20, 0, 0, loc)

	tests := []struct {
		name           string
		sensorName     string
		value          float64
		unit           string
		severity       string
		minVal         float64
		maxVal         float64
		ticketNumber   string
		isReminder     bool
		mustContain    []string
		mustNotContain []string
	}{
		{
			name:           "Suhu Ruang Server Peringatan",
			sensorName:     "Suhu Ruang Server",
			value:          28.2,
			unit:           "°C",
			severity:       model.SeverityPeringatan,
			minVal:         27,
			maxVal:         29,
			ticketNumber:   "",
			isReminder:     false,
			mustContain:    []string{"PERINGATAN — Suhu Ruang Server", "28.2 °C", "25 Nov 2026, 11:20 WIB"},
			mustNotContain: []string{"Batas:", "Ambang Batas", "Tiket", "Judul"},
		},
		{
			name:           "Suhu Rak Server Kritis",
			sensorName:     "Suhu Rak Server",
			value:          32.5,
			unit:           "°C",
			severity:       model.SeverityKritis,
			minVal:         30,
			maxVal:         100,
			ticketNumber:   "TKT-01",
			isReminder:     false,
			mustContain:    []string{"ALARM KRITIS — Suhu Rak Server", "32.5 °C", "#TKT-01"},
			mustNotContain: []string{"Batas:", "Ambang Batas", "Judul"},
		},
		{
			name:           "Kelembapan Ruang Server Peringatan Kering",
			sensorName:     "Kelembapan Ruang Server",
			value:          35,
			unit:           "%",
			severity:       model.SeverityPeringatan,
			minVal:         30,
			maxVal:         39,
			ticketNumber:   "",
			isReminder:     false,
			mustContain:    []string{"PERINGATAN — Kelembapan Ruang Server", "Peringatan (Cenderung Kering)", "35%"},
			mustNotContain: []string{"Batas:", "Tiket"},
		},
		{
			name:           "Kelembapan Rak Server Kritis Lembap",
			sensorName:     "Kelembapan Rak Server",
			value:          75,
			unit:           "%",
			severity:       model.SeverityKritis,
			minVal:         71,
			maxVal:         100,
			ticketNumber:   "TKT-02",
			isReminder:     false,
			mustContain:    []string{"ALARM KRITIS — Kelembapan Rak Server", "Kritis (Terlalu Lembap)", "75%", "#TKT-02"},
			mustNotContain: []string{"Batas:", "%RH"},
		},
		{
			name:           "Pintu Ruang Server Peringatan",
			sensorName:     "Pintu Ruang Server",
			value:          1,
			unit:           "",
			severity:       model.SeverityPeringatan,
			minVal:         5,
			maxVal:         100,
			ticketNumber:   "",
			isReminder:     false,
			mustContain:    []string{"PERINGATAN — Pintu Ruang Server", "Pintu ruang server terbuka terlalu lama"},
			mustNotContain: []string{"1.00", "Batas:", "Tiket"},
		},
		{
			name:           "Deteksi Gerakan Kritis",
			sensorName:     "Deteksi Gerakan",
			value:          1,
			unit:           "",
			severity:       model.SeverityKritis,
			minVal:         1,
			maxVal:         1,
			ticketNumber:   "TKT-03",
			isReminder:     false,
			mustContain:    []string{"ALARM KRITIS — Deteksi Gerakan", "Terdeteksi pergerakan di ruang server", "#TKT-03"},
			mustNotContain: []string{"1.00", "Batas:"},
		},
		{
			name:           "Deteksi Getaran Kritis",
			sensorName:     "Deteksi Getaran",
			value:          1,
			unit:           "",
			severity:       model.SeverityKritis,
			minVal:         5,
			maxVal:         100,
			ticketNumber:   "TKT-04",
			isReminder:     false,
			mustContain:    []string{"ALARM KRITIS — Deteksi Getaran", "Terdeteksi getaran di ruang server", "#TKT-04"},
			mustNotContain: []string{"1.00", "Batas:"},
		},
		{
			name:           "Deteksi Asap Kritis",
			sensorName:     "Deteksi Asap",
			value:          1,
			unit:           "",
			severity:       model.SeverityKritis,
			minVal:         1,
			maxVal:         1,
			ticketNumber:   "TKT-05",
			isReminder:     false,
			mustContain:    []string{"ALARM KRITIS — Deteksi Asap", "Terdeteksi asap di ruang server", "DARURAT!", "#TKT-05"},
			mustNotContain: []string{"1.00", "Batas:"},
		},
		{
			name:           "Deteksi Kebocoran Air Kritis",
			sensorName:     "Deteksi Kebocoran Air",
			value:          1,
			unit:           "",
			severity:       model.SeverityKritis,
			minVal:         1,
			maxVal:         1,
			ticketNumber:   "TKT-06",
			isReminder:     false,
			mustContain:    []string{"ALARM KRITIS — Deteksi Kebocoran Air", "Terdeteksi kebocoran air di ruang server", "DARURAT!", "#TKT-06"},
			mustNotContain: []string{"1.00", "Batas:"},
		},
		{
			name:           "Pengingat 15 Menit Tiket Kritis",
			sensorName:     "Suhu Ruang Server",
			value:          32.5,
			unit:           "°C",
			severity:       model.SeverityKritis,
			minVal:         30,
			maxVal:         100,
			ticketNumber:   "TKT-01",
			isReminder:     true,
			mustContain:    []string{"PENGINGAT — Tiket #TKT-01 Belum Ditangani", "Suhu Ruang Server", "32.5 °C", "Tiket masih berstatus Aktif"},
			mustNotContain: []string{"Batas:", "Ambang Batas", "[🔔Pengingat!]"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := BuildAlertMessage(tc.sensorName, tc.value, tc.unit, tc.severity, tc.minVal, tc.maxVal, tc.ticketNumber, ts, tc.isReminder)
			for _, sub := range tc.mustContain {
				if !strings.Contains(got, sub) {
					t.Errorf("pesan diharapkan memuat %q, namun hasilnya:\n%s", sub, got)
				}
			}
			for _, sub := range tc.mustNotContain {
				if strings.Contains(got, sub) {
					t.Errorf("pesan tidak boleh memuat %q, namun hasilnya:\n%s", sub, got)
				}
			}
		})
	}
}
