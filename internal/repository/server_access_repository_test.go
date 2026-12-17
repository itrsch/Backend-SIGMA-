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

func TestServerAccess_MonitorLatestTapWinsAndWatermark(t *testing.T) {
	db := openTestPostgresDB(t)
	if err := db.AutoMigrate(&model.ServerAccess{}); err != nil {
		t.Fatalf("gagal AutoMigrate server_accesses: %v", err)
	}

	repo := NewServerAccessRepository(db)

	userPre := model.User{
		ID:           uuid.New(),
		NIK:          "MON-PRE-" + uuid.NewString()[:6],
		Nama:         "User PraReg " + uuid.NewString()[:5],
		Role:         model.RoleITSupport,
		PasswordHash: "hashed",
		IsActive:     true,
	}
	userA := model.User{
		ID:           uuid.New(),
		NIK:          "MON-A-" + uuid.NewString()[:6],
		Nama:         "User Monitor A " + uuid.NewString()[:5],
		Role:         model.RoleEngineering,
		PasswordHash: "hashed",
		IsActive:     true,
	}
	userB := model.User{
		ID:           uuid.New(),
		NIK:          "MON-B-" + uuid.NewString()[:6],
		Nama:         "User Monitor B " + uuid.NewString()[:5],
		Role:         model.RoleSecurity,
		PasswordHash: "hashed",
		IsActive:     true,
	}

	for _, u := range []model.User{userPre, userA, userB} {
		if err := db.Create(&u).Error; err != nil {
			t.Fatalf("gagal insert user uji monitor: %v", err)
		}
	}
	t.Cleanup(func() {
		ids := []uuid.UUID{userPre.ID, userA.ID, userB.ID}
		db.Where("user_id IN ?", ids).Delete(&model.ServerAccess{})
		db.Where("id IN ?", ids).Delete(&model.User{})
	})

	startWatermark := time.Now().UTC()
	base := startWatermark.Add(1 * time.Second)

	// 1. User yang sudah pra-registrasi via Web Login lalu tap masuk -> TIDAK boleh muncul di monitor
	if _, err := repo.SubmitPreEntryPurpose(&userPre, model.PurposeMonitoringServer, base); err != nil {
		t.Fatalf("pra-registrasi userPre gagal: %v", err)
	}
	if _, _, err := repo.ProcessHikvisionEventTransaction(&userPre, base.Add(2*time.Second), "Fingerprint"); err != nil {
		t.Fatalf("tap masuk userPre gagal: %v", err)
	}

	pendingNone, err := repo.GetMonitorPendingAccess(base.Add(5*time.Second), &startWatermark)
	if err != nil {
		t.Fatalf("GetMonitorPendingAccess gagal: %v", err)
	}
	if pendingNone != nil {
		t.Fatalf("user pra-registrasi tidak boleh muncul di monitor, didapat rec=%+v", pendingNone)
	}

	// 2. User A langsung tap masuk tanpa tujuan -> muncul di monitor tanpa batas waktu 5 menit
	entryA, _, err := repo.ProcessHikvisionEventTransaction(&userA, base.Add(10*time.Second), "Fingerprint")
	if err != nil {
		t.Fatalf("tap masuk userA gagal: %v", err)
	}
	gotA, err := repo.GetMonitorPendingAccess(base.Add(30*time.Minute), &startWatermark)
	if err != nil || gotA == nil || gotA.ID != entryA.ID {
		t.Fatalf("entryA harus tetap tampil tanpa batas waktu 5 menit, didapat rec=%+v err=%v", gotA, err)
	}

	// 3. User A tidak jadi isi, lalu User B tap masuk -> layar langsung ketimpa oleh entryB (Latest-Tap-Wins)
	time.Sleep(15 * time.Millisecond)
	entryB, _, err := repo.ProcessHikvisionEventTransaction(&userB, base.Add(35*time.Minute), "Fingerprint")
	if err != nil {
		t.Fatalf("tap masuk userB gagal: %v", err)
	}
	gotB, err := repo.GetMonitorPendingAccess(base.Add(36*time.Minute), &startWatermark)
	if err != nil || gotB == nil || gotB.ID != entryB.ID {
		t.Fatalf("Latest-Tap-Wins harus menimpa entryA menjadi entryB (%s), didapat rec=%+v err=%v", entryB.ID, gotB, err)
	}

	// 4. User B submit tujuan -> terkunci 1x, lalu dengan watermark entryB.CreatedAt layar kembali kosong (entryA tidak muncul balik)
	filledB, err := repo.SubmitMonitorAccessPurpose(entryB.ID, model.PurposeMaintenanceServer, base.Add(37*time.Minute))
	if err != nil || filledB.Purpose == nil || *filledB.Purpose != model.PurposeMaintenanceServer {
		t.Fatalf("SubmitMonitorAccessPurpose entryB gagal: rec=%+v err=%v", filledB, err)
	}
	if _, err := repo.SubmitMonitorAccessPurpose(entryB.ID, model.PurposeTroubleshooting, base.Add(38*time.Minute)); !errors.Is(err, ErrPurposeAlreadyLocked) {
		t.Fatalf("submit kedua entryB wajib ErrPurposeAlreadyLocked, didapat %v", err)
	}

	afterSubmitB, err := repo.GetMonitorPendingAccess(base.Add(39*time.Minute), &filledB.CreatedAt)
	if err != nil || afterSubmitB != nil {
		t.Fatalf("setelah User B submit, layar harus kosong (entryA tidak muncul balik), didapat rec=%+v err=%v", afterSubmitB, err)
	}

	// 5. Jika User A tap keluar sebelum isi tujuan -> SubmitMonitorAccessPurpose wajib ditolak ErrAccessSessionClosed
	if _, _, err := repo.ProcessHikvisionEventTransaction(&userA, base.Add(40*time.Minute), "Fingerprint"); err != nil {
		t.Fatalf("tap keluar userA gagal: %v", err)
	}
	if _, err := repo.SubmitMonitorAccessPurpose(entryA.ID, model.PurposeTroubleshooting, base.Add(41*time.Minute)); !errors.Is(err, ErrAccessSessionClosed) {
		t.Fatalf("submit untuk sesi yang sudah keluar wajib ErrAccessSessionClosed, didapat %v", err)
	}
}

func TestServerAccess_ExportChronologicalOrderOldestFirst(t *testing.T) {
	db := openTestPostgresDB(t)
	if err := db.AutoMigrate(&model.ServerAccess{}); err != nil {
		t.Fatalf("gagal AutoMigrate server_accesses: %v", err)
	}

	repo := NewServerAccessRepository(db)

	testUser := model.User{
		ID:           uuid.New(),
		NIK:          "SORT-" + uuid.NewString()[:8],
		Nama:         "Pengguna Uji Urutan " + uuid.NewString()[:5],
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

	base := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	tOldest := base
	tMiddle := base.Add(2 * time.Hour)
	tNewest := base.Add(4 * time.Hour)

	exitOldest := tOldest.Add(15 * time.Minute)
	exitMiddle := tMiddle.Add(15 * time.Minute)
	exitNewest := tNewest.Add(15 * time.Minute)

	p1 := model.PurposeMonitoringServer
	p2 := model.PurposeMaintenanceServer
	p3 := model.PurposeTroubleshooting

	// Sengaja sisipkan tidak berurutan (tengah, terbaru, terlama) untuk memastikan ORDER BY SQL bekerja
	seed := []model.ServerAccess{
		{
			ID:               uuid.New(),
			UserID:           testUser.ID,
			NIK:              testUser.NIK,
			Purpose:          &p2,
			EntryTime:        &tMiddle,
			ExitTime:         &exitMiddle,
			VerificationMode: "Fingerprint",
			Status:           model.ServerAccessStatusCompleted,
		},
		{
			ID:               uuid.New(),
			UserID:           testUser.ID,
			NIK:              testUser.NIK,
			Purpose:          &p3,
			EntryTime:        &tNewest,
			ExitTime:         &exitNewest,
			VerificationMode: "Fingerprint",
			Status:           model.ServerAccessStatusCompleted,
		},
		{
			ID:               uuid.New(),
			UserID:           testUser.ID,
			NIK:              testUser.NIK,
			Purpose:          &p1,
			EntryTime:        &tOldest,
			ExitTime:         &exitOldest,
			VerificationMode: "Fingerprint",
			Status:           model.ServerAccessStatusCompleted,
		},
	}
	for i := range seed {
		if err := db.Create(&seed[i]).Error; err != nil {
			t.Fatalf("gagal insert data uji ke-%d: %v", i, err)
		}
	}

	// 1. Ekspor XLSX wajib mengurutkan dari paling lama ke paling baru (ASC)
	exportList, err := repo.GetAllAccessHistoryForExport(testUser.NIK, nil, nil)
	if err != nil {
		t.Fatalf("GetAllAccessHistoryForExport gagal: %v", err)
	}
	if len(exportList) != 3 {
		t.Fatalf("diharapkan 3 baris ekspor, didapat %d", len(exportList))
	}
	if !exportList[0].EntryTime.Equal(tOldest) || !exportList[1].EntryTime.Equal(tMiddle) || !exportList[2].EntryTime.Equal(tNewest) {
		t.Fatalf("urutan ekspor wajib terlama->terbaru (ASC), didapat: [%v, %v, %v]",
			exportList[0].EntryTime, exportList[1].EntryTime, exportList[2].EntryTime)
	}

	// 2. Tabel UI paginasi wajib tetap terbaru ke terlama (DESC)
	pagedList, total, err := repo.GetAccessHistoryPaged(1, 10, testUser.NIK, nil, nil)
	if err != nil {
		t.Fatalf("GetAccessHistoryPaged gagal: %v", err)
	}
	if total != 3 || len(pagedList) != 3 {
		t.Fatalf("diharapkan 3 baris paginasi, didapat total=%d len=%d", total, len(pagedList))
	}
	if !pagedList[0].EntryTime.Equal(tNewest) || !pagedList[1].EntryTime.Equal(tMiddle) || !pagedList[2].EntryTime.Equal(tOldest) {
		t.Fatalf("urutan tabel UI wajib tetap terbaru->terlama (DESC), didapat: [%v, %v, %v]",
			pagedList[0].EntryTime, pagedList[1].EntryTime, pagedList[2].EntryTime)
	}
}
