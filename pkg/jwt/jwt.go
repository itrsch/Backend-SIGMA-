package jwt

import (
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

var JWTSecret []byte

const (
	TokenIssuer   = "iot-monitor-rs-citra-husada"
	TokenDuration = 24 * time.Hour
)

// Inisialisasi secret JWT
func InitJWTSecret(secret string) {
	JWTSecret = []byte(secret)
}

// Buat token JWT
func GenerateJWT(nik, role string, userID ...string) (string, error) {
	now := time.Now()
	claims := jwt.MapClaims{
		"iss":  TokenIssuer,
		"jti":  uuid.New().String(),
		"iat":  now.Unix(),
		"exp":  now.Add(TokenDuration).Unix(),
		"nbf":  now.Unix(),
		"nik":  nik,
		"role": role,
	}

	if len(userID) > 0 && userID[0] != "" {
		claims["sub"] = userID[0]
		claims["user_id"] = userID[0]
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(JWTSecret)
}

// Verifikasi dan parse token JWT
func ParseAndVerify(tokenString string) (jwt.MapClaims, error) {
	token, err := jwt.Parse(tokenString, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("metode penandatanganan tidak valid: %v", token.Header["alg"])
		}
		return JWTSecret, nil
	},
		jwt.WithIssuer(TokenIssuer),
		jwt.WithExpirationRequired(),
	)

	if err != nil || !token.Valid {
		return nil, fmt.Errorf("token tidak valid atau sudah kadaluarsa")
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return nil, fmt.Errorf("gagal mengekstrak payload token")
	}

	return claims, nil
}
