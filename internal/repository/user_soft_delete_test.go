package repository

import (
	"errors"
	"testing"
	"time"

	"server-room-auth/internal/model"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestUserSoftDelete_PreservesHistoryClosesSessionsAndAllowsNIKReuse(t *testing.T) {
	db := openTestPostgresDB(t)
	if err := db.AutoMigrate(&model.User{}, &model.AuditLog{}, &model.SessionPresence{}, &model.ServerAccess{}); err != nil {
		t.Fatalf("gagal AutoMigrate tabel uji: %v", err)
	}
	if db.Dialector != nil && db.Dialector.Name() == "postgres" {
		_ = db.Exec("ALTER TABLE server_accesses ALTER COLUMN entry_time DROP NOT NULL;").Error
		_ = db.Exec("ALTER TABLE users DROP CONSTRAINT IF EXISTS uni_users_nik;").Error
		_ = db.Exec("DROP INDEX IF EXISTS idx_users_nik;").Error
		_ = db.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_users_nik_active ON users (nik) WHERE deleted_at IS NULL;").Error
	}

	userRepo := NewUserRepository(db)
	auditRepo := NewAuditLogRepository(db)
	accessRepo := NewServerAccessRepository(db)
	sensorRepo := NewSensorRepository(db)

	testNIK := "9988." + uuid.NewString()[:5]
	testName := "Akun Uji Soft Delete " + uuid.NewString()[:6]
	userID := uuid.New()
	now := time.Now().UTC()

	targetUser := model.User{
		ID:           userID,
		NIK:          testNIK,
		Nama:         testName,
		Role:         model.RoleEngineering,
		Jabatan:      "Umum RT",
		Unit:         "Umum RT",
		TipePegawai:  model.EmployeeTypeInternal,
		NoHP:         "081234567890",
		PasswordHash: "hashed-secret",
		SignatureURL: "/uploads/signatures/ttd_test_softdelete.png",
		IsActive:     true,
	}
	if err := userRepo.CreateUser(&targetUser); err != nil {
		t.Fatalf("gagal membuat user uji: %v", err)
	}

	jti := "jti-softdel-" + uuid.NewString()[:8]
	tabID := uuid.New()
	auditID := uuid.New()
	closedAccessID := uuid.New()
	openAccessID := uuid.New()

	t.Cleanup(func() {
		db.Unscoped().Where("user_id = ?", userID).Delete(&model.ServerAccess{})
		db.Unscoped().Where("session_jti = ?", jti).Delete(&model.SessionPresence{})
		db.Unscoped().Where("id = ?", auditID).Delete(&model.AuditLog{})
		db.Unscoped().Where("nik = ?", testNIK).Delete(&model.User{})
	})

	// 1. Buat sesi login aktif (audit_logs + session_presences)
	activeAudit := model.AuditLog{
		ID:         auditID,
		UserID:     &userID,
		SessionJTI: &jti,
		Name:       targetUser.Nama,
		NIK:        targetUser.NIK,
		Role:       targetUser.Role,
		IPAddress:  "192.168.10.99",
		LoginAt:    now.Add(-10 * time.Minute),
	}
	if err := auditRepo.Create(&activeAudit); err != nil {
		t.Fatalf("gagal membuat audit log aktif: %v", err)
	}
	if err := auditRepo.UpsertTabPresence(jti, tabID, now); err != nil {
		t.Fatalf("gagal membuat presence tab: %v", err)
	}

	// 2. Buat riwayat ServerAccess selesai & sesi Sedang Berlangsung yang masih terbuka
	purpose := model.PurposeMaintenanceServer
	entry1 := now.Add(-2 * time.Hour)
	exit1 := now.Add(-1 * time.Hour)
	entry2 := now.Add(-5 * time.Minute)
	if err := db.Create(&model.ServerAccess{
		ID:               closedAccessID,
		UserID:           userID,
		NIK:              targetUser.NIK,
		Purpose:          &purpose,
		EntryTime:        &entry1,
		ExitTime:         &exit1,
		VerificationMode: "Fingerprint",
		Status:           model.ServerAccessStatusCompleted,
	}).Error; err != nil {
		t.Fatalf("gagal membuat server access selesai: %v", err)
	}
	if err := db.Create(&model.ServerAccess{
		ID:               openAccessID,
		UserID:           userID,
		NIK:              targetUser.NIK,
		Purpose:          &purpose,
		EntryTime:        &entry2,
		ExitTime:         nil,
		VerificationMode: "Fingerprint",
		Status:           model.ServerAccessStatusInProgress,
	}).Error; err != nil {
		t.Fatalf("gagal membuat server access terbuka: %v", err)
	}

	// 3. Jalankan SoftDeleteUser -> wajib bebas SQLSTATE 23503!
	if err := userRepo.SoftDeleteUser(userID, now); err != nil {
		t.Fatalf("SoftDeleteUser gagal (tidak boleh SQLSTATE 23503): %v", err)
	}

	// 4. User wajib hilang dari pencarian aktif, daftar user, dan kandidat PIC
	if _, err := userRepo.FindByNIK(testNIK); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Errorf("user terhapus seharusnya tidak ditemukan oleh FindByNIK, didapat err=%v", err)
	}
	if _, err := userRepo.FindByID(userID.String()); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Errorf("user terhapus seharusnya tidak ditemukan oleh FindByID, didapat err=%v", err)
	}
	usersList, _, err := userRepo.GetAllUsers(testNIK, "", "", 1, 10)
	if err != nil || len(usersList) != 0 {
		t.Errorf("user terhapus tidak boleh muncul di GetAllUsers, len=%d err=%v", len(usersList), err)
	}
	pics, err := userRepo.GetPICCandidates()
	if err != nil {
		t.Fatalf("GetPICCandidates error: %v", err)
	}
	for _, p := range pics {
		if p.ID == userID {
			t.Errorf("user terhapus tidak boleh muncul di kandidat PIC")
		}
	}

	// 5. Sesi web aktif wajib langsung terputus & Hikvision menolak fingerprint baru
	closed, err := auditRepo.IsSessionClosed(jti)
	if err != nil || !closed {
		t.Errorf("sesi login user terhapus wajib langsung tertutup (IsSessionClosed=true), closed=%v err=%v", closed, err)
	}
	if _, err := accessRepo.FindUserByNameOrNIK(testName); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Errorf("Hikvision FindUserByNameOrNIK wajib menolak user terhapus, err=%v", err)
	}

	// Sesi ServerAccess terbuka wajib otomatis ditutup agar Mode Maintenance tidak macet
	var checkOpen model.ServerAccess
	if err := db.First(&checkOpen, "id = ?", openAccessID).Error; err != nil {
		t.Fatalf("gagal memeriksa server access terbuka: %v", err)
	}
	if checkOpen.Status != model.ServerAccessStatusCompleted || checkOpen.ExitTime == nil {
		t.Errorf("sesi ServerAccess terbuka milik user terhapus wajib ditutup ke Selesai, didapat status=%s exit=%v", checkOpen.Status, checkOpen.ExitTime)
	}
	_ = sensorRepo.HasActiveServerAccess()

	// 6. Audit Log & Riwayat Server Access wajib tetap utuh lengkap dengan Nama, NIK, Role, & SignatureURL
	logs, _, err := auditRepo.GetAll(testNIK, "", "", "", 1, 10)
	if err != nil || len(logs) != 1 || logs[0].Name != testName || logs[0].Role != model.RoleEngineering || logs[0].LogoutAt == nil {
		t.Fatalf("audit log user terhapus wajib tetap utuh & tercatat logout_at, len=%d err=%v logs=%+v", len(logs), err, logs)
	}

	accessHist, _, err := accessRepo.GetAccessHistoryPaged(1, 10, testNIK, nil, nil)
	if err != nil || len(accessHist) != 2 {
		t.Fatalf("riwayat ServerAccess user terhapus wajib tetap utuh (2 baris), len=%d err=%v", len(accessHist), err)
	}
	for _, row := range accessHist {
		if row.User == nil || row.User.Nama != testName || row.User.Role != model.RoleEngineering || row.User.SignatureURL == "" {
			t.Errorf("relasi User (Unscoped) pada riwayat ServerAccess wajib tetap memuat Nama, Role, dan SignatureURL, didapat: %+v", row.User)
		}
	}

	exportList, err := accessRepo.GetAllAccessHistoryForExport(testNIK, nil, nil)
	if err != nil || len(exportList) != 2 || exportList[0].User == nil || exportList[0].User.Nama != testName {
		t.Fatalf("GetAllAccessHistoryForExport wajib tetap memuat Nama & Role user terhapus, len=%d err=%v", len(exportList), err)
	}

	// 7. Pendaftaran ulang NIK yang sebelumnya dihapus wajib berhasil dengan UUID baru tanpa SQLSTATE 23505
	reRegistered := model.User{
		ID:           uuid.New(),
		NIK:          testNIK,
		Nama:         "Pegawai Baru NIK Sama",
		Role:         model.RoleITSupport,
		Jabatan:      "IT Support",
		Unit:         "IT",
		TipePegawai:  model.EmployeeTypeInternal,
		NoHP:         "081234567891",
		PasswordHash: "hashed-new",
		IsActive:     true,
	}
	if err := userRepo.CreateUser(&reRegistered); err != nil {
		t.Fatalf("pendaftaran ulang NIK yang pernah dihapus gagal: %v", err)
	}
	if reRegistered.ID == userID {
		t.Errorf("akun baru hasil daftar ulang NIK wajib memiliki UUID baru")
	}

	// Lookup historis tetap mengembalikan nama akun lama untuk UUID lama
	oldHistUser, err := userRepo.FindByIDIncludingDeleted(userID.String())
	if err != nil || oldHistUser.Nama != testName {
		t.Errorf("FindByIDIncludingDeleted wajib tetap menemukan nama akun lama %q, didapat %+v err=%v", testName, oldHistUser, err)
	}
}
