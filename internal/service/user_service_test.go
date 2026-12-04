package service

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestUserService_DeleteErrorMessagesAreUserFriendly(t *testing.T) {
	// Pastikan sentinel error hapus pengguna tidak mengandung istilah SQL teknis mentah
	forbiddenFragments := []string{"SQLSTATE", "fk_", "constraint", "ERROR:", "violates"}
	for _, err := range []error{ErrUserNotFound, ErrCannotDeleteSelf, ErrDeleteUserFailed} {
		if err == nil || strings.TrimSpace(err.Error()) == "" {
			t.Fatalf("sentinel error tidak boleh kosong")
		}
		for _, frag := range forbiddenFragments {
			if strings.Contains(strings.ToUpper(err.Error()), strings.ToUpper(frag)) {
				t.Errorf("pesan error %q mengandung fragmen teknis SQL %q", err.Error(), frag)
			}
		}
	}

	svc := NewUserService(nil)
	if err := svc.DeleteUser("   ", "0432.00000", uuid.New()); !errors.Is(err, ErrUserNotFound) {
		t.Errorf("id kosong diharapkan ErrUserNotFound, didapat: %v", err)
	}
}
