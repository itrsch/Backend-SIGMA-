package service

import (
	"testing"
	"time"

	"server-room-auth/internal/model"

	"github.com/google/uuid"
)

func TestHelpdeskSensorResolvers(t *testing.T) {
	tests := []struct {
		inputCode string
		wantName  string
	}{
		{"MOV-01", "Deteksi Gerakan"},
		{"VBR-01", "Deteksi Getaran"},
		{"LEAK-01", "Deteksi Kebocoran Air"},
		{"SHU-01", "Suhu Ruang Server"},
		{"SHU-02", "Suhu Rak Server"},
		{"HUM-01", "Kelembapan Ruang Server"},
		{"HUM-02", "Kelembapan Rak Server"},
		{"SMK-01", "Deteksi Asap"},
		{"DOOR-01", "Pintu Ruang Server"},
		{"Deteksi Gerakan", "Deteksi Gerakan"},
	}

	for _, tt := range tests {
		got := ResolveSensorNameFromFilter(tt.inputCode)
		if got != tt.wantName {
			t.Errorf("ResolveSensorNameFromFilter(%q) = %q; want %q", tt.inputCode, got, tt.wantName)
		}
	}

	reverseTests := []struct {
		sensorName string
		wantCode   string
	}{
		{"Deteksi Gerakan", "MOV-01"},
		{"Deteksi Getaran", "VBR-01"},
		{"Deteksi Kebocoran Air", "LEAK-01"},
		{"Suhu Ruang Server", "SHU-01"},
		{"Pintu Ruang Server", "DOOR-01"},
	}

	for _, tt := range reverseTests {
		got := ResolveSensorCode(tt.sensorName)
		if got != tt.wantCode {
			t.Errorf("ResolveSensorCode(%q) = %q; want %q", tt.sensorName, got, tt.wantCode)
		}
	}
}

func TestTicketStatusConstants(t *testing.T) {
	if model.TicketStatusAktif != "Aktif" {
		t.Errorf("TicketStatusAktif = %q; want 'Aktif'", model.TicketStatusAktif)
	}
	if model.TicketStatusProses != "Proses" {
		t.Errorf("TicketStatusProses = %q; want 'Proses'", model.TicketStatusProses)
	}
	if model.TicketStatusSelesai != "Selesai" {
		t.Errorf("TicketStatusSelesai = %q; want 'Selesai'", model.TicketStatusSelesai)
	}

	// Cek alias kompatibilitas sistem
	if model.TicketStatusTerbuka != model.TicketStatusAktif {
		t.Errorf("TicketStatusTerbuka = %q; want %q", model.TicketStatusTerbuka, model.TicketStatusAktif)
	}
	if model.TicketStatusDiproses != model.TicketStatusProses {
		t.Errorf("TicketStatusDiproses = %q; want %q", model.TicketStatusDiproses, model.TicketStatusProses)
	}
	if model.TicketStatusDitutup != model.TicketStatusSelesai {
		t.Errorf("TicketStatusDitutup = %q; want %q", model.TicketStatusDitutup, model.TicketStatusSelesai)
	}

	// Cek validasi status
	if !model.ValidTicketStatuses[model.TicketStatusAktif] {
		t.Errorf("Expected 'Aktif' to be valid ticket status")
	}
	if !model.ValidTicketStatuses[model.TicketStatusProses] {
		t.Errorf("Expected 'Proses' to be valid ticket status")
	}
	if !model.ValidTicketStatuses[model.TicketStatusSelesai] {
		t.Errorf("Expected 'Selesai' to be valid ticket status")
	}
	if model.ValidTicketStatuses["Pending"] {
		t.Errorf("Expected 'Pending' to be invalid ticket status")
	}
}

func TestHelpdeskTicketItemStructure(t *testing.T) {
	now := time.Now().UTC()
	expectedID := uuid.New()
	item := HelpdeskTicketItem{
		ID:           expectedID,
		TicketNumber: "TKT-03",
		SensorCode:   "MOV-01",
		SensorName:   "Deteksi Gerakan",
		Status:       model.TicketStatusAktif,
		Keterangan:   "Terdeteksi gerakan pada ruang server",
		CreatedAt:    now,
	}

	if item.ID != expectedID {
		t.Errorf("item.ID = %s; want %s", item.ID, expectedID)
	}
	if item.TicketNumber != "TKT-03" {
		t.Errorf("item.TicketNumber = %s; want TKT-03", item.TicketNumber)
	}
	if item.SensorCode != "MOV-01" {
		t.Errorf("item.SensorCode = %s; want MOV-01", item.SensorCode)
	}
	if item.SensorName != "Deteksi Gerakan" {
		t.Errorf("item.SensorName = %s; want Deteksi Gerakan", item.SensorName)
	}
	if item.Status != "Aktif" {
		t.Errorf("item.Status = %s; want Aktif", item.Status)
	}
	if item.Keterangan != "Terdeteksi gerakan pada ruang server" {
		t.Errorf("item.Keterangan = %s; want Terdeteksi gerakan pada ruang server", item.Keterangan)
	}
	if !item.CreatedAt.Equal(now) {
		t.Errorf("item.CreatedAt = %v; want %v", item.CreatedAt, now)
	}
}

