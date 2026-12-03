package repository

import (
	"errors"
	"testing"
	"time"

	"server-room-auth/internal/model"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestServerAccess_PreEntryLockedFlowAndOptionAFallback(t *testing.T) {
	db := openTestPostgresDB(t)
	if err := db.AutoMigrate(&model.ServerAccess{}); err != nil {
		t.Fatalf("gagal AutoMigrate server_accesses: %v", err)
	}
	if db.Dialector != nil && db.Dialector.Name() == "postgres" {
		_ = db.Exec("ALTER TABLE server_accesses ALTER COLUMN entry_time DROP NOT NULL;").Error
	}

	repo := NewServerAccessRepository(db)
	sensorRepo := NewSensorRepository(db)

	testUser := model.User{
		ID:           uuid.New(),
		NIK:          "TEST-" + uuid.NewString()[:8],
		Nama:         "Pengguna Uji Akses " + uuid.NewString()[:6],
		Role:         model.RoleITSupport,
		PasswordHash: "hashed",
		IsActive:     true,
	}
	if err := db.Create(&testUser).Error; err != nil {
		t.Fatalf("gagal insert user uji: %v", err)
	}
	t.Cleanup(func() {
		db.Where("user_id = ?", testUser.ID).Delete(&model.ServerAccess{})
		db.Where("id = ?", testUser.ID).Delete(&model.User{})
	})

	t0 := time.Now().UTC()

	// 1. User submit tujuan sebelum fingerprint masuk -> status Menunggu Masuk, entry_time=nil, expires_at=t0+30m
	pending, err := repo.SubmitPreEntryPurpose(&testUser, model.PurposeMonitoringServer, t0)
	if err != nil {
		t.Fatalf("SubmitPreEntryPurpose pertama gagal: %v", err)
	}
	if pending.Status != model.ServerAccessStatusPendingEntry {
		t.Fatalf("status diharapkan %q, didapat %q", model.ServerAccessStatusPendingEntry, pending.Status)
	}
	if pending.EntryTime != nil {
		t.Fatalf("entry_time saat Menunggu Masuk wajib nil")
	}
	if pending.ExpiresAt == nil || pending.ExpiresAt.Sub(t0) < 29*time.Minute {
		t.Fatalf("expires_at wajib ~30 menit sejak submit, didapat %v", pending.ExpiresAt)
	}

	// 2. Percobaan submit tujuan kedua saat masih Menunggu Masuk wajib ditolak (view-only lock)
	if _, err := repo.SubmitPreEntryPurpose(&testUser, model.PurposeTroubleshooting, t0.Add(1*time.Minute)); !errors.Is(err, ErrPurposeAlreadyLocked) {
		t.Fatalf("submit kedua saat Menunggu Masuk wajib ditolak ErrPurposeAlreadyLocked, didapat: %v", err)
	}

	// 3. Sesi Menunggu Masuk TIDAK boleh muncul di Riwayat Akses maupun Export
	histPending, _, err := repo.GetAccessHistoryPaged(1, 20, testUser.NIK, nil, nil)
	if err != nil {
		t.Fatalf("GetAccessHistoryPaged gagal: %v", err)
	}
	if len(histPending) != 0 {
		t.Fatalf("sesi Menunggu Masuk tidak boleh tampil di Riwayat Akses, didapat %d baris", len(histPending))
	}

	// 4. Simulasi lewat 30 menit tanpa fingerprint masuk -> Kedaluwarsa -> boleh input tujuan lagi
	reaped, err := repo.ReapExpiredSessions(t0.Add(31 * time.Minute))
	if err != nil || reaped == 0 {
		t.Fatalf("ReapExpiredSessions setelah 31 menit harus menutup sesi Menunggu Masuk, reaped=%d err=%v", reaped, err)
	}
	if _, err := repo.GetActiveAccessByUserID(testUser.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("setelah kedaluwarsa, GetActiveAccessByUserID harus ErrRecordNotFound, didapat: %v", err)
	}

	// 5. Input tujuan baru lagi -> fingerprint masuk dalam 5 menit -> upgrade ke Sedang Berlangsung + langsung masuk Riwayat!
	t1 := time.Now().UTC()
	pending2, err := repo.SubmitPreEntryPurpose(&testUser, model.PurposeMaintenanceServer, t1)
	if err != nil {
		t.Fatalf("SubmitPreEntryPurpose setelah kedaluwarsa gagal: %v", err)
	}

	entryTime := t1.Add(5 * time.Minute)
	entered, actionIn, err := repo.ProcessHikvisionEventTransaction(&testUser, entryTime, "Fingerprint")
	if err != nil {
		t.Fatalf("ProcessHikvisionEventTransaction (ENTRY) gagal: %v", err)
	}
	if actionIn != "ENTRY" || entered.ID != pending2.ID {
		t.Fatalf("tap masuk wajib meng-upgrade baris pending2 (%s), didapat action=%s id=%s", pending2.ID, actionIn, entered.ID)
	}
	if entered.Status != model.ServerAccessStatusInProgress || entered.EntryTime == nil || entered.Purpose == nil || *entered.Purpose != model.PurposeMaintenanceServer {
		t.Fatalf("data setelah tap masuk tidak sesuai: %+v", entered)
	}
	if !sensorRepo.HasActiveServerAccess() {
		t.Errorf("HasActiveServerAccess wajib true saat user sudah fingerprint masuk")
	}

	// Harus langsung tampil di Riwayat & Export begitu sudah masuk (meski belum keluar)
	histIn, _, err := repo.GetAccessHistoryPaged(1, 20, testUser.NIK, nil, nil)
	if err != nil || len(histIn) != 1 {
		t.Fatalf("sesi Sedang Berlangsung wajib langsung tampil di Riwayat Akses, len=%d err=%v", len(histIn), err)
	}

	// Percobaan ubah tujuan saat sudah masuk & tujuan sudah ada -> wajib ditolak!
	if _, err := repo.SubmitPreEntryPurpose(&testUser, model.PurposeAuditSistem, entryTime.Add(1*time.Minute)); !errors.Is(err, ErrPurposeAlreadyLocked) {
		t.Fatalf("ubah tujuan saat Sedang Berlangsung (sudah terisi) wajib ditolak ErrPurposeAlreadyLocked, didapat: %v", err)
	}

	// 6. Fingerprint keluar -> Selesai -> kembali ke kondisi awal (GetActiveAccessByUserID = ErrRecordNotFound)
	exitTime := entryTime.Add(15 * time.Minute)
	exited, actionOut, err := repo.ProcessHikvisionEventTransaction(&testUser, exitTime, "Fingerprint")
	if err != nil || actionOut != "EXIT" || exited.Status != model.ServerAccessStatusCompleted || exited.ExitTime == nil {
		t.Fatalf("ProcessHikvisionEventTransaction (EXIT) gagal: action=%s status=%s exit=%v err=%v", actionOut, exited.Status, exited.ExitTime, err)
	}
	if _, err := repo.GetActiveAccessByUserID(testUser.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("setelah tap keluar, GetActiveAccessByUserID wajib kembali ErrRecordNotFound, didapat: %v", err)
	}

	// 7. Pilihan A Fallback: fingerprint masuk langsung TANPA input tujuan dulu -> boleh isi tujuan 1x -> setelah itu terkunci!
	t2 := exitTime.Add(5 * time.Minute)
	fallbackEntry, actFB, err := repo.ProcessHikvisionEventTransaction(&testUser, t2, "Fingerprint")
	if err != nil || actFB != "ENTRY" || fallbackEntry.Purpose != nil || fallbackEntry.EntryTime == nil {
		t.Fatalf("fallback tap masuk tanpa tujuan gagal: act=%s rec=%+v err=%v", actFB, fallbackEntry, err)
	}
	filled, err := repo.SubmitPreEntryPurpose(&testUser, model.PurposeTroubleshooting, t2.Add(1*time.Minute))
	if err != nil || filled.ID != fallbackEntry.ID || filled.Purpose == nil || *filled.Purpose != model.PurposeTroubleshooting {
		t.Fatalf("Pilihan A: pengisian tujuan 1x saat di dalam gagal: rec=%+v err=%v", filled, err)
	}
	if _, err := repo.SubmitPreEntryPurpose(&testUser, model.PurposeAuditSistem, t2.Add(2*time.Minute)); !errors.Is(err, ErrPurposeAlreadyLocked) {
		t.Fatalf("Pilihan A: pengisian tujuan ke-2 wajib ditolak ErrPurposeAlreadyLocked, didapat: %v", err)
	}
}
