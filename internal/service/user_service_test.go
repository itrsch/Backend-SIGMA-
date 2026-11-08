package service

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"server-room-auth/internal/model"

	"github.com/google/uuid"
)

// TestUserResponseItemLastLoginSerialization menguji bahwa last_login selalu hadir di JSON
// Jika nil, bernilai null; jika terisi waktu, terformat ISO-8601 UTC
func TestUserResponseItemLastLoginSerialization(t *testing.T) {
	// 1. Kasus User dengan LastLogin nil (belum pernah login)
	userNil := UserResponseItem{
		ID:        uuid.New(),
		NIK:       "guest",
		Nama:      "Guest User",
		Role:      model.RoleGuest,
		LastLogin: nil,
	}

	bytesNil, err := json.Marshal(userNil)
	if err != nil {
		t.Fatalf("Gagal marshal JSON userNil: %v", err)
	}

	jsonStrNil := string(bytesNil)
	if !strings.Contains(jsonStrNil, `"last_login":null`) {
		t.Errorf("JSON harus menyertakan '\"last_login\":null', didapat: %s", jsonStrNil)
	}

	// 2. Kasus User dengan LastLogin terisi
	loginTime := time.Date(2026, 10, 27, 6, 35, 0, 0, time.UTC)
	userWithLogin := UserResponseItem{
		ID:        uuid.New(),
		NIK:       "0715.02124",
		Nama:      "Agung Sunaryo, S.Kom",
		Role:      model.RoleSuperAdmin,
		LastLogin: &loginTime,
	}

	bytesLogin, err := json.Marshal(userWithLogin)
	if err != nil {
		t.Fatalf("Gagal marshal JSON userWithLogin: %v", err)
	}

	jsonStrLogin := string(bytesLogin)
	if !strings.Contains(jsonStrLogin, `"last_login":"2026-10-27T06:35:00Z"`) {
		t.Errorf("JSON harus menyertakan '\"last_login\":\"2026-10-27T06:35:00Z\"', didapat: %s", jsonStrLogin)
	}
}

// TestToUserResponseItemLastLoginPreservation menguji pemetaan toUserResponseItem
func TestToUserResponseItemLastLoginPreservation(t *testing.T) {
	loginTime := time.Date(2026, 10, 27, 6, 35, 0, 0, time.UTC)
	u := model.User{
		ID:        uuid.New(),
		NIK:       "0518.02163",
		Nama:      "Rani Ekasari Pratiwi, Amd.",
		Role:      model.RoleITSupport,
		LastLogin: &loginTime,
	}

	item := toUserResponseItem(u)
	if item.LastLogin == nil {
		t.Fatalf("item.LastLogin tidak boleh bernilai nil")
	}
	if !item.LastLogin.Equal(loginTime) {
		t.Errorf("item.LastLogin = %v; ekspektasi %v", *item.LastLogin, loginTime)
	}
}

