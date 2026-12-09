package im

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/url"
	"testing"
)

// referenceSign 用标准库独立实现钉钉加签，作为测试的期望值来源。
func referenceSign(timestamp int64, secret string) string {
	h := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(h, "%d\n%s", timestamp, secret)
	return url.QueryEscape(base64.StdEncoding.EncodeToString(h.Sum(nil)))
}

// TestSign_FixedVector 固定 timestamp+secret 的已知加签值（钉钉官方示例时间戳）。
func TestSign_FixedVector(t *testing.T) {
	const (
		ts     = int64(1577262236757)
		secret = "SEC1234567890abcdef"
		want   = "f7qQ1A8KagEZ45y1gasTtKsEq5ERTeDXP9T%2BWkIqzDk%3D"
	)
	if got := Sign(ts, secret); got != want {
		t.Fatalf("Sign() = %q, want %q", got, want)
	}
}

// TestSign_MatchesReference 与同测试内标准库参考实现一致。
func TestSign_MatchesReference(t *testing.T) {
	const (
		ts     = int64(1577262236757)
		secret = "SEC1234567890abcdef"
	)
	if got, want := Sign(ts, secret), referenceSign(ts, secret); got != want {
		t.Fatalf("Sign() = %q, want %q", got, want)
	}
}

// TestSign_DiffersByTimestamp 不同 timestamp 须产生不同 sign。
func TestSign_DiffersByTimestamp(t *testing.T) {
	const secret = "SEC1234567890abcdef"
	if Sign(1577262236757, secret) == Sign(1577262236758, secret) {
		t.Fatal("不同 timestamp 产生相同 sign")
	}
}
