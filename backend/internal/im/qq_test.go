package im

import (
	"crypto/ed25519"
	"encoding/base64"
	"testing"
)

// TestVerifySignature_Roundtrip 用 ed25519.GenerateKey 生成密钥对，取私钥 seed
// 作 publicKeySeed，签名后 Verify 须返回 true。
func TestVerifySignature_Roundtrip(t *testing.T) {
	_, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("GenerateKey error = %v", err)
	}
	seed := priv.Seed()
	msg := []byte("hello qq bot")
	sig := ed25519.Sign(priv, msg)

	if !VerifyEd25519(seed, msg, sig) {
		t.Fatal("VerifyEd25519(seed) = false, want true")
	}
}

// TestVerifySignature_TamperedMessage 篡改 message 后 Verify 须返回 false。
func TestVerifySignature_TamperedMessage(t *testing.T) {
	_, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("GenerateKey error = %v", err)
	}
	seed := priv.Seed()
	msg := []byte("hello")
	sig := ed25519.Sign(priv, msg)

	msg[0] ^= 0xff
	if VerifyEd25519(seed, msg, sig) {
		t.Fatal("篡改 message 后 = true, want false")
	}
}

// TestVerifySignature_WrongSeed 用其它密钥的 seed 验签须返回 false。
func TestVerifySignature_WrongSeed(t *testing.T) {
	_, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("GenerateKey error = %v", err)
	}
	msg := []byte("hello")
	sig := ed25519.Sign(priv, msg)

	_, wrong, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("GenerateKey error = %v", err)
	}
	if VerifyEd25519(wrong.Seed(), msg, sig) {
		t.Fatal("错误 seed 验签 = true, want false")
	}
}

// TestVerifySignatureB64 覆盖 base64 seed 的验签入口及篡改场景。
func TestVerifySignatureB64(t *testing.T) {
	_, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("GenerateKey error = %v", err)
	}
	seedB64 := base64.StdEncoding.EncodeToString(priv.Seed())
	msg := []byte("msg")
	sig := ed25519.Sign(priv, msg)

	if !VerifyEd25519B64(seedB64, msg, sig) {
		t.Fatal("VerifyEd25519B64 = false, want true")
	}

	tampered := append([]byte("X"), msg[1:]...)
	if VerifyEd25519B64(seedB64, tampered, sig) {
		t.Fatal("篡改 message 后 VerifyEd25519B64 = true, want false")
	}
	if VerifyEd25519B64("!!!not-base64!!!", msg, sig) {
		t.Fatal("非法 base64 seed 验签 = true, want false")
	}
}

// TestParseSeed 验证 base64 seed 解析与非法输入错误。
func TestParseSeed(t *testing.T) {
	seed, err := ParseSeed(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatalf("ParseSeed error = %v", err)
	}
	if len(seed) != 32 {
		t.Fatalf("len(seed) = %d, want 32", len(seed))
	}
	if _, err := ParseSeed("!!!not-base64!!!"); err == nil {
		t.Fatal("非法 base64 = nil error, want error")
	}
}
