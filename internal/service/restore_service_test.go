package service

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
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
