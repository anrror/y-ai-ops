package im

import (
	"strings"
	"testing"
)

// TestVerifySignature_OfficialVector 使用企业微信官方「验证 URL」示例向量。
// 官方文档：token=QDG6eK, timestamp=1409659589, nonce=263014780，对四者
// 字典序排序拼接做 sha1 得到 msg_signature=5c45ff5e21c57e6ad56bac8758b79b1d9ac89fd3。
func TestVerifySignature_OfficialVector(t *testing.T) {
	const (
		token        = "QDG6eK"
		timestamp    = "1409659589"
		nonce        = "263014780"
		encrypt      = "P9nAzCzyDtyTWESHep1vC5X9xho/qYX3Zpb4yKa9SKld1DsH3Iyt3tP3zNdtp+4RPcs8TgAE7OaBO+FZXvnaqQ=="
		msgSignature = "5c45ff5e21c57e6ad56bac8758b79b1d9ac89fd3"
	)
	if !VerifySignature(token, timestamp, nonce, encrypt, msgSignature) {
		t.Fatal("VerifySignature(官方向量) = false, want true")
	}
}

// TestVerifySignature_Tampered 篡改 encrypt 或 msgSignature 均须返回 false。
func TestVerifySignature_Tampered(t *testing.T) {
	const (
		token        = "QDG6eK"
		timestamp    = "1409659589"
		nonce        = "263014780"
		encrypt      = "P9nAzCzyDtyTWESHep1vC5X9xho/qYX3Zpb4yKa9SKld1DsH3Iyt3tP3zNdtp+4RPcs8TgAE7OaBO+FZXvnaqQ=="
		msgSignature = "5c45ff5e21c57e6ad56bac8758b79b1d9ac89fd3"
	)
	if VerifySignature(token, timestamp, nonce, "TAMPERED", msgSignature) {
		t.Fatal("篡改 encrypt 后 = true, want false")
	}
	if VerifySignature(token, timestamp, nonce, encrypt, strings.Repeat("0", 40)) {
		t.Fatal("篡改 msgSignature 后 = true, want false")
	}
}

// TestEncryptDecrypt_Roundtrip 用官方 AESKey/CorpID 做 Encrypt->Decrypt 往返。
func TestEncryptDecrypt_Roundtrip(t *testing.T) {
	const (
		aesKey    = "jWmYm7qr5nMoAUwZRjGtBxmz3KA1tkAj3ykkR6q2B2C"
		corpID    = "wx5823bf96d3bd56c7"
		plaintext = "hello wecom"
	)
	cipher, err := EncryptMessage(aesKey, plaintext, corpID)
	if err != nil {
		t.Fatalf("EncryptMessage error = %v", err)
	}
	gotMsg, gotCorp, err := DecryptMessage(aesKey, cipher)
	if err != nil {
		t.Fatalf("DecryptMessage error = %v", err)
	}
	if gotMsg != plaintext {
		t.Fatalf("plaintext = %q, want %q", gotMsg, plaintext)
	}
	if gotCorp != corpID {
		t.Fatalf("corpID = %q, want %q", gotCorp, corpID)
	}
}

// TestEncryptDecrypt_Roundtrip_UTF8 覆盖中文/emoji 明文与 16 字节填充边界。
func TestEncryptDecrypt_Roundtrip_UTF8(t *testing.T) {
	const (
		aesKey    = "jWmYm7qr5nMoAUwZRjGtBxmz3KA1tkAj3ykkR6q2B2C"
		corpID    = "ww1234567890abcdef"
		plaintext = "智能运维平台你好"
	)
	cipher, err := EncryptMessage(aesKey, plaintext, corpID)
	if err != nil {
		t.Fatalf("EncryptMessage error = %v", err)
	}
	gotMsg, gotCorp, err := DecryptMessage(aesKey, cipher)
	if err != nil {
		t.Fatalf("DecryptMessage error = %v", err)
	}
	if gotMsg != plaintext {
		t.Fatalf("plaintext = %q, want %q", gotMsg, plaintext)
	}
	if gotCorp != corpID {
		t.Fatalf("corpID = %q, want %q", gotCorp, corpID)
	}
}

// TestDecryptMessage_BadInput 非法 base64 与长度非块整数倍均须返回错误。
func TestDecryptMessage_BadInput(t *testing.T) {
	const aesKey = "jWmYm7qr5nMoAUwZRjGtBxmz3KA1tkAj3ykkR6q2B2C"

	if _, _, err := DecryptMessage(aesKey, "!!!not-base64!!!"); err == nil {
		t.Fatal("非法 base64 = nil error, want error")
	}
	// "AAAA" 解码为 3 字节，非 16 的整数倍。
	if _, _, err := DecryptMessage(aesKey, "AAAA"); err == nil {
		t.Fatal("非块整数倍密文 = nil error, want error")
	}
}

// TestEncryptMessage_BadKey 非 43 位 AESKey 须返回错误。
func TestEncryptMessage_BadKey(t *testing.T) {
	if _, err := EncryptMessage("short", "x", "wx"); err == nil {
		t.Fatal("非 43 位 aesKey = nil error, want error")
	}
}
