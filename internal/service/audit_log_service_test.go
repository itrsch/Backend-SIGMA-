package service

import (
	"testing"
	"time"

	"github.com/google/uuid"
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
