package service

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"server-room-auth/internal/config"
	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestRestoreHistory_NilSafe(t *testing.T) {
	svc := NewRestoreService(nil, nil)
	res, err := svc.GetRestoreHistory(1, 8)
	if err != nil {
		t.Fatalf("GetRestoreHistory nil-safe gagal: %v", err)
	}
	if len(res.Data) != 0 {
		t.Errorf("Data harus kosong saat repo nil, didapat: %d", len(res.Data))
	}
	if res.Pagination.PerPage != 8 || res.Pagination.CurrentPage != 1 {
		t.Errorf("Paginasi default tidak sesuai: %+v", res.Pagination)
	}
}

func TestRestoreFormatSQLValue(t *testing.T) {
	if got := formatSQLValue(nil); got != "NULL" {
		t.Errorf("nil diharapkan NULL, didapat: %s", got)
	}
	if got := formatSQLValue(true); got != "TRUE" {
		t.Errorf("true diharapkan TRUE, didapat: %s", got)
	}
	if got := formatSQLValue(false); got != "FALSE" {
		t.Errorf("false diharapkan FALSE, didapat: %s", got)
	}
	if got := formatSQLValue(42); got != "42" {
		t.Errorf("42 diharapkan 42, didapat: %s", got)
	}
	if got := formatSQLValue("O'Connor"); got != "'O''Connor'" {
		t.Errorf("Escape single quote gagal, didapat: %s", got)
	}
	if got := formatSQLValue("Baris 1\nBaris 2"); got != `E'Baris 1\nBaris 2'` {
		t.Errorf("Escape multiline string gagal, didapat: %s", got)
	}

	ts := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	if got := formatSQLValue(ts); got != "'2026-11-25T08:00:00Z'" {
		t.Errorf("Format timestamp UTC gagal, didapat: %s", got)
	}
}

func TestRestoreSplitSQLStatements(t *testing.T) {
	sqlScript := `
-- SIGMA_DB_BACKUP_V1
-- Komentar dengan titik koma ; harus diabaikan
TRUNCATE TABLE "users" RESTART IDENTITY CASCADE;
INSERT INTO "users" ("id", "name") VALUES ('1', 'Budi; Santoso') ON CONFLICT DO NOTHING;
INSERT INTO "users" ("id", "name") VALUES ('2', E'Siti\nRahma; ''Test''') ON CONFLICT DO NOTHING;
`
	stmts := splitSQLStatements(sqlScript)
	if len(stmts) != 3 {
		t.Fatalf("Jumlah pernyataan SQL diharapkan 3, didapat: %d (%v)", len(stmts), stmts)
	}
	if !strings.HasPrefix(stmts[0], "TRUNCATE TABLE") {
		t.Errorf("Statement 1 harus TRUNCATE TABLE, didapat: %s", stmts[0])
	}
	if !strings.Contains(stmts[1], "'Budi; Santoso'") {
		t.Errorf("Titik koma di dalam string tidak boleh memecah statement, didapat: %s", stmts[1])
	}
	if !strings.Contains(stmts[2], `E'Siti\nRahma; ''Test'''`) {
		t.Errorf("Escaped string tidak terjaga utuh, didapat: %s", stmts[2])
	}
}

func TestRestoreImportValidation(t *testing.T) {
	svc := NewRestoreService(nil, nil)
	uid := uuid.New()

	// 1. Ekstensi bukan .sql harus ditolak
	if _, err := svc.ImportDatabaseSQL(uid, "backup.csv", []byte(BackupFileSignature+"\nTRUNCATE TABLE \"users\";")); !errors.Is(err, ErrInvalidRestoreFile) {
		t.Errorf("Ekstensi non-.sql harus ditolak dengan ErrInvalidRestoreFile, didapat: %v", err)
	}

	// 2. Berkas kosong harus ditolak
	if _, err := svc.ImportDatabaseSQL(uid, "backup.sql", []byte{}); !errors.Is(err, ErrRestoreEmptyFile) {
		t.Errorf("Berkas kosong harus ditolak dengan ErrRestoreEmptyFile, didapat: %v", err)
	}

	// 3. Tanpa header tanda tangan SIGMA harus ditolak
	if _, err := svc.ImportDatabaseSQL(uid, "asing.sql", []byte("INSERT INTO \"users\" VALUES ('1');")); !errors.Is(err, ErrInvalidRestoreFile) {
		t.Errorf("Berkas tanpa header SIGMA harus ditolak dengan ErrInvalidRestoreFile, didapat: %v", err)
	}

	// 4. Perintah berbahaya (DROP TABLE / modifikasi restore_histories) harus ditolak
	unsafeScripts := []string{
		BackupFileSignature + "\nDROP TABLE users;",
		BackupFileSignature + "\nTRUNCATE TABLE restore_histories CASCADE;",
		BackupFileSignature + "\nDELETE FROM users;",
	}
	for _, script := range unsafeScripts {
		if _, err := svc.ImportDatabaseSQL(uid, "bahaya.sql", []byte(script)); !errors.Is(err, ErrRestoreUnsafeSQL) {
			t.Errorf("Skrip berbahaya '%s' harus ditolak dengan ErrRestoreUnsafeSQL, didapat: %v", script, err)
		}
	}

	// 5. Skrip valid tapi DB nil harus mengembalikan ErrRestoreDBUnavailable
	validScript := BackupFileSignature + "\nTRUNCATE TABLE \"users\" RESTART IDENTITY CASCADE;\nINSERT INTO \"users\" (\"id\") VALUES ('abc') ON CONFLICT DO NOTHING;\n"
	if _, err := svc.ImportDatabaseSQL(uid, "valid.sql", []byte(validScript)); !errors.Is(err, ErrRestoreDBUnavailable) {
		t.Errorf("Skrip valid dengan repo nil harus mengembalikan ErrRestoreDBUnavailable, didapat: %v", err)
	}
}

func TestRestoreConcurrencyLock(t *testing.T) {
	svc := NewRestoreService(nil, nil)
	svc.importMu.Lock()
	defer svc.importMu.Unlock()

	validScript := BackupFileSignature + "\nTRUNCATE TABLE \"users\" RESTART IDENTITY CASCADE;\n"
	if _, err := svc.ImportDatabaseSQL(uuid.New(), "backup.sql", []byte(validScript)); !errors.Is(err, ErrRestoreInProgress) {
		t.Errorf("Import paralel saat mutex terkunci harus ditolak dengan ErrRestoreInProgress, didapat: %v", err)
	}
}

func TestRestoreSafeStatement_AllowsWordsInsideStringLiterals(t *testing.T) {
	// Kata seperti "copy " atau "drop table" di dalam isi kolom teks catatan user tidak boleh ditolak (anti false-positive)
	safeStmts := []string{
		`INSERT INTO "helpdesk_ticket_histories" ("id", "notes") VALUES ('1', 'Sudah saya copy file konfigurasi dan hardcopy log') ON CONFLICT DO NOTHING`,
		`INSERT INTO "helpdesk_tickets" ("id", "description") VALUES ('2', E'Cek catatan: copy data\ndari restore_histories backup') ON CONFLICT DO NOTHING`,
	}
	for _, stmt := range safeStmts {
		if !isSafeRestoreStatement(stmt) {
			t.Errorf("Statement valid dengan kata di dalam string literal seharusnya diizinkan: %s", stmt)
		}
	}

	// Perintah berbahaya di luar string literal tetap wajib ditolak
	unsafeStmts := []string{
		`INSERT INTO "restore_histories" ("id") VALUES ('1')`,
		`TRUNCATE TABLE "restore_histories" CASCADE`,
		`COPY users TO '/tmp/x'`,
		`DROP TABLE users`,
	}
	for _, stmt := range unsafeStmts {
		if isSafeRestoreStatement(stmt) {
			t.Errorf("Statement berbahaya seharusnya ditolak: %s", stmt)
		}
	}
}

func TestRestoreExportImport_LiveRoundTripCompleteness(t *testing.T) {
	config.LoadConfig()
	cfg := config.AppConfig
	dsn := fmt.Sprintf("host=%s user=%s password=%s dbname=%s port=%s sslmode=disable TimeZone=Asia/Jakarta connect_timeout=2",
		cfg.DBHost, cfg.DBUser, cfg.DBPassword, cfg.DBName, cfg.DBPort)

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Skipf("melewati test round-trip PostgreSQL (database tidak terjangkau): %v", err)
	}

	repo := repository.NewRestoreRepository(db)
	svc := NewRestoreService(repo, nil)

	// Catat jumlah baris seluruh 13 tabel operasional sebelum Export
	beforeCounts := make(map[string]int64, len(restoreOperationalTables))
	for _, tbl := range restoreOperationalTables {
		if !db.Migrator().HasTable(tbl) {
			t.Fatalf("tabel operasional %q belum ada di database", tbl)
		}
		var cnt int64
		if err := db.Table(tbl).Count(&cnt).Error; err != nil {
			t.Fatalf("gagal hitung baris awal tabel %s: %v", tbl, err)
		}
		beforeCounts[tbl] = cnt
	}

	var beforeHistIDs []uuid.UUID
	db.Model(&model.RestoreHistory{}).Pluck("id", &beforeHistIDs)
	beforeHistSet := make(map[uuid.UUID]bool, len(beforeHistIDs))
	for _, id := range beforeHistIDs {
		beforeHistSet[id] = true
	}

	// Bersihkan riwayat uji test dari restore_histories setelah selesai agar DB lokal tetap bersih
	t.Cleanup(func() {
		var afterIDs []uuid.UUID
		db.Model(&model.RestoreHistory{}).Pluck("id", &afterIDs)
		var toDelete []uuid.UUID
		for _, id := range afterIDs {
			if !beforeHistSet[id] {
				toDelete = append(toDelete, id)
			}
		}
		if len(toDelete) > 0 {
			db.Where("id IN ?", toDelete).Delete(&model.RestoreHistory{})
		}
	})

	// 1. Jalankan Export full SQL
	sqlBytes, fileName, err := svc.ExportDatabaseSQL(uuid.Nil)
	if err != nil {
		t.Fatalf("ExportDatabaseSQL gagal: %v", err)
	}
	if len(sqlBytes) == 0 {
		t.Fatalf("hasil ExportDatabaseSQL kosong")
	}

	// 2. Jalankan Import kembali hasil Export tersebut (Clean Atomic Snapshot Restore)
	if _, err := svc.ImportDatabaseSQL(uuid.Nil, fileName, sqlBytes); err != nil {
		t.Fatalf("ImportDatabaseSQL gagal pada round-trip: %v", err)
	}

	// 3. Verifikasi seluruh 13 tabel memiliki jumlah baris 100% identik (nol data tertinggal)
	for _, tbl := range restoreOperationalTables {
		var afterCnt int64
		if err := db.Table(tbl).Count(&afterCnt).Error; err != nil {
			t.Fatalf("gagal hitung baris akhir tabel %s: %v", tbl, err)
		}
		if afterCnt != beforeCounts[tbl] {
			t.Errorf("tabel %s tidak identik setelah round-trip: sebelum=%d, sesudah=%d", tbl, beforeCounts[tbl], afterCnt)
		}
	}
}
