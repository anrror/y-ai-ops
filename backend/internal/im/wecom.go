// Package im 实现企业微信 / 钉钉 / QQ 三端 IM 平台的签名与加解密纯算法。
// 本包不接网络，仅提供可由回调 handler 复用的叶子函数。
package im

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// SignForWecom 计算企业微信回调签名（与 VerifySignature 同算法，供测试与生产复用）。
func SignForWecom(token, timestamp, nonce, encrypt string) string {
	parts := []string{token, timestamp, nonce, encrypt}
	sort.Strings(parts)
	sum := sha1.Sum([]byte(strings.Join(parts, "")))
	return hex.EncodeToString(sum[:])
}

// VerifySignature 校验企业微信回调签名：对 token/timestamp/nonce/encrypt 四者
// 字典序排序后无分隔拼接，做 sha1，与 msgSignature 比对。
func VerifySignature(token, timestamp, nonce, encrypt, msgSignature string) bool {
	return SignForWecom(token, timestamp, nonce, encrypt) == msgSignature
}

// decodeAESKey 将企业微信 43 位 base64 AESKey 补 "=" 后解码为 32 字节密钥。
func decodeAESKey(aesKey string) ([]byte, error) {
	if len(aesKey) != 43 {
		return nil, fmt.Errorf("im: invalid aesKey length %d, want 43", len(aesKey))
	}
	key, err := base64.StdEncoding.DecodeString(aesKey + "=")
	if err != nil {
		return nil, fmt.Errorf("im: decode aesKey: %w", err)
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("im: decoded aesKey length %d, want 32", len(key))
	}
	return key, nil
}

// EncryptMessage 按企业微信约定加密：明文 = 16 字节随机 + 4 字节大端长度 +
// msg + corpID，PKCS7 填充，AES-256-CBC（IV = key 前 16 字节），结果 base64。
func EncryptMessage(aesKey, plaintext, corpID string) (string, error) {
	key, err := decodeAESKey(aesKey)
	if err != nil {
		return "", err
	}

	msgLen := len(plaintext)
	buf := make([]byte, 16+4+msgLen+len(corpID))
	if _, err := rand.Read(buf[:16]); err != nil {
		return "", fmt.Errorf("im: rand prefix: %w", err)
	}
	binary.BigEndian.PutUint32(buf[16:20], uint32(msgLen))
	copy(buf[20:20+msgLen], plaintext)
	copy(buf[20+msgLen:], corpID)

	padded := pkcs7Pad(buf, aes.BlockSize)

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("im: new cipher: %w", err)
	}
	out := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, key[:aes.BlockSize]).CryptBlocks(out, padded)

	return base64.StdEncoding.EncodeToString(out), nil
}

// DecryptMessage 解密企业微信密文，返回明文与 corpID。
func DecryptMessage(aesKey, ciphertext string) (string, string, error) {
	key, err := decodeAESKey(aesKey)
	if err != nil {
		return "", "", err
	}
	data, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return "", "", fmt.Errorf("im: base64 decode: %w", err)
	}
	if len(data) == 0 || len(data)%aes.BlockSize != 0 {
		return "", "", errors.New("im: ciphertext length not multiple of block size")
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", "", fmt.Errorf("im: new cipher: %w", err)
	}
	out := make([]byte, len(data))
	cipher.NewCBCDecrypter(block, key[:aes.BlockSize]).CryptBlocks(out, data)

	plain, err := pkcs7Unpad(out, aes.BlockSize)
	if err != nil {
		return "", "", err
	}
	if len(plain) < 20 {
		return "", "", errors.New("im: plaintext shorter than 20 bytes")
	}
	msgLen := int(binary.BigEndian.Uint32(plain[16:20]))
	body := plain[20:]
	if msgLen > len(body) {
		return "", "", errors.New("im: msg length exceeds plaintext")
	}
	return string(body[:msgLen]), string(body[msgLen:]), nil
}

// pkcs7Pad 按 blockSize 做 PKCS7 填充。
func pkcs7Pad(b []byte, blockSize int) []byte {
	n := blockSize - len(b)%blockSize
	return append(b, bytes.Repeat([]byte{byte(n)}, n)...)
}

// pkcs7Unpad 校验并去除 PKCS7 填充。
func pkcs7Unpad(b []byte, blockSize int) ([]byte, error) {
	if len(b) == 0 || len(b)%blockSize != 0 {
		return nil, errors.New("im: invalid padded length")
	}
	n := int(b[len(b)-1])
	if n == 0 || n > blockSize || n > len(b) {
		return nil, errors.New("im: invalid padding size")
	}
	for _, c := range b[len(b)-n:] {
		if int(c) != n {
			return nil, errors.New("im: invalid padding bytes")
		}
	}
	return b[:len(b)-n], nil
}
