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
	if item.Description != "Terdeteksi gerakan pada ruang server" {
		t.Errorf("item.Description = %s; want Terdeteksi gerakan pada ruang server", item.Description)
	}
	if !item.CreatedAt.Equal(now) {
		t.Errorf("item.CreatedAt = %v; want %v", item.CreatedAt, now)
	}
}

func TestHelpdeskDetailAndAssignmentStructures(t *testing.T) {
	now := time.Now().UTC()
	ticketID := uuid.New()
	assignedToID := uuid.New()
	historyID := uuid.New()
	sensorVal := 1.0

	timeline := []TicketHistoryItem{
		{
			ID:          historyID,
			Action:      "Tiket dibuat",
			Description: "Tiket insiden dibuat dengan status Aktif",
			Status:      model.TicketStatusAktif,
			CreatedBy:   "Sistem",
			PICName:     "",
			Notes:       "",
			CreatedAt:   now,
		},
		{
			ID:          uuid.New(),
			Action:      "Penugasan",
			Description: "Ditugaskan kepada Suhartono",
			Status:      model.TicketStatusAktif,
			CreatedBy:   "Agung Sunaryo",
			PICName:     "Suhartono",
			Notes:       "Segera ditangani di ruang server",
			CreatedAt:   now.Add(5 * time.Minute),
		},
	}

	detail := HelpdeskDetailResponse{
		ID:           ticketID,
		TicketNumber: "TKT-08",
		Description:  "Terdeteksi gerakan pada ruang server",
		SensorCode:   "MOV-01",
		SensorName:   "Deteksi Gerakan",
		SensorValue:  &sensorVal,
		Unit:         "Boolean",
		Status:       model.TicketStatusAktif,
		Severity:     model.SeverityKritis,
		AssignedBy:   "Agung Sunaryo",
		AssignedTo:   &assignedToID,
		PICName:      "Suhartono",
		Notes:        "Segera ditangani di ruang server",
		CreatedAt:    now,
		Timeline:     timeline,
	}

	if detail.ID != ticketID {
		t.Errorf("detail.ID = %s; want %s", detail.ID, ticketID)
	}
	if detail.TicketNumber != "TKT-08" {
		t.Errorf("detail.TicketNumber = %s; want TKT-08", detail.TicketNumber)
	}
	if detail.Description != "Terdeteksi gerakan pada ruang server" {
		t.Errorf("detail.Description = %s; want Terdeteksi gerakan pada ruang server", detail.Description)
	}
	if detail.SensorCode != "MOV-01" {
		t.Errorf("detail.SensorCode = %s; want MOV-01", detail.SensorCode)
	}
	if detail.SensorName != "Deteksi Gerakan" {
		t.Errorf("detail.SensorName = %s; want Deteksi Gerakan", detail.SensorName)
	}
	if detail.SensorValue == nil || *detail.SensorValue != 1.0 {
		t.Errorf("detail.SensorValue = %v; want 1.0", detail.SensorValue)
	}
	if detail.Unit != "Boolean" {
		t.Errorf("detail.Unit = %s; want Boolean", detail.Unit)
	}
	if detail.Status != "Aktif" {
		t.Errorf("detail.Status = %s; want Aktif", detail.Status)
	}
	if detail.Severity != "Kritis" {
		t.Errorf("detail.Severity = %s; want Kritis", detail.Severity)
	}
	if detail.AssignedBy != "Agung Sunaryo" {
		t.Errorf("detail.AssignedBy = %s; want Agung Sunaryo", detail.AssignedBy)
	}
	if detail.AssignedTo == nil || *detail.AssignedTo != assignedToID {
		t.Errorf("detail.AssignedTo = %v; want %v", detail.AssignedTo, assignedToID)
	}
	if detail.PICName != "Suhartono" {
		t.Errorf("detail.PICName = %s; want Suhartono", detail.PICName)
	}
	if detail.Notes != "Segera ditangani di ruang server" {
		t.Errorf("detail.Notes = %s; want Segera ditangani di ruang server", detail.Notes)
	}
	if !detail.CreatedAt.Equal(now) {
		t.Errorf("detail.CreatedAt = %v; want %v", detail.CreatedAt, now)
	}
	if len(detail.Timeline) != 2 {
		t.Fatalf("len(detail.Timeline) = %d; want 2", len(detail.Timeline))
	}
	if detail.Timeline[0].Action != "Tiket dibuat" {
		t.Errorf("Timeline[0].Action = %s; want Tiket dibuat", detail.Timeline[0].Action)
	}
	if detail.Timeline[1].Action != "Penugasan" {
		t.Errorf("Timeline[1].Action = %s; want Penugasan", detail.Timeline[1].Action)
	}

	// Cek PIC Option struct
	picOption := PICOpsionItem{
		ID:       assignedToID,
		Name:     "Suhartono",
		Role:     model.RoleSecurity,
		Position: "Koordinator-Security",
	}
	if picOption.ID != assignedToID || picOption.Name != "Suhartono" || picOption.Role != "Security" || picOption.Position != "Koordinator-Security" {
		t.Errorf("picOption unexpected: %+v", picOption)
	}

	// Cek Assign Request struct
	assignReq := AssignTicketRequest{
		AssignedTo: assignedToID,
		Notes:      "Catatan uji",
	}
	if assignReq.AssignedTo != assignedToID || assignReq.Notes != "Catatan uji" {
		t.Errorf("assignReq unexpected: %+v", assignReq)
	}
}

func TestTicketHistoryStartWorkingTimeline(t *testing.T) {
	now := time.Now().UTC()
	ticketID := uuid.New()
	picID := uuid.New()

	timeline := []TicketHistoryItem{
		{
			ID:          uuid.New(),
			Action:      "Tiket dibuat",
			Description: "Tiket insiden dibuat dengan status Aktif",
			Status:      model.TicketStatusAktif,
			CreatedBy:   "Sistem",
			CreatedAt:   now,
		},
		{
			ID:          uuid.New(),
			Action:      "Penugasan",
			Description: "Ditugaskan kepada Suhartono",
			Status:      model.TicketStatusAktif,
			CreatedBy:   "Agung Sunaryo",
			PICName:     "Suhartono",
			Notes:       "Segera ditangani di ruang server",
			CreatedAt:   now.Add(8 * time.Minute),
		},
		{
			ID:          uuid.New(),
			Action:      "Sedang dikerjakan",
			Description: "Insiden sedang ditangani",
			Status:      model.TicketStatusProses,
			CreatedBy:   "Suhartono",
			PICName:     "Suhartono",
			CreatedAt:   now.Add(10 * time.Minute),
		},
	}

	if len(timeline) != 3 {
		t.Fatalf("len(timeline) = %d; want 3", len(timeline))
	}

	// Verifikasi Titik 1
	if timeline[0].Action != "Tiket dibuat" || timeline[0].Status != model.TicketStatusAktif {
		t.Errorf("titik 1 riwayat tidak sesuai: %+v", timeline[0])
	}

	// Verifikasi Titik 2
	if timeline[1].Action != "Penugasan" || timeline[1].PICName != "Suhartono" {
		t.Errorf("titik 2 riwayat tidak sesuai: %+v", timeline[1])
	}

	// Verifikasi Titik 3 ("Sedang dikerjakan" - Insiden sedang ditangani)
	item3 := timeline[2]
	if item3.Action != "Sedang dikerjakan" {
		t.Errorf("item3.Action = %s; want 'Sedang dikerjakan'", item3.Action)
	}
	if item3.Description != "Insiden sedang ditangani" {
		t.Errorf("item3.Description = %s; want 'Insiden sedang ditangani'", item3.Description)
	}
	if item3.Status != model.TicketStatusProses {
		t.Errorf("item3.Status = %s; want 'Proses'", item3.Status)
	}
	if item3.CreatedBy != "Suhartono" {
		t.Errorf("item3.CreatedBy = %s; want 'Suhartono'", item3.CreatedBy)
	}

	// Verifikasi detail tiket setelah dimulai pengerjaannya
	detail := HelpdeskDetailResponse{
		ID:           ticketID,
		TicketNumber: "TKT-04",
		Description:  "Suhu pada ruang server mencapai 30 °C",
		SensorCode:   "SHU-01",
		SensorName:   "Sensor Suhu Ruang Server",
		Status:       model.TicketStatusProses,
		Severity:     model.SeverityKritis,
		AssignedBy:   "Agung Sunaryo",
		AssignedTo:   &picID,
		PICName:      "Suhartono",
		Notes:        "Segera ditanganin ya mas, ada di ruang server...",
		CreatedAt:    now,
		Timeline:     timeline,
	}

	if detail.Status != "Proses" {
		t.Errorf("detail.Status = %s; want 'Proses'", detail.Status)
	}
	if detail.TicketNumber != "TKT-04" {
		t.Errorf("detail.TicketNumber = %s; want 'TKT-04'", detail.TicketNumber)
	}
	if detail.SensorCode != "SHU-01" {
		t.Errorf("detail.SensorCode = %s; want 'SHU-01'", detail.SensorCode)
	}
	if detail.ID != ticketID || detail.Description == "" || detail.SensorName == "" || detail.Severity == "" || detail.AssignedBy == "" || detail.AssignedTo == nil || detail.PICName == "" || detail.Notes == "" || detail.CreatedAt.IsZero() {
		t.Errorf("detail fields unexpected: %+v", detail)
	}
	if len(detail.Timeline) != 3 {
		t.Errorf("len(detail.Timeline) = %d; want 3", len(detail.Timeline))
	}
}

func TestHelpdeskSummaryOptionB(t *testing.T) {
	summary := HelpdeskSummary{
		TotalTickets:      16,
		ActiveTickets:     2,
		InProgressTickets: 2,
		ResolvedTickets:   12,
	}

	if summary.TotalTickets != 16 {
		t.Errorf("summary.TotalTickets = %d; want 16", summary.TotalTickets)
	}
	if summary.ActiveTickets != 2 {
		t.Errorf("summary.ActiveTickets = %d; want 2", summary.ActiveTickets)
	}
	if summary.InProgressTickets != 2 {
		t.Errorf("summary.InProgressTickets = %d; want 2", summary.InProgressTickets)
	}
	if summary.ResolvedTickets != 12 {
		t.Errorf("summary.ResolvedTickets = %d; want 12", summary.ResolvedTickets)
	}
}

func TestTicketFeedbackAndResolutionTimeline(t *testing.T) {
	now := time.Now().UTC()
	ticketID := uuid.New()
	picID := uuid.New()
	adminID := uuid.New()

	// 1. Uji DTO Request Feedback
	req := TicketFeedbackRequest{
		Feedback: "Baik pakk, sudah dicek ac sempat mati, sekarang sudah nyala lagi",
	}
	if req.Feedback == "" {
		t.Errorf("req.Feedback should not be empty")
	}

	// 2. Uji Linimasa 4 Titik (setelah PIC kirim Umpan Balik)
	timeline4 := []TicketHistoryItem{
		{
			ID:          uuid.New(),
			Action:      "Tiket dibuat",
			Description: "Tiket insiden dibuat dengan status Aktif",
			Status:      model.TicketStatusAktif,
			CreatedBy:   "Sistem",
			CreatedAt:   now,
		},
		{
			ID:          uuid.New(),
			Action:      "Penugasan",
			Description: "Segera ditanganin ya mas, ada di ruang server...",
			Status:      model.TicketStatusAktif,
			CreatedBy:   "Agung Sunaryo, S.Kom",
			PICName:     "SUHARTONO",
			Notes:       "Segera ditanganin ya mas, ada di ruang server...",
			CreatedAt:   now.Add(2 * time.Minute),
		},
		{
			ID:          uuid.New(),
			Action:      "Sedang dikerjakan",
			Description: "Insiden sedang ditangani",
			Status:      model.TicketStatusProses,
			CreatedBy:   "SUHARTONO",
			PICName:     "SUHARTONO",
			CreatedAt:   now.Add(5 * time.Minute),
		},
		{
			ID:          uuid.New(),
			Action:      "Umpan balik",
			Description: req.Feedback,
			Status:      model.TicketStatusProses,
			CreatedBy:   "SUHARTONO",
			PICName:     "SUHARTONO",
			Notes:       req.Feedback,
			CreatedAt:   now.Add(10 * time.Minute),
		},
	}

	if len(timeline4) != 4 {
		t.Fatalf("len(timeline4) = %d; want 4", len(timeline4))
	}
	if timeline4[3].Action != "Umpan balik" || timeline4[3].CreatedBy != "SUHARTONO" || timeline4[3].Description != req.Feedback {
		t.Errorf("titik 4 linimasa tidak sesuai: %+v", timeline4[3])
	}

	// 3. Uji Linimasa 5 Titik (setelah IT Support / Super Admin tekan tombol Selesai)
	timeline5 := append(timeline4, TicketHistoryItem{
		ID:          uuid.New(),
		Action:      "Selesai",
		Description: "Tiket telah selesai ditangani",
		Status:      model.TicketStatusSelesai,
		CreatedBy:   "Agung Sunaryo, S.Kom",
		PICName:     "SUHARTONO",
		CreatedAt:   now.Add(20 * time.Minute),
	})

	if len(timeline5) != 5 {
		t.Fatalf("len(timeline5) = %d; want 5", len(timeline5))
	}
	if timeline5[4].Action != "Selesai" || timeline5[4].CreatedBy != "Agung Sunaryo, S.Kom" || timeline5[4].Status != "Selesai" {
		t.Errorf("titik 5 linimasa tidak sesuai: %+v", timeline5[4])
	}

	detail := HelpdeskDetailResponse{
		ID:           ticketID,
		TicketNumber: "TKT-14",
		Description:  "Suhu pada ruang server mencapai 30 °C",
		SensorCode:   "SHU-01",
		SensorName:   "Sensor Suhu Ruang Server",
		Status:       model.TicketStatusSelesai,
		Severity:     model.SeverityKritis,
		AssignedBy:   "Agung Sunaryo, S.Kom",
		AssignedTo:   &picID,
		PICName:      "SUHARTONO",
		Notes:        req.Feedback,
		CreatedAt:    now,
		Timeline:     timeline5,
	}

	if detail.Status != "Selesai" {
		t.Errorf("detail.Status = %s; want 'Selesai'", detail.Status)
	}
	if detail.ID != ticketID || detail.TicketNumber != "TKT-14" || detail.Description == "" || detail.SensorCode != "SHU-01" || detail.SensorName == "" || detail.Severity != model.SeverityKritis || detail.AssignedBy != "Agung Sunaryo, S.Kom" || detail.AssignedTo == nil || detail.PICName != "SUHARTONO" || detail.Notes == "" || detail.CreatedAt.IsZero() || len(detail.Timeline) != 5 || adminID == uuid.Nil {
		t.Errorf("detail validation error: %+v", detail)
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

