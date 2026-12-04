package service

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"
	"server-room-auth/pkg/response"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	// BackupFileSignature adalah penanda resmi berkas SQL hasil ekspor sistem SIGMA
	BackupFileSignature = "-- SIGMA_DB_BACKUP_V1"
	// MaxRestoreFileSizeBytes membatasi ukuran maksimal unggahan berkas SQL (200 MB)
	MaxRestoreFileSizeBytes = 200 * 1024 * 1024
)

var (
	ErrRestoreInProgress    = errors.New("proses restore database sedang berlangsung, silakan tunggu hingga selesai")
	ErrInvalidRestoreFile   = errors.New("berkas tidak valid (hanya mendukung berkas .sql hasil ekspor resmi SIGMA)")
	ErrRestoreFileTooLarge  = errors.New("ukuran berkas melebihi batas maksimal 200 MB")
	ErrRestoreEmptyFile     = errors.New("berkas .sql kosong dan tidak memiliki pernyataan SQL yang dapat dieksekusi")
	ErrRestoreUnsafeSQL     = errors.New("berkas .sql mengandung perintah terlarang yang tidak diizinkan untuk operasi restore")
	ErrRestoreDBUnavailable = errors.New("koneksi database belum diinisialisasi")
)

// Urutan kanonis 13 tabel operasional SIGMA (parent -> child) demi integritas foreign key.
// Tabel restore_histories sengaja dikecualikan agar jejak audit export/import tetap utuh.
var restoreOperationalTables = []string{
	"users",
	"sensors",
	"sensor_configurations",
	"sensor_telemetries",
	"sensor_trend_summaries",
	"alarms",
	"helpdesk_tickets",
	"helpdesk_ticket_histories",
	"audit_logs",
	"session_presences",
	"server_accesses",
	"notifications",
	"notification_reads",
}

type RestoreHistoryItemDTO struct {
	ID            uuid.UUID `json:"id"`
	FileName      string    `json:"file_name"`
	FileSizeBytes int64     `json:"file_size_bytes"`
	ActionType    string    `json:"action_type"`
	PerformedBy   string    `json:"performed_by"`
	CreatedAt     time.Time `json:"created_at"`
}

type RestoreHistoryPaginatedResponse struct {
	Data       []RestoreHistoryItemDTO `json:"data"`
	Pagination response.PaginationMeta `json:"pagination"`
}

type RestoreService struct {
	repo                *repository.RestoreRepository
	userRepo            *repository.UserRepository
	notificationService *NotificationService
	importMu            sync.Mutex
}

// Pasang layanan notifikasi web pada RestoreService
func (s *RestoreService) SetNotificationService(svc *NotificationService) {
	s.notificationService = svc
}

func NewRestoreService(repo *repository.RestoreRepository, userRepo ...*repository.UserRepository) *RestoreService {
	var ur *repository.UserRepository
	if len(userRepo) > 0 && userRepo[0] != nil {
		ur = userRepo[0]
	}
	return &RestoreService{
		repo:     repo,
		userRepo: ur,
	}
}

// resolvePerformerName mencari nama lengkap Super Admin berdasarkan UUID (termasuk akun terhapus)
func (s *RestoreService) resolvePerformerName(userID uuid.UUID) string {
	if s.userRepo != nil && userID != uuid.Nil {
		if u, err := s.userRepo.FindByIDIncludingDeleted(userID.String()); err == nil && u != nil && strings.TrimSpace(u.Nama) != "" {
			return u.Nama
		}
	}
	return model.RoleSuperAdmin
}

// GetRestoreHistory mengambil daftar riwayat export/import database secara terpaginasi
func (s *RestoreService) GetRestoreHistory(page, limit int) (*RestoreHistoryPaginatedResponse, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 8
	}
	if limit > 100 {
		limit = 100
	}

	if s.repo == nil {
		return &RestoreHistoryPaginatedResponse{
			Data: []RestoreHistoryItemDTO{},
			Pagination: response.PaginationMeta{
				CurrentPage:  page,
				PerPage:      limit,
				TotalRecords: 0,
				TotalPages:   0,
			},
		}, nil
	}

	items, total, err := s.repo.FindPaginated(page, limit)
	if err != nil {
		return nil, err
	}

	dtos := make([]RestoreHistoryItemDTO, 0, len(items))
	for _, it := range items {
		dtos = append(dtos, RestoreHistoryItemDTO{
			ID:            it.ID,
			FileName:      it.FileName,
			FileSizeBytes: it.FileSizeBytes,
			ActionType:    it.ActionType,
			PerformedBy:   it.PerformedBy,
			CreatedAt:     it.CreatedAt.UTC(),
		})
	}

	totalPages := 0
	if total > 0 {
		totalPages = int(math.Ceil(float64(total) / float64(limit)))
	}

	return &RestoreHistoryPaginatedResponse{
		Data: dtos,
		Pagination: response.PaginationMeta{
			CurrentPage:  page,
			PerPage:      limit,
			TotalRecords: total,
			TotalPages:   totalPages,
		},
	}, nil
}

// ExportDatabaseSQL melakukan full backup 13 tabel operasional ke berkas .sql standar PostgreSQL
func (s *RestoreService) ExportDatabaseSQL(userID uuid.UUID) ([]byte, string, error) {
	if s.repo == nil || s.repo.GetDB() == nil {
		return nil, "", ErrRestoreDBUnavailable
	}

	db := s.repo.GetDB()
	loc := time.FixedZone("WIB", 7*3600)
	now := time.Now().UTC()
	nowWIB := now.In(loc)

	var buf bytes.Buffer
	buf.WriteString(BackupFileSignature + "\n")
	buf.WriteString(fmt.Sprintf("-- Generated At (UTC): %s\n", now.Format(time.RFC3339)))
	buf.WriteString("-- System: SIGMA IoT Server Room Monitoring - RS Citra Husada Jember\n")
	buf.WriteString("-- Strategy: Clean Atomic Snapshot Restore\n\n")

	// Kumpulkan tabel operasional yang benar-benar ada di database saat ini
	existingTables := make([]string, 0, len(restoreOperationalTables))
	for _, tbl := range restoreOperationalTables {
		if db.Migrator().HasTable(tbl) {
			existingTables = append(existingTables, tbl)
		}
	}

	// 1. Tulis pernyataan TRUNCATE CASCADE dalam urutan child -> parent agar bersih & anti-duplikat saat restore
	if len(existingTables) > 0 {
		quotedRev := make([]string, 0, len(existingTables))
		for i := len(existingTables) - 1; i >= 0; i-- {
			quotedRev = append(quotedRev, fmt.Sprintf(`"%s"`, existingTables[i]))
		}
		buf.WriteString(fmt.Sprintf("TRUNCATE TABLE %s RESTART IDENTITY CASCADE;\n\n", strings.Join(quotedRev, ", ")))
	}

	// 2. Ekspor seluruh baris per tabel sesuai urutan parent -> child
	for _, tbl := range existingTables {
		if err := dumpTableToSQL(&buf, db, tbl); err != nil {
			return nil, "", fmt.Errorf("gagal mengekspor tabel %s: %w", tbl, err)
		}
	}

	sqlBytes := buf.Bytes()
	filename := fmt.Sprintf("Backup Database SIGMA (%s).sql", nowWIB.Format("02-01-2006 15-04-05"))

	// 3. Catat riwayat aktivitas Export ke tabel restore_histories
	var uidPtr *uuid.UUID
	if userID != uuid.Nil {
		uCopy := userID
		uidPtr = &uCopy
	}
	history := &model.RestoreHistory{
		ID:            uuid.New(),
		UserID:        uidPtr,
		PerformedBy:   s.resolvePerformerName(userID),
		FileName:      filename,
		FileSizeBytes: int64(len(sqlBytes)),
		ActionType:    model.RestoreActionExport,
		CreatedAt:     now,
	}
	if err := s.repo.Create(history); err != nil {
		return nil, "", fmt.Errorf("gagal menyimpan riwayat export database: %w", err)
	}

	if s.notificationService != nil {
		s.notificationService.NotifyExportSuccess(userID, model.NotificationEventRestoreExported, "Restore")
	}

	return sqlBytes, filename, nil
}

// ImportDatabaseSQL memulihkan seluruh database operasional dari berkas .sql secara atomik & anti-duplikat
func (s *RestoreService) ImportDatabaseSQL(userID uuid.UUID, fileName string, sqlBytes []byte) (*RestoreHistoryItemDTO, error) {
	if !s.importMu.TryLock() {
		return nil, ErrRestoreInProgress
	}
	defer s.importMu.Unlock()

	// 1. Validasi dasar berkas unggahan
	cleanName := strings.TrimSpace(fileName)
	if !strings.HasSuffix(strings.ToLower(cleanName), ".sql") {
		return nil, ErrInvalidRestoreFile
	}
	if len(sqlBytes) == 0 {
		return nil, ErrRestoreEmptyFile
	}
	if len(sqlBytes) > MaxRestoreFileSizeBytes {
		return nil, ErrRestoreFileTooLarge
	}

	// Lewati UTF-8 BOM jika ada
	contentBytes := sqlBytes
	if len(contentBytes) >= 3 && contentBytes[0] == 0xEF && contentBytes[1] == 0xBB && contentBytes[2] == 0xBF {
		contentBytes = contentBytes[3:]
	}
	content := string(contentBytes)

	// 2. Validasi tanda tangan resmi berkas backup SIGMA
	headerWindow := content
	if len(headerWindow) > 512 {
		headerWindow = headerWindow[:512]
	}
	if !strings.Contains(headerWindow, BackupFileSignature) {
		return nil, ErrInvalidRestoreFile
	}

	// 3. Pecah pernyataan SQL secara aman dan validasi keamanan perintah
	statements := splitSQLStatements(content)
	if len(statements) == 0 {
		return nil, ErrRestoreEmptyFile
	}

	for _, stmt := range statements {
		if !isSafeRestoreStatement(stmt) {
			return nil, ErrRestoreUnsafeSQL
		}
	}

	if s.repo == nil || s.repo.GetDB() == nil {
		return nil, ErrRestoreDBUnavailable
	}

	// 4. Eksekusi seluruh pernyataan SQL dalam 1 transaksi atomik (otomatis ROLLBACK jika ada 1 saja error)
	db := s.repo.GetDB()
	errTx := db.Transaction(func(tx *gorm.DB) error {
		for idx, stmt := range statements {
			if err := tx.Exec(stmt).Error; err != nil {
				return fmt.Errorf("gagal mengeksekusi pernyataan SQL ke-%d: %w", idx+1, err)
			}
		}
		return nil
	})
	if errTx != nil {
		return nil, errTx
	}

	// 5. Catat riwayat aktivitas Import setelah transaksi restore berhasil di-commit
	now := time.Now().UTC()
	var uidPtr *uuid.UUID
	if userID != uuid.Nil {
		uCopy := userID
		uidPtr = &uCopy
	}
	history := &model.RestoreHistory{
		ID:            uuid.New(),
		UserID:        uidPtr,
		PerformedBy:   s.resolvePerformerName(userID),
		FileName:      cleanName,
		FileSizeBytes: int64(len(sqlBytes)),
		ActionType:    model.RestoreActionImport,
		CreatedAt:     now,
	}
	if err := s.repo.Create(history); err != nil {
		return nil, fmt.Errorf("database berhasil direstore, namun gagal mencatat riwayat import: %w", err)
	}

	if s.notificationService != nil {
		s.notificationService.NotifyImportSuccess(userID, model.NotificationEventRestoreImported, "Restore")
	}

	return &RestoreHistoryItemDTO{
		ID:            history.ID,
		FileName:      history.FileName,
		FileSizeBytes: history.FileSizeBytes,
		ActionType:    history.ActionType,
		PerformedBy:   history.PerformedBy,
		CreatedAt:     history.CreatedAt.UTC(),
	}, nil
}

// dumpTableToSQL membaca seluruh baris sebuah tabel dan menuliskan pernyataan INSERT SQL standar PostgreSQL
func dumpTableToSQL(buf *bytes.Buffer, db *gorm.DB, tableName string) error {
	rows, err := db.Raw(fmt.Sprintf(`SELECT * FROM "%s"`, tableName)).Rows()
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()

	cols, err := rows.Columns()
	if err != nil {
		return err
	}
	if len(cols) == 0 {
		return nil
	}

	quotedCols := make([]string, len(cols))
	for i, c := range cols {
		quotedCols[i] = fmt.Sprintf(`"%s"`, c)
	}
	colHeader := strings.Join(quotedCols, ", ")

	rawVals := make([]interface{}, len(cols))
	scanPtrs := make([]interface{}, len(cols))
	for i := range rawVals {
		scanPtrs[i] = &rawVals[i]
	}

	buf.WriteString(fmt.Sprintf("-- Table: %s\n", tableName))
	rowCount := 0
	for rows.Next() {
		if err := rows.Scan(scanPtrs...); err != nil {
			return err
		}

		formattedVals := make([]string, len(cols))
		for i, v := range rawVals {
			formattedVals[i] = formatSQLValue(v)
		}

		buf.WriteString(fmt.Sprintf(
			`INSERT INTO "%s" (%s) VALUES (%s) ON CONFLICT DO NOTHING;`+"\n",
			tableName,
			colHeader,
			strings.Join(formattedVals, ", "),
		))
		rowCount++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if rowCount == 0 {
		buf.WriteString("-- (kosong)\n")
	}
	buf.WriteString("\n")

	return nil
}

// formatSQLValue memformat nilai Go menjadi literal SQL PostgreSQL yang aman
func formatSQLValue(val interface{}) string {
	if val == nil {
		return "NULL"
	}

	switch v := val.(type) {
	case bool:
		if v {
			return "TRUE"
		}
		return "FALSE"
	case int:
		return strconv.Itoa(v)
	case int8:
		return strconv.FormatInt(int64(v), 10)
	case int16:
		return strconv.FormatInt(int64(v), 10)
	case int32:
		return strconv.FormatInt(int64(v), 10)
	case int64:
		return strconv.FormatInt(v, 10)
	case uint:
		return strconv.FormatUint(uint64(v), 10)
	case uint8:
		return strconv.FormatUint(uint64(v), 10)
	case uint16:
		return strconv.FormatUint(uint64(v), 10)
	case uint32:
		return strconv.FormatUint(uint64(v), 10)
	case uint64:
		return strconv.FormatUint(v, 10)
	case float32:
		f := float64(v)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return "NULL"
		}
		return strconv.FormatFloat(f, 'f', -1, 32)
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return "NULL"
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	case time.Time:
		return fmt.Sprintf("'%s'", v.UTC().Format(time.RFC3339Nano))
	case []byte:
		if utf8.Valid(v) && !bytes.ContainsRune(v, 0) {
			return quoteSQLString(string(v))
		}
		return fmt.Sprintf(`'\x%x'`, v)
	case string:
		return quoteSQLString(v)
	default:
		return quoteSQLString(fmt.Sprintf("%v", v))
	}
}

// quoteSQLString meng-escape string literal PostgreSQL dan menjaga agar newline tetap aman pada 1 baris
func quoteSQLString(s string) string {
	if strings.ContainsAny(s, "\n\r") {
		escaped := strings.ReplaceAll(s, `\`, `\\`)
		escaped = strings.ReplaceAll(escaped, `'`, `''`)
		escaped = strings.ReplaceAll(escaped, "\r", `\r`)
		escaped = strings.ReplaceAll(escaped, "\n", `\n`)
		return "E'" + escaped + "'"
	}
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// splitSQLStatements memecah skrip SQL menjadi daftar pernyataan individual dengan memperhatikan kutip & komentar
func splitSQLStatements(sqlText string) []string {
	var statements []string
	var curr strings.Builder

	inSingleQuote := false
	inDoubleQuote := false
	inEscapeString := false
	inLineComment := false

	n := len(sqlText)
	for i := 0; i < n; i++ {
		ch := sqlText[i]

		if inLineComment {
			if ch == '\n' {
				inLineComment = false
			}
			continue
		}

		if !inSingleQuote && !inDoubleQuote {
			// Deteksi komentar baris --
			if ch == '-' && i+1 < n && sqlText[i+1] == '-' {
				inLineComment = true
				i++
				continue
			}
			// Deteksi awal string escape PostgreSQL E'...'
			if (ch == 'E' || ch == 'e') && i+1 < n && sqlText[i+1] == '\'' {
				inSingleQuote = true
				inEscapeString = true
				curr.WriteByte(ch)
				curr.WriteByte('\'')
				i++
				continue
			}
			if ch == '\'' {
				inSingleQuote = true
				inEscapeString = false
				curr.WriteByte(ch)
				continue
			}
			if ch == '"' {
				inDoubleQuote = true
				curr.WriteByte(ch)
				continue
			}
			if ch == ';' {
				stmt := strings.TrimSpace(curr.String())
				if stmt != "" {
					statements = append(statements, stmt)
				}
				curr.Reset()
				continue
			}
			curr.WriteByte(ch)
			continue
		}

		if inSingleQuote {
			if inEscapeString && ch == '\\' && i+1 < n {
				curr.WriteByte(ch)
				curr.WriteByte(sqlText[i+1])
				i++
				continue
			}
			if ch == '\'' {
				// Escaped single quote ''
				if i+1 < n && sqlText[i+1] == '\'' {
					curr.WriteString("''")
					i++
					continue
				}
				inSingleQuote = false
				inEscapeString = false
			}
			curr.WriteByte(ch)
			continue
		}

		if inDoubleQuote {
			if ch == '"' {
				if i+1 < n && sqlText[i+1] == '"' {
					curr.WriteString(`""`)
					i++
					continue
				}
				inDoubleQuote = false
			}
			curr.WriteByte(ch)
		}
	}

	if rem := strings.TrimSpace(curr.String()); rem != "" {
		statements = append(statements, rem)
	}
	return statements
}

// stripSQLStringLiterals menghapus isi literal string '...' dan E'...' agar validasi SQL tidak salah mendeteksi kata dalam data catatan user
func stripSQLStringLiterals(stmt string) string {
	var out strings.Builder
	out.Grow(len(stmt))

	inSingleQuote := false
	inEscapeString := false
	n := len(stmt)

	for i := 0; i < n; i++ {
		ch := stmt[i]
		if !inSingleQuote {
			if (ch == 'E' || ch == 'e') && i+1 < n && stmt[i+1] == '\'' {
				inSingleQuote = true
				inEscapeString = true
				out.WriteString("''")
				i++
				continue
			}
			if ch == '\'' {
				inSingleQuote = true
				inEscapeString = false
				out.WriteString("''")
				continue
			}
			out.WriteByte(ch)
			continue
		}

		if inEscapeString && ch == '\\' && i+1 < n {
			i++
			continue
		}
		if ch == '\'' {
			if i+1 < n && stmt[i+1] == '\'' {
				i++
				continue
			}
			inSingleQuote = false
			inEscapeString = false
		}
	}

	return out.String()
}

// isSafeRestoreStatement memastikan hanya perintah TRUNCATE TABLE dan INSERT INTO resmi yang dieksekusi saat restore
func isSafeRestoreStatement(stmt string) bool {
	stripped := stripSQLStringLiterals(stmt)
	upper := strings.ToUpper(strings.TrimSpace(stripped))
	if strings.HasPrefix(upper, "TRUNCATE TABLE ") || strings.HasPrefix(upper, "INSERT INTO ") {
		// Tolak perintah destruktif berbahaya atau modifikasi tabel audit restore_histories (di luar isi string literal)
		forbidden := []string{
			"DROP DATABASE",
			"DROP TABLE",
			"ALTER ROLE",
			"CREATE ROLE",
			"COPY ",
			"PG_READ_FILE",
			"RESTORE_HISTORIES",
		}
		for _, bad := range forbidden {
			if strings.Contains(upper, bad) {
				return false
			}
		}
		return true
	}
	return false
}
