package service

import (
	"bytes"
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
		{"VBR-01", "Deteksi Getaran Plafon"},
		{"VBR-02", "Deteksi Getaran Rak"},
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
		{"Deteksi Getaran Plafon", "VBR-01"},
		{"Deteksi Getaran Rak", "VBR-02"},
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
		Severity:     model.SeverityKritis,
		Description:  "Terdeteksi gerakan pada ruang server",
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
	if item.Severity != model.SeverityKritis {
		t.Errorf("item.Severity = %s; want %s", item.Severity, model.SeverityKritis)
	}
	if item.Description != "Terdeteksi gerakan pada ruang server" {
		t.Errorf("item.Description = %s; want Terdeteksi gerakan pada ruang server", item.Description)
	}
	if !item.CreatedAt.Equal(now) {
		t.Errorf("item.CreatedAt = %v; want %v", item.CreatedAt, now)
	}
}

func TestHelpdeskDetailResponseStructure(t *testing.T) {
	testID := uuid.New()
	detail := HelpdeskDetailResponse{
		ID:           testID,
		TicketNumber: "TKT-01",
		Severity:     model.SeverityKritis,
		Status:       model.TicketStatusAktif,
	}
	if detail.ID != testID {
		t.Errorf("detail.ID = %s; want %s", detail.ID, testID)
	}
	if detail.TicketNumber != "TKT-01" {
		t.Errorf("detail.TicketNumber = %s; want TKT-01", detail.TicketNumber)
	}
	if detail.Severity != model.SeverityKritis {
		t.Errorf("detail.Severity = %s; want %s", detail.Severity, model.SeverityKritis)
	}
	if detail.Status != model.TicketStatusAktif {
		t.Errorf("detail.Status = %s; want %s", detail.Status, model.TicketStatusAktif)
	}
}

func TestHelpdeskExportPDFStrictnessAndGeneration(t *testing.T) {
	svc := &HelpdeskService{}
	loc := time.FixedZone("WIB", 7*3600)
	now := time.Date(2026, 11, 19, 14, 0, 0, 0, loc)

	// 1. Format selain pdf (xlsx, csv, excel, png) wajib ditolak
	for _, invalidFmt := range []string{"xlsx", "csv", "excel", "png", "docx"} {
		_, _, err := svc.ExportHelpdeskTickets("", "", "", "", "", invalidFmt)
		if err != ErrHelpdeskExportPDFOnly {
			t.Errorf("Format '%s' wajib ditolak dengan ErrHelpdeskExportPDFOnly, didapat: %v", invalidFmt, err)
		}
	}

	// 2. Format pdf (atau kosong default pdf) wajib berhasil menghasilkan PDF valid
	picID := uuid.New()
	userMap := map[uuid.UUID]string{
		picID: "Suhartono",
	}
	tickets := []model.HelpdeskTicket{
		{
			ID:           uuid.New(),
			TicketNumber: "TKT-01",
			Status:       model.TicketStatusAktif,
			Severity:     model.SeverityKritis,
			Title:        "Suhu Ruang Server Mencapai 31.0 °C",
			Description:  "Suhu pada ruang server mencapai 31.0 °C",
			AssignedTo:   &picID,
			CreatedAt:    now,
		},
		{
			ID:           uuid.New(),
			TicketNumber: "TKT-02",
			Status:       model.TicketStatusSelesai,
			Severity:     model.SeverityPeringatan,
			Title:        "Deteksi Gerakan Ruang Server",
			Description:  "Terdeteksi gerakan pada ruang server",
			CreatedAt:    now.Add(-2 * time.Hour),
		},
	}

	pdfBytes, err := svc.generateHelpdeskPDF(tickets, userMap, "", "01/11/2026 - 19/11/2026", now, loc)
	if err != nil {
		t.Fatalf("Gagal menghasilkan PDF helpdesk: %v", err)
	}
	if len(pdfBytes) == 0 || !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) {
		t.Errorf("Output generateHelpdeskPDF bukan berkas PDF valid")
	}
}
