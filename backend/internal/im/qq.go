package im

import (
	"crypto/ed25519"
	"encoding/base64"
)

// ParseSeed 将 QQ 提供的 base64 编码 seed（32 字节）解码为字节。
func ParseSeed(b64 string) ([]byte, error) {
	return base64.StdEncoding.DecodeString(b64)
}

// VerifyEd25519 用 QQ 提供的 Ed25519 seed 派生公钥并验签。
// publicKeySeed 为 32 字节 seed；message 为待验签原文；signature 为签名。
// 命名为 VerifyEd25519 以避免与企微 VerifySignature 在同一包内重名。
func VerifyEd25519(publicKeySeed, message, signature []byte) bool {
	if len(publicKeySeed) != ed25519.SeedSize {
		return false
	}
	pub := ed25519.NewKeyFromSeed(publicKeySeed).Public().(ed25519.PublicKey)
	return ed25519.Verify(pub, message, signature)
}

// VerifyEd25519B64 以 base64 编码的 seed 验签；seed 非法时返回 false。
func VerifyEd25519B64(seedB64 string, message, signature []byte) bool {
	seed, err := ParseSeed(seedB64)
	if err != nil {
		return false
	}
	return VerifyEd25519(seed, message, signature)
}
