package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
)

// NewReviewManageToken 生成作者侧写凭证，算法与 server.mjs 的 newManageToken 一致：
// mt_ 前缀 + 32 字节随机数的 base64url（无填充，43 字符）。
// 原文只在建包响应里回一次，库里只存 sha256。
func NewReviewManageToken() string {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		panic(fmt.Sprintf("review: crypto/rand failed: %v", err))
	}
	return ReviewManageTokenPrefix + base64.RawURLEncoding.EncodeToString(buf)
}

// HashReviewManageToken 返回凭证的 sha256 十六进制串，与 server.mjs 的 sha256 一致。
func HashReviewManageToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// ReviewManageTokenMatches 定时安全比较Bearer凭证与库里的哈希。
// 长度不等时也走一次比较，避免用耗时差泄露哈希长度。
func ReviewManageTokenMatches(token, hash string) bool {
	actual, err := hex.DecodeString(HashReviewManageToken(token))
	if err != nil {
		return false
	}
	expected, err := hex.DecodeString(hash)
	if err != nil || len(actual) != len(expected) {
		return false
	}
	return subtle.ConstantTimeCompare(actual, expected) == 1
}
