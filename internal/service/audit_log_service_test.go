package service

import (
	"bytes"
	"testing"
	"time"

	"server-room-auth/internal/model"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
)

func TestParseFlexTime(t *testing.T) {
	loc := time.FixedZone("WIB", 7*3600)

	tests := []struct {
		input   string
		wantErr bool
	}{
		{"2026-11-03T15:00:00Z", false},
		{"2026-11-03 15:00:00", false},
		{"03 Nov 2026, 15:00 WIB", false},
		{"03 Nov 2026, 15:00:00", false},
		{"03/11/2026 15:00:00", false},
		{"2026-11-03", false},
		{"invalid-date-string", true},
	}

	for _, tt := range tests {
		got, err := parseFlexTime(tt.input, loc)
		if (err != nil) != tt.wantErr {
			t.Errorf("parseFlexTime(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
		}
		if err == nil && got.IsZero() {
			t.Errorf("parseFlexTime(%q) got zero time", tt.input)
		}
	}
}

func TestAuditLogExportAndImportRoundtrip(t *testing.T) {
	// Buat file Excel sederhana menyerupai template
	f := excelize.NewFile()
	sheetName := "Audit Log"
	f.SetSheetName("Sheet1", sheetName)

	headers := []string{"NO", "NAMA", "NIK", "IP ADDRESS", "ROLE", "WAKTU LOGIN", "WAKTU LOGOUT"}
	for i, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 5)
		f.SetCellValue(sheetName, cell, h)
	}

	// Baris 1
	f.SetCellValue(sheetName, "A6", 1)
	f.SetCellValue(sheetName, "B6", "Rani Ekasari Pratiwi")
	f.SetCellValue(sheetName, "C6", "0518.02163")
	f.SetCellValue(sheetName, "D6", "192.168.1.15")
	f.SetCellValue(sheetName, "E6", "IT Support")
	f.SetCellValue(sheetName, "F6", "03 Nov 2026, 15:00 WIB")
	f.SetCellValue(sheetName, "G6", "03 Nov 2026, 15:07 WIB")

	// Baris 2
	f.SetCellValue(sheetName, "A7", 2)
	f.SetCellValue(sheetName, "B7", "Agung Sunaryo")
	f.SetCellValue(sheetName, "C7", "0715.02124")
	f.SetCellValue(sheetName, "D7", "192.168.1.10")
	f.SetCellValue(sheetName, "E7", "Super Admin")
	f.SetCellValue(sheetName, "F7", "03 Nov 2026, 14:45 WIB")
	f.SetCellValue(sheetName, "G7", "03 Nov 2026, 15:45 WIB")

	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatalf("Gagal membuat buffer excel: %v", err)
	}

	// Uji baca kembali isi excel
	fRead, err := excelize.OpenReader(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("Gagal open reader excel: %v", err)
	}
	defer fRead.Close()

	rows, err := fRead.GetRows(sheetName)
	if err != nil {
		t.Fatalf("Gagal get rows excel: %v", err)
	}

	if len(rows) < 7 {
		t.Errorf("Jumlah baris excel harus minimal 7, didapat: %d", len(rows))
	}
}

func TestAuditLogPDFGeneration(t *testing.T) {
	loc := time.FixedZone("WIB", 7*3600)
	svc := &AuditLogService{}

	now := time.Now()
	logout := now.Add(30 * time.Minute)
	dummyLogs := []model.AuditLog{
		{
			Name:      "Rani Ekasari Pratiwi",
			NIK:       "0518.02163",
			Role:      "IT Support",
			IPAddress: "192.168.1.15",
			LoginAt:   now,
			LogoutAt:  &logout,
		},
		{
			Name:      "Agung Sunaryo",
			NIK:       "0715.02124",
			Role:      "Super Admin",
			IPAddress: "192.168.1.10",
			LoginAt:   now.Add(-2 * time.Hour),
			LogoutAt:  nil,
		},
	}

	pdfBytes, err := svc.generateExportPDF(dummyLogs, "", "2026-11-03", "2026-11-04", loc)
	if err != nil {
		t.Fatalf("generateExportPDF failed: %v", err)
	}

	if len(pdfBytes) == 0 {
		t.Fatal("generateExportPDF produced 0 bytes")
	}

	// Cek header PDF '%PDF-'
	if !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) {
		t.Errorf("expected PDF prefix '%%PDF-', got %s", string(pdfBytes[:5]))
	}
}

func TestAuditLogExcelHospitalStandardGeneration(t *testing.T) {
	loc := time.FixedZone("WIB", 7*3600)
	svc := &AuditLogService{}

	now := time.Now()
	logout := now.Add(30 * time.Minute)
	dummyLogs := []model.AuditLog{
		{
			Name:      "Rani Ekasari Pratiwi",
			NIK:       "0518.02163",
			Role:      "IT Support",
			IPAddress: "192.168.1.15",
			LoginAt:   now,
			LogoutAt:  &logout,
		},
		{
			Name:      "Agung Sunaryo",
			NIK:       "0715.02124",
			Role:      "Super Admin",
			IPAddress: "192.168.1.10",
			LoginAt:   now.Add(-2 * time.Hour),
			LogoutAt:  nil,
		},
	}

	excelBytes, err := svc.generateExportExcel(dummyLogs, "IT Support", "2026-11-03", "2026-11-04", loc)
	if err != nil {
		t.Fatalf("generateExportExcel failed: %v", err)
	}

	if len(excelBytes) == 0 {
		t.Fatal("generateExportExcel produced 0 bytes")
	}

	f, err := excelize.OpenReader(bytes.NewReader(excelBytes))
	if err != nil {
		t.Fatalf("failed to open generated excel: %v", err)
	}
	defer f.Close()

	// Verifikasi Sheet 1: Ringkasan (User-level: No, Nama Pengguna, Role Pengguna, Total Sesi)
	sheet1 := "Ringkasan"
	title1, _ := f.GetCellValue(sheet1, "A9")
	if title1 != "RINGKASAN EKSEKUTIF AUDIT LOG AKTIVITAS PENGGUNA" {
		t.Errorf("expected title in Ringkasan A9, got %q", title1)
	}

	hSumName, _ := f.GetCellValue(sheet1, "B15")
	if hSumName != "Nama Pengguna" {
		t.Errorf("expected 'Nama Pengguna' in Ringkasan B15, got %q", hSumName)
	}
	hSumRole, _ := f.GetCellValue(sheet1, "C15")
	if hSumRole != "Role Pengguna" {
		t.Errorf("expected 'Role Pengguna' in Ringkasan C15, got %q", hSumRole)
	}
	hSumTotal, _ := f.GetCellValue(sheet1, "D15")
	if hSumTotal != "Total Sesi" {
		t.Errorf("expected 'Total Sesi' in Ringkasan D15, got %q", hSumTotal)
	}

	// Verifikasi Sheet 2: Riwayat Sesi (Detail - SAMA PERSIS DENGAN PDF 9 Kolom)
	sheet2 := "Riwayat Sesi"
	title2, _ := f.GetCellValue(sheet2, "A9")
	if title2 != "RIWAYAT DETAIL AUDIT LOG AKTIVITAS SESI PENGGUNA" {
		t.Errorf("expected title in Riwayat Sesi A9, got %q", title2)
	}

	metaLabel1, _ := f.GetCellValue(sheet2, "A11")
	if metaLabel1 != "Rentang Tanggal" {
		t.Errorf("expected 'Rentang Tanggal' in A11, got %q", metaLabel1)
	}

	metaRole, _ := f.GetCellValue(sheet2, "A12")
	if metaRole != "Filter Role" {
		t.Errorf("expected 'Filter Role' in A12, got %q", metaRole)
	}

	h1, _ := f.GetCellValue(sheet2, "A15")
	if h1 != "No" {
		t.Errorf("expected header 'No' in A15, got %q", h1)
	}

	hName, _ := f.GetCellValue(sheet2, "B15")
	if hName != "Nama Pengguna" {
		t.Errorf("expected header 'Nama Pengguna' in B15, got %q", hName)
	}

	hNIK, _ := f.GetCellValue(sheet2, "C15")
	if hNIK != "NIK" {
		t.Errorf("expected header 'NIK' in C15, got %q", hNIK)
	}

	hIP, _ := f.GetCellValue(sheet2, "D15")
	if hIP != "IP Address" {
		t.Errorf("expected header 'IP Address' in D15, got %q", hIP)
	}

	hRole, _ := f.GetCellValue(sheet2, "E15")
	if hRole != "Role" {
		t.Errorf("expected header 'Role' in E15, got %q", hRole)
	}

	hLogin, _ := f.GetCellValue(sheet2, "F15")
	if hLogin != "Waktu Login" {
		t.Errorf("expected header 'Waktu Login' in F15, got %q", hLogin)
	}

	hLogout, _ := f.GetCellValue(sheet2, "G15")
	if hLogout != "Waktu Logout" {
		t.Errorf("expected header 'Waktu Logout' in G15, got %q", hLogout)
	}

	dName, _ := f.GetCellValue(sheet2, "B16")
	if dName != "Rani Ekasari Pratiwi" {
		t.Errorf("expected 'Rani Ekasari Pratiwi' in B16, got %q", dName)
	}

	// Pastikan importExcel dapat membaca berkas ini kembali (Roundtrip)
	result, err := svc.importExcel(excelBytes)
	if err != nil {
		t.Fatalf("importExcel failed to read generated excel: %v", err)
	}
	if result.ImportedRecords != 2 {
		t.Errorf("expected ImportedRecords 2, got %d (failed: %d, skipped: %d)", result.ImportedRecords, result.FailedRecords, result.SkippedRecords)
	}
}

func TestAuditLogExportFormatStrictness(t *testing.T) {
	svc := &AuditLogService{}

	// format = excel harus ditolak
	_, _, _, err := svc.ExportAuditLogs("", "", "", "", "excel")
	if err == nil {
		t.Error("expected error for format='excel', got nil")
	}

	// format = csv harus ditolak
	_, _, _, err = svc.ExportAuditLogs("", "", "", "", "csv")
	if err == nil {
		t.Error("expected error for format='csv', got nil")
	}
}

func TestAuditLogExportCanonicalNamingAndRoleFilter(t *testing.T) {
	svc := &AuditLogService{}

	// 1. Semua Role tanpa tanggal
	_, fn1, _, err := svc.ExportAuditLogs("", "", "", "", "xlsx")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected1 := "Riwayat Audit Log Aktivitas Pengguna (Semua Periode).xlsx"
	if fn1 != expected1 {
		t.Errorf("expected filename %q, got %q", expected1, fn1)
	}

	// 2. Single Role dengan rentang tanggal
	_, fn2, _, err := svc.ExportAuditLogs("", "IT Support", "2026-11-03", "2026-11-04", "pdf")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected2 := "Riwayat Audit Log IT Support (03-11-2026 sd 04-11-2026).pdf"
	if fn2 != expected2 {
		t.Errorf("expected filename %q, got %q", expected2, fn2)
	}

	// 3. Multiple Roles
	_, fn3, _, err := svc.ExportAuditLogs("", "IT Support, Super Admin", "2026-11-03", "2026-11-03", "xlsx")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected3 := "Riwayat Audit Log (IT Support, Super Admin) (03-11-2026).xlsx"
	if fn3 != expected3 {
		t.Errorf("expected filename %q, got %q", expected3, fn3)
	}
}

func TestAuditLogSummaryRoleOrdering(t *testing.T) {
	loc := time.FixedZone("WIB", 7*3600)
	svc := &AuditLogService{}

	now := time.Now()
	dummyLogs := []model.AuditLog{
		{Name: "Zulkifli", NIK: "1001", Role: "Manajemen", LoginAt: now},
		{Name: "Budi", NIK: "1002", Role: "IT Support", LoginAt: now},
		{Name: "Agung", NIK: "1003", Role: "Super Admin", LoginAt: now},
		{Name: "Andi", NIK: "1004", Role: "IT Support", LoginAt: now},
	}

	excelBytes, err := svc.generateExportExcel(dummyLogs, "", "", "", loc)
	if err != nil {
		t.Fatalf("failed: %v", err)
	}

	f, err := excelize.OpenReader(bytes.NewReader(excelBytes))
	if err != nil {
		t.Fatalf("failed: %v", err)
	}
	defer f.Close()

	// Sheet 1: Ringkasan wajib urut: Super Admin -> IT Support (Andi, Budi) -> Manajemen (Zulkifli)
	u1, _ := f.GetCellValue("Ringkasan", "B16")
	r1, _ := f.GetCellValue("Ringkasan", "C16")
	if u1 != "Agung" || r1 != "Super Admin" {
		t.Errorf("expected Row 16 to be Agung Super Admin, got %s %s", u1, r1)
	}

	u2, _ := f.GetCellValue("Ringkasan", "B17")
	r2, _ := f.GetCellValue("Ringkasan", "C17")
	if u2 != "Andi" || r2 != "IT Support" {
		t.Errorf("expected Row 17 to be Andi IT Support, got %s %s", u2, r2)
	}

	u3, _ := f.GetCellValue("Ringkasan", "B18")
	r3, _ := f.GetCellValue("Ringkasan", "C18")
	if u3 != "Budi" || r3 != "IT Support" {
		t.Errorf("expected Row 18 to be Budi IT Support, got %s %s", u3, r3)
	}

	u4, _ := f.GetCellValue("Ringkasan", "B19")
	r4, _ := f.GetCellValue("Ringkasan", "C19")
	if u4 != "Zulkifli" || r4 != "Manajemen" {
		t.Errorf("expected Row 19 to be Zulkifli Manajemen, got %s %s", u4, r4)
	}
}

func TestAuditLogServiceActivityAndReaperNilSafe(t *testing.T) {
	svc := &AuditLogService{}

	// Nil repo should safely return nil or 0 without panic
	if err := svc.RecordActivity(uuid.New()); err != nil {
		t.Errorf("expected nil error on nil repo RecordActivity, got %v", err)
	}
	if err := svc.RecordLogout(uuid.New()); err != nil {
		t.Errorf("expected nil error on nil repo RecordLogout, got %v", err)
	}
	count, err := svc.ReapExpiredSessions()
	if err != nil || count != 0 {
		t.Errorf("expected 0 count and nil error on nil repo ReapExpiredSessions, got %d, %v", count, err)
	}
	reconciled, err := svc.ReconcileHistoricalSessions()
	if err != nil || reconciled != 0 {
		t.Errorf("expected 0 count and nil error on nil repo ReconcileHistoricalSessions, got %d, %v", reconciled, err)
	}
}

func TestAuditLogImportDeduplication(t *testing.T) {
	svc := &AuditLogService{}

	// Format .csv harus ditolak secara ketat
	_, err := svc.ImportAuditLogs([]byte("No,Nama\n1,Test"), "test.csv")
	if err == nil {
		t.Error("expected error for csv import, got nil")
	}

	// Buat Excel dengan 2 baris data sama persis (duplikat dalam satu berkas)
	f := excelize.NewFile()
	sheet := "Riwayat Sesi"
	f.SetSheetName("Sheet1", sheet)
	headers := []string{"No", "Nama Pengguna", "NIK", "IP Address", "Role", "Waktu Login", "Waktu Logout"}
	for i, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 15)
		f.SetCellValue(sheet, cell, h)
	}

	// Baris 16
	f.SetCellValue(sheet, "A16", 1)
	f.SetCellValue(sheet, "B16", "Rani Ekasari Pratiwi")
	f.SetCellValue(sheet, "C16", "0518.02163")
	f.SetCellValue(sheet, "D16", "192.168.1.15")
	f.SetCellValue(sheet, "E16", "IT Support")
	f.SetCellValue(sheet, "F16", "03/11/2026 15:00:00")
	f.SetCellValue(sheet, "G16", "03/11/2026 15:07:00")

	// Baris 17 (Identik / Duplikat dari Baris 16)
	f.SetCellValue(sheet, "A17", 2)
	f.SetCellValue(sheet, "B17", "Rani Ekasari Pratiwi")
	f.SetCellValue(sheet, "C17", "0518.02163")
	f.SetCellValue(sheet, "D17", "192.168.1.15")
	f.SetCellValue(sheet, "E17", "IT Support")
	f.SetCellValue(sheet, "F17", "03/11/2026 15:00:00")
	f.SetCellValue(sheet, "G17", "03/11/2026 15:07:00")

	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatalf("failed to write buffer: %v", err)
	}

	res, err := svc.ImportAuditLogs(buf.Bytes(), "audit_dedup.xlsx")
	if err != nil {
		t.Fatalf("ImportAuditLogs failed: %v", err)
	}

	if res.ImportedRecords != 1 {
		t.Errorf("expected 1 imported record, got %d", res.ImportedRecords)
	}
	if res.SkippedRecords != 1 {
		t.Errorf("expected 1 skipped duplicate record, got %d", res.SkippedRecords)
	}
	if res.TotalRecords != 2 {
		t.Errorf("expected 2 total records, got %d", res.TotalRecords)
	}
}

func TestAuditLogPDFImportRoundtrip(t *testing.T) {
	loc := time.FixedZone("WIB", 7*3600)
	svc := &AuditLogService{}

	now := time.Date(2026, 11, 3, 14, 0, 0, 0, loc)
	logout := now.Add(30 * time.Minute)
	dummyLogs := []model.AuditLog{
		{
			Name:      "Rani Ekasari Pratiwi",
			NIK:       "0518.02163",
			Role:      "IT Support",
			IPAddress: "192.168.1.15",
			LoginAt:   now,
			LogoutAt:  &logout,
		},
		{
			Name:      "Agung Sunaryo",
			NIK:       "0715.02124",
			Role:      "Super Admin",
			IPAddress: "192.168.1.10",
			LoginAt:   now.Add(-2 * time.Hour),
			LogoutAt:  nil,
		},
	}

	pdfBytes, err := svc.generateExportPDF(dummyLogs, "IT Support", "2026-11-03", "2026-11-04", loc)
	if err != nil {
		t.Fatalf("generateExportPDF failed: %v", err)
	}

	res, err := svc.ImportAuditLogs(pdfBytes, "audit.pdf")
	if err != nil {
		t.Fatalf("ImportAuditLogs(PDF) failed: %v", err)
	}

	if res.ImportedRecords != 2 {
		t.Errorf("expected 2 imported records from PDF, got %d (failed: %d, skipped: %d)", res.ImportedRecords, res.FailedRecords, res.SkippedRecords)
	}
}


