package service

import (
	"errors"

	"server-room-auth/internal/model"
	"server-room-auth/internal/repository"
	"server-room-auth/pkg/jwt"
	"server-room-auth/pkg/utils"
)

type AuthService struct {
	userRepo *repository.UserRepository
}

func NewAuthService(repo *repository.UserRepository) *AuthService {
	return &AuthService{userRepo: repo}
}

func (s *AuthService) Login(nik, password string) (string, string, *model.User, error) {
	// Cek NIK
	user, err := s.userRepo.FindByNIK(nik)
	if err != nil {
		return "", "", nil, errors.New("NIK yang anda masukkan tidak terdaftar")
	}

	// Cek status akun aktif
	if !user.IsActive {
		return "", "", nil, errors.New("Akun pengguna sedang dinonaktifkan")
	}

	// Cek password
	if user.PasswordHash == "" || !utils.CheckPasswordHash(password, user.PasswordHash) {
		return "", "", nil, errors.New("Password yang anda masukkan salah")
	}

	// Buat token sesi beserta jti sesi
	token, sessionJTI, err := jwt.GenerateJWTWithJTI(user.GetNIK(), user.Role, user.ID.String())
	if err != nil {
		return "", "", nil, errors.New("Gagal menghasilkan token sesi")
	}

	return token, sessionJTI, user, nil
}
