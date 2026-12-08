package service

import (
	"testing"

	"server-room-auth/internal/model"

	"github.com/google/uuid"
)

func TestMQTTNotificationEpisode_EdgeTriggeredOnceUntilRecovery(t *testing.T) {
	sub := NewMQTTSubscriber(nil, nil)
	sensorID := uuid.New()

	// 1. Episode A: Normal -> Kritis (kirim 1x)
	if !sub.claimAnomalyEpisodeNotification(sensorID, model.SeverityKritis) {
		t.Fatalf("transisi pertama Normal -> Kritis harus mengirim notifikasi")
	}

	// 2. Masih Kritis atau turun tipis ke Peringatan lalu balik Kritis tanpa Normal -> tidak boleh kirim ulang
	if sub.claimAnomalyEpisodeNotification(sensorID, model.SeverityKritis) {
		t.Fatalf("kondisi Kritis berlanjut dalam episode yang sama tidak boleh mengirim notifikasi ulang")
	}
	if sub.claimAnomalyEpisodeNotification(sensorID, model.SeverityPeringatan) {
		t.Fatalf("penurunan Kritis -> Peringatan tanpa Normal tidak boleh mengirim notifikasi")
	}
	if sub.claimAnomalyEpisodeNotification(sensorID, model.SeverityKritis) {
		t.Fatalf("naik kembali Peringatan -> Kritis dalam episode yang sama tidak boleh mengirim notifikasi ulang")
	}

	// 3. Pulih Normal -> reset episode -> anomali baru setelah Normal wajib mengirim lagi
	sub.resetAnomalyEpisodeNotification(sensorID)

	// 4. Episode B: Normal -> Peringatan (kirim 1x) -> eskalasi Peringatan -> Kritis (kirim 1x)
	if !sub.claimAnomalyEpisodeNotification(sensorID, model.SeverityPeringatan) {
		t.Fatalf("setelah pulih Normal, Normal -> Peringatan harus mengirim notifikasi")
	}
	if sub.claimAnomalyEpisodeNotification(sensorID, model.SeverityPeringatan) {
		t.Fatalf("Peringatan berulang dalam episode yang sama tidak boleh mengirim notifikasi ulang")
	}
	if !sub.claimAnomalyEpisodeNotification(sensorID, model.SeverityKritis) {
		t.Fatalf("eskalasi pertama Peringatan -> Kritis dalam episode baru harus mengirim notifikasi")
	}
	if sub.claimAnomalyEpisodeNotification(sensorID, model.SeverityKritis) {
		t.Fatalf("Kritis berulang setelah eskalasi tidak boleh mengirim notifikasi ulang")
	}
}
