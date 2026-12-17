package service

import (
	"bytes"
	"testing"
	"time"

	"server-room-auth/internal/model"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
)

func TestServerAccessPurposeValidation(t *testing.T) {
	svc := NewServerAccessService(nil)

	// 1. Pastikan seluruh 10 opsi resmi valid
	options := svc.GetPurposeOptions()
	if len(options) != 10 {
		t.Fatalf("Jumlah opsi tujuan kunjungan wajib 10, didapat: %d", len(options))
	}

	for _, opt := range options {
		canonical, err := svc.ValidateAndNormalizePurpose(opt)
		if err != nil {
			t.Errorf("Opsi resmi '%s' seharusnya valid, tetapi gagal: %v", opt, err)
		}
		if canonical != opt {
			t.Errorf("Kanonisasi opsi '%s' salah, didapat: '%s'", opt, canonical)
		}
	}

	// 2. Pastikan variasi "Audit Sistem (Guest,Kunjungan Kemenkes,BPJS,Akreditasi RS)" diterima dan dinormalisasi ke "Audit Sistem"
	auditExtended := "Audit Sistem (Guest,Kunjungan Kemenkes,BPJS,Akreditasi RS)"
	canonicalAudit, errAudit := svc.ValidateAndNormalizePurpose(auditExtended)
	if errAudit != nil {
		t.Errorf("Variasi Audit Sistem lengkap seharusnya valid, error: %v", errAudit)
	}
	if canonicalAudit != model.PurposeAuditSistem {
		t.Errorf("Expected '%s', got '%s'", model.PurposeAuditSistem, canonicalAudit)
	}

	// 3. Pastikan input sembarang di luar 10 opsi ditolak
	invalidInputs := []string{
		"",
		"   ",
		"Makan Siang",
		"Numpang Lewat",
		"Restart Router",
	}
	for _, inv := range invalidInputs {
		if _, err := svc.ValidateAndNormalizePurpose(inv); err != ErrInvalidAccessPurpose {
			t.Errorf("Input tidak sah '%s' wajib ditolak dengan ErrInvalidAccessPurpose, didapat: %v", inv, err)
		}
	}
}

func TestExtractHikvisionXMLFallback(t *testing.T) {
	xmlPayload := `
	<EventNotificationAlert version="2.0" xmlns="http://www.hikvision.com/ver20/XMLSchema">
		<ipAddress>192.168.10.201</ipAddress>
		<dateTime>2026-11-18T15:01:00+07:00</dateTime>
		<eventType>AccessControllerEvent</eventType>
		<AccessControllerEvent>
			<name>Agung Sunaryo</name>
			<employeeNoString>0715.02124</employeeNoString>
		</AccessControllerEvent>
	</EventNotificationAlert>`

	parsed := extractHikvisionFromTextOrXML(xmlPayload)
	if parsed.Name != "Agung Sunaryo" {
		t.Errorf("Expected Name 'Agung Sunaryo', got '%s'", parsed.Name)
	}
	if parsed.EmployeeNoString != "0715.02124" {
		t.Errorf("Expected EmployeeNoString '0715.02124', got '%s'", parsed.EmployeeNoString)
	}
	if parsed.DateTime != "2026-11-18T15:01:00+07:00" {
		t.Errorf("Expected DateTime '2026-11-18T15:01:00+07:00', got '%s'", parsed.DateTime)
	}
}

func TestHikvisionWorkerHelpers(t *testing.T) {
	// Jam dinding di mesin Hikvision (walau berlabel +08:00) harus tetap dibaca sesuai angka jam WIB-nya
	parsedTime := parseHikvisionWallClockWIB("2026-11-18T12:52:22+08:00")
	if parsedTime.Hour() != 12 || parsedTime.Minute() != 52 || parsedTime.Second() != 22 {
		t.Errorf("Waktu jam dinding WIB tidak sesuai: %v", parsedTime)
	}

	if mapMinorToVerifyMode(38) != "Fingerprint" {
		t.Errorf("Expected Fingerprint for minor 38, got %s", mapMinorToVerifyMode(38))
	}
	if mapMinorToVerifyMode(75) != "Face" {
		t.Errorf("Expected Face for minor 75, got %s", mapMinorToVerifyMode(75))
	}
	if !isFailedAuthMinor(39) {
		t.Errorf("Minor 39 seharusnya ditandai gagal (Fingerprint compare fail)")
	}
	if isFailedAuthMinor(38) {
		t.Errorf("Minor 38 seharusnya ditandai sukses (Fingerprint compare pass)")
	}
}

func TestGetActiveAccessForUserNilState(t *testing.T) {
	svc := NewServerAccessService(nil)
	res, err := svc.GetActiveAccessForUser(uuid.New())
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	if res != nil {
		t.Errorf("Expected nil when no active access, got: %+v", res)
	}
}

func TestServerAccessExportFormatStrictness(t *testing.T) {
	svc := NewServerAccessService(nil)

	// 1. Format xlsx wajib berhasil
	bytesXlsx, filename, errXlsx := svc.ExportAccessHistory("2026-11-22", "2026-11-25", "", "xlsx")
	if errXlsx != nil {
		t.Fatalf("Format xlsx seharusnya valid, didapat error: %v", errXlsx)
	}
	if len(bytesXlsx) == 0 {
		t.Fatal("File xlsx yang dihasilkan kosong")
	}
	expectedName := "Riwayat Akses Server (22-11-2026 sd 25-11-2026).xlsx"
	if filename != expectedName {
		t.Errorf("Expected filename '%s', got '%s'", expectedName, filename)
	}

	// 2. Format selain xlsx (pdf, csv, excel, docx) wajib ditolak dengan ErrServerAccessExportXlsxOnly
	for _, invalidFmt := range []string{"pdf", "csv", "excel", "docx"} {
		if _, _, err := svc.ExportAccessHistory("", "", "", invalidFmt); err != ErrServerAccessExportXlsxOnly {
			t.Errorf("Format '%s' wajib ditolak dengan ErrServerAccessExportXlsxOnly, didapat: %v", invalidFmt, err)
		}
	}
}

func TestServerAccessExportExcelGenerationAndSignatureRule(t *testing.T) {
	svc := NewServerAccessService(nil)
	loc := time.FixedZone("WIB", 7*3600)

	entry1 := time.Date(2026, 11, 25, 15, 1, 0, 0, loc)
	exit1 := time.Date(2026, 11, 25, 15, 10, 0, 0, loc)
	purpose1 := "Monitoring Integrasi"

	entry2 := time.Date(2026, 11, 25, 16, 0, 0, 0, loc)
	purpose2 := "Backup dan Recovery"

	records := []model.ServerAccess{
		{
			ID:        uuid.New(),
			UserID:    uuid.New(),
			NIK:       "0518.02163",
			Purpose:   &purpose1,
			EntryTime: &entry1,
			ExitTime:  &exit1, // Sesi selesai (Jam Keluar terisi -> TTD wajib disematkan)
			User: &model.User{
				Nama: "Rani Ekasari Pratiwi",
				Role: "IT Support",
				NIK:  "0518.02163",
			},
		},
		{
			ID:        uuid.New(),
			UserID:    uuid.New(),
			NIK:       "0715.02124",
			Purpose:   &purpose2,
			EntryTime: &entry2,
			ExitTime:  nil, // Sesi masih aktif (Jam Keluar kosong -> TTD belum boleh terisi, harus '-')
			User: &model.User{
				Nama: "Agung Sunaryo",
				Role: "Super Admin",
				NIK:  "0715.02124",
			},
		},
	}

	excelBytes, err := svc.generateServerAccessExcel(records, &entry1, &entry2, time.Now().In(loc))
	if err != nil {
		t.Fatalf("Gagal membuat excel riwayat akses: %v", err)
	}

	f, errOpen := excelize.OpenReader(bytes.NewReader(excelBytes))
	if errOpen != nil {
		t.Fatalf("Gagal membuka hasil excel: %v", errOpen)
	}
	defer f.Close()

	sheetName := "Riwayat Akses"

	// Verifikasi Kop Surat Native (Baris 1-4 ter-merge penuh A1:J4 & Judul pada A7)
	kopChecks := map[string]string{
		"A1": "RUMAH SAKIT CITRA HUSADA JEMBER",
		"A2": "Jl. Teratai No. 22 Jember",
		"A3": "Telp. (0331) 486200 Fax. (0331) 427088",
		"A4": "Website : www.rscitrahusada.com  Email : rs_citrahusada@yahoo.co.id",
		"A7": "FORMULIR PENCATATAN AKSES RUANG SERVER",
	}
	for cell, expected := range kopChecks {
		val, _ := f.GetCellValue(sheetName, cell)
		if val != expected {
			t.Errorf("Kop Surat %s diharapkan '%s', didapat '%s'", cell, expected, val)
		}
	}

	// Pastikan Hyperlink aktif pada A4
	hasLink, linkTarget, _ := f.GetCellHyperLink(sheetName, "A4")
	if !hasLink || linkTarget != "http://www.rscitrahusada.com/" {
		t.Errorf("Sel A4 wajib memiliki hyperlink 'http://www.rscitrahusada.com/', didapat hasLink=%v, target=%s", hasLink, linkTarget)
	}

	// Pastikan Logo RS (C1) dan Logo KARS (H1) tersemat sebagai logo individual
	picsLogoRS, _ := f.GetPictures(sheetName, "C1")
	if len(picsLogoRS) == 0 {
		t.Errorf("Sel C1 seharusnya memiliki gambar Logo RS Citra Husada")
	}
	picsLogoKars, _ := f.GetPictures(sheetName, "H1")
	if len(picsLogoKars) == 0 {
		t.Errorf("Sel H1 seharusnya memiliki gambar Logo KARS Akreditasi")
	}

	// Verifikasi Kotak Metadata Resmi RS Citra Husada (Baris 9 & 10)
	metaChecks := map[string]string{
		"A9":  "Rentang Tanggal",
		"F9":  "Tanggal Cetak",
		"A10": "Lokasi Ruangan",
		"C10": ": Ruang Server RS Citra Husada",
		"F10": "Jumlah Data",
		"H10": ": 2 Aktivitas Akses",
	}
	for cell, expected := range metaChecks {
		val, _ := f.GetCellValue(sheetName, cell)
		if val != expected {
			t.Errorf("Metadata %s diharapkan '%s', didapat '%s'", cell, expected, val)
		}
	}

	// Verifikasi Header Bertingkat (Baris 12 & 13)
	headerChecks := map[string]string{
		"A12": "No",
		"B12": "Nama",
		"C12": "Role",
		"D12": "IDENTITAS",
		"D13": "JENIS IDENTITAS",
		"E13": "NO. IDENTITAS",
		"F12": "WAKTU",
		"F13": "TANGGAL",
		"G13": "JAM MASUK",
		"H13": "JAM KELUAR",
		"I12": "TUJUAN",
		"J12": "TTD",
	}
	for cell, expected := range headerChecks {
		val, _ := f.GetCellValue(sheetName, cell)
		if val != expected {
			t.Errorf("Header %s diharapkan '%s', didapat '%s'", cell, expected, val)
		}
	}

	// Verifikasi Baris 1 (Row 14 - Rani Ekasari Pratiwi, sudah keluar)
	row1Checks := map[string]string{
		"A14": "1",
		"B14": "Rani Ekasari Pratiwi",
		"C14": "IT Support",
		"D14": "ID Card",
		"E14": "0518.02163",
		"F14": "25/11/2026",
		"G14": "15:01 WIB",
		"H14": "15:10 WIB",
		"I14": "Monitoring Integrasi",
	}
	for cell, expected := range row1Checks {
		val, _ := f.GetCellValue(sheetName, cell)
		if val != expected {
			t.Errorf("Sel %s diharapkan '%s', didapat '%s'", cell, expected, val)
		}
	}

	// Pastikan Kolom I (TUJUAN) dan Kolom J (TTD) rata tengah (Horizontal = center)
	styleID_I14, _ := f.GetCellStyle(sheetName, "I14")
	style_I14, _ := f.GetStyle(styleID_I14)
	if style_I14 == nil || style_I14.Alignment == nil || style_I14.Alignment.Horizontal != "center" {
		t.Errorf("Sel I14 (TUJUAN) wajib rata tengah (Horizontal: center)")
	}

	styleID_J14, _ := f.GetCellStyle(sheetName, "J14")
	style_J14, _ := f.GetStyle(styleID_J14)
	if style_J14 == nil || style_J14.Alignment == nil || style_J14.Alignment.Horizontal != "center" {
		t.Errorf("Sel J14 (TTD) wajib rata tengah (Horizontal: center)")
	}

	// Pastikan gambar TTD tersemat pada J14 karena ExitTime != nil
	pics1, errPic1 := f.GetPictures(sheetName, "J14")
	if errPic1 != nil || len(pics1) == 0 {
		t.Errorf("Sel J14 seharusnya memiliki gambar tanda tangan karena jam keluar sudah terisi, err=%v, len=%d", errPic1, len(pics1))
	}

	// Verifikasi Baris 2 (Row 15 - Agung Sunaryo, jam masuk lebih baru & belum keluar / ExitTime == nil)
	row2Checks := map[string]string{
		"A15": "2",
		"B15": "Agung Sunaryo",
		"F15": "25/11/2026",
		"G15": "16:00 WIB",
		"H15": "-",
		"J15": "-",
	}
	for cell, expected := range row2Checks {
		val, _ := f.GetCellValue(sheetName, cell)
		if val != expected {
			t.Errorf("Sel %s diharapkan '%s', didapat '%s'", cell, expected, val)
		}
	}
	pics2, _ := f.GetPictures(sheetName, "J15")
	if len(pics2) != 0 {
		t.Errorf("Sel J15 TIDAK BOLEH memiliki gambar TTD karena jam keluar belum terisi, didapat %d gambar", len(pics2))
	}
}

func TestMapServerAccessToActiveDTO_CanSubmitPurposeStates(t *testing.T) {
	now := time.Now().UTC()
	exp := now.Add(30 * time.Minute)
	purpose := model.PurposeMonitoringServer

	// 1. Menunggu Masuk (sudah isi tujuan) -> terkunci view-only (can_submit_purpose = false)
	pending := &model.ServerAccess{
		ID:        uuid.New(),
		UserID:    uuid.New(),
		NIK:       "0432.00000",
		Purpose:   &purpose,
		EntryTime: nil,
		ExpiresAt: &exp,
		Status:    model.ServerAccessStatusPendingEntry,
	}
	dtoPending := mapServerAccessToActiveDTO(pending)
	if dtoPending.CanSubmitPurpose {
		t.Errorf("status Menunggu Masuk harus terkunci (can_submit_purpose=false)")
	}
	if dtoPending.EntryTime != nil {
		t.Errorf("status Menunggu Masuk wajib memiliki entry_time=nil")
	}

	// 2. Sedang Berlangsung + sudah punya tujuan -> terkunci view-only
	inProgLocked := &model.ServerAccess{
		ID:        uuid.New(),
		UserID:    uuid.New(),
		NIK:       "0432.00000",
		Purpose:   &purpose,
		EntryTime: &now,
		Status:    model.ServerAccessStatusInProgress,
	}
	if mapServerAccessToActiveDTO(inProgLocked).CanSubmitPurpose {
		t.Errorf("status Sedang Berlangsung yang sudah punya tujuan harus terkunci")
	}

	// 3. Sedang Berlangsung + belum punya tujuan (Pilihan A: darurat langsung fingerprint) -> boleh isi 1x
	inProgFallback := &model.ServerAccess{
		ID:        uuid.New(),
		UserID:    uuid.New(),
		NIK:       "0432.00000",
		Purpose:   nil,
		EntryTime: &now,
		Status:    model.ServerAccessStatusInProgress,
	}
	if !mapServerAccessToActiveDTO(inProgFallback).CanSubmitPurpose {
		t.Errorf("Pilihan A: Sedang Berlangsung tanpa tujuan harus masih bisa isi tujuan 1x (can_submit_purpose=true)")
	}

	// 4. Selesai -> tidak boleh submit lagi
	exit := now.Add(10 * time.Minute)
	completed := &model.ServerAccess{
		ID:        uuid.New(),
		UserID:    uuid.New(),
		NIK:       "0432.00000",
		Purpose:   nil,
		EntryTime: &now,
		ExitTime:  &exit,
		Status:    model.ServerAccessStatusCompleted,
	}
	if mapServerAccessToActiveDTO(completed).CanSubmitPurpose {
		t.Errorf("status Selesai tidak boleh bisa submit tujuan")
	}
}

func TestServerAccessService_MonitorWatermarkAndMapping(t *testing.T) {
	svc := NewServerAccessService(nil)
	t1 := time.Date(2026, 12, 8, 13, 0, 0, 0, time.UTC)
	t2 := t1.Add(5 * time.Minute)

	// 1. Watermark maju secara monotonik (tidak boleh mundur ke waktu lebih lama)
	if svc.getMonitorClearedAfter() != nil {
		t.Fatalf("watermark awal harus nil")
	}
	svc.advanceMonitorClearedAfter(t2)
	svc.advanceMonitorClearedAfter(t1)
	wm := svc.getMonitorClearedAfter()
	if wm == nil || !wm.Equal(t2) {
		t.Fatalf("watermark diharapkan tetap %v, didapat %v", t2, wm)
	}

	// 2. Mapping DTO monitor bersih (id primer, user_id FK, can_submit_purpose)
	id1 := uuid.New()
	entry := t2
	rec := &model.ServerAccess{
		ID:               id1,
		UserID:           uuid.New(),
		NIK:              "0432.00000",
		Purpose:          nil,
		EntryTime:        &entry,
		ExitTime:         nil,
		VerificationMode: "Fingerprint",
		Status:           model.ServerAccessStatusInProgress,
		User: &model.User{
			Nama: "Nabil",
			Role: model.RoleSuperAdmin,
			NIK:  "0432.00000",
		},
	}
	dto := mapServerAccessToMonitorDTO(rec)
	if dto.ID != id1 || dto.Name != "Nabil" || !dto.CanSubmitPurpose {
		t.Fatalf("hasil mapServerAccessToMonitorDTO tidak sesuai: %+v", dto)
	}

	// 3. Catat event keluar asli dan pastikan terbaca dalam window 60 detik lalu kedaluwarsa setelahnya
	exitTime := t2.Add(15 * time.Minute)
	rec.ExitTime = &exitTime
	svc.recordMonitorExit(rec, exitTime)

	recent := svc.getRecentMonitorExit(exitTime.Add(30 * time.Second))
	if recent == nil || recent.ID != id1 || recent.Name != "Nabil" {
		t.Fatalf("event keluar dalam 60 detik harus terbaca, didapat: %+v", recent)
	}

	expired := svc.getRecentMonitorExit(exitTime.Add(61 * time.Second))
	if expired != nil {
		t.Fatalf("event keluar lewat 60 detik harus otomatis bersih (nil), didapat: %+v", expired)
	}
}

