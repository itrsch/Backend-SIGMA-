package service

import "testing"

func TestFormatDisplaySensorValue_TwoDecimalStandard(t *testing.T) {
	tests := []struct {
		name       string
		sensorName string
		sensorType string
		unit       string
		val        float64
		status     string
		kondisi    string
		want       string
	}{
		{
			name:       "Suhu 2 desimal riil",
			sensorName: "Suhu Ruang Server",
			sensorType: "Suhu",
			unit:       "°C",
			val:        27.85,
			status:     "Online",
			kondisi:    "Peringatan",
			want:       "27.85 °C",
		},
		{
			name:       "Suhu bilangan bulat tetap 2 desimal",
			sensorName: "Suhu Rak Server",
			sensorType: "Suhu",
			unit:       "°C",
			val:        30.0,
			status:     "Online",
			kondisi:    "Kritis",
			want:       "30.00 °C",
		},
		{
			name:       "Kelembapan 1 desimal ditambah nol belakang",
			sensorName: "Kelembapan Ruang Server",
			sensorType: "Kelembapan",
			unit:       "%",
			val:        54.2,
			status:     "Online",
			kondisi:    "Normal",
			want:       "54.20 %",
		},
		{
			name:       "Kelembapan tanpa unit",
			sensorName: "Kelembapan Rak Server",
			sensorType: "Kelembapan",
			unit:       "",
			val:        60.0,
			status:     "Online",
			kondisi:    "Normal",
			want:       "60.00",
		},
		{
			name:       "Sensor biner tidak berubah jadi angka",
			sensorName: "Deteksi Asap",
			sensorType: "Asap",
			unit:       "Boolean",
			val:        1.0,
			status:     "Online",
			kondisi:    "Kritis",
			want:       "Terdeteksi",
		},
		{
			name:       "Sensor pintu tertutup",
			sensorName: "Pintu Ruang Server",
			sensorType: "Pintu",
			unit:       "Boolean",
			val:        0.0,
			status:     "Online",
			kondisi:    "Normal",
			want:       "Tertutup",
		},
		{
			name:       "Sensor offline tampil strip",
			sensorName: "Suhu Ruang Server",
			sensorType: "Suhu",
			unit:       "°C",
			val:        25.5,
			status:     "Offline",
			kondisi:    "-",
			want:       "-",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := formatDisplaySensorValue(tc.sensorName, tc.sensorType, tc.unit, tc.val, tc.status, tc.kondisi)
			if got != tc.want {
				t.Errorf("formatDisplaySensorValue() = %q, want %q", got, tc.want)
			}
		})
	}
}
