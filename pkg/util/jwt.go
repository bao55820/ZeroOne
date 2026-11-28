package util

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

var jwtSecret []byte

type Claims struct {
	UserID         uint   `json:"user_id"`
	Username       string `json:"username"`
	SessionVersion uint   `json:"session_version"`
	jwt.RegisteredClaims
}

// GenerateToken 生成真正的 JWT Token
func GenerateToken(id uint, username string) (string, error) {
	return GenerateTokenWithVersion(id, username, 0)
}

func GenerateTokenWithVersion(id uint, username string, version uint) (string, error) {
	if len(jwtSecret) == 0 {
		return "", errors.New("应用密钥未初始化")
	}
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	claims := Claims{
		UserID:         id,
		Username:       username,
		SessionVersion: version,
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        hex.EncodeToString(nonce),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(24 * time.Hour)),
			Issuer:    "gin-blog",
		},
	}

	tokenClaims := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return tokenClaims.SignedString(jwtSecret)
}

// ParseToken 解析并验证 Token
func ParseToken(token string) (*Claims, error) {
	if len(jwtSecret) == 0 {
		return nil, errors.New("应用密钥未初始化")
	}
	tokenClaims, err := jwt.ParseWithClaims(token, &Claims{}, func(t *jwt.Token) (interface{}, error) {
		return jwtSecret, nil
	}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer("gin-blog"), jwt.WithExpirationRequired())

	if tokenClaims != nil {
		if claims, ok := tokenClaims.Claims.(*Claims); ok && tokenClaims.Valid {
			return claims, nil
		}
	}
	return nil, err
}
