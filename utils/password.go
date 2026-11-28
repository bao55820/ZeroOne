package utils

import (
	"golang.org/x/crypto/bcrypt"
)

// HashPassword 生成密码哈希 (Bcrypt)
func HashPassword(password string) string {
	// 使用默认的 Cost (10) 进行加密
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return ""
	}
	return string(bytes)
}

// CheckPassword 校验密码 (Bcrypt)
func CheckPassword(password, hash string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	return err == nil
}
