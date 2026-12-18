// Package idgen 生成带前缀的随机 ID，避免引入额外依赖。
package idgen

import (
	"crypto/rand"
	"encoding/hex"
)

// New 返回形如 "acc_9f2c1e4a7b3d5c6e" 的 ID。
func New(prefix string) string {
	var b [10]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("idgen: crypto/rand unavailable: " + err.Error())
	}
	if prefix == "" {
		return hex.EncodeToString(b[:])
	}
	return prefix + "_" + hex.EncodeToString(b[:])
}

// Token 生成 32 字节的会话令牌（hex 编码）。
func Token() string {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("idgen: crypto/rand unavailable: " + err.Error())
	}
	return hex.EncodeToString(b[:])
}
