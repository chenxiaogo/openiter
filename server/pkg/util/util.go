package util

import (
	"crypto/rand"
	"encoding/hex"
	"os"
)

// ID 生成 20 位十六进制随机标识。
func ID() string {
	var token [10]byte
	if _, err := rand.Read(token[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(token[:])
}

// Env 读取环境变量，为空时返回默认值。
func Env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
