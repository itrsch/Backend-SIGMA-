package service

import (
	"errors"
	"time"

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

func (s *AuthService) Login(nik, password string) (string, *model.User, error) {
	// 1. Cek NIK
	user, err := s.userRepo.FindByNIK(nik)
	if err != nil {
		return "", nil, errors.New("NIK yang anda masukkan tidak terdaftar")
	}

	// 2. Cek password (pastikan password tidak kosong)
	if user.PasswordHash == "" || !utils.CheckPasswordHash(password, user.PasswordHash) {
		return "", nil, errors.New("Password yang anda masukkan salah")
	}

	// 3. Update waktu login terakhir
	now := time.Now()
	user.LastLogin = &now
	_ = s.userRepo.UpdateUser(user)

	// 4. Generate Token
	token, err := jwt.GenerateJWT(user.GetNIK(), user.Role)
	if err != nil {
		return "", nil, errors.New("Gagal menghasilkan token sesi")
	}

	return token, user, nil
}
