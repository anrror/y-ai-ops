// Package pgstore 为 audit / session / auth 三个模块提供 PostgreSQL 持久化实现。
// 本包只依赖 database/sql 接口（不 import pgx 具体类型），生产接线由 main 层用
// pgx/v5/stdlib 注册 driver；测试层用 sqlmock 验证 SQL 文本与参数映射。
package pgstore

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"time"
)

// DB 是 pgstore 包内共享的 database/sql 包装，各 PgStore 持有 *DB。
type DB struct {
	db *sql.DB
}

// NewDB 构造共享 DB。
func NewDB(db *sql.DB) *DB { return &DB{db: db} }

// newID 生成 32 位十六进制随机字符串主键（crypto/rand），不依赖 gen_random_uuid。
func newID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // variant 10xx
	return hex.EncodeToString(b[:]), nil
}

// marshalJSON 将 jsonb 字段序列化为 []byte；nil 接口值写 JSON null。
func marshalJSON(v any) ([]byte, error) {
	if v == nil {
		return []byte("null"), nil
	}
	return json.Marshal(v)
}

// unmarshalJSON 反序列化 jsonb 字段；空字节（SQL NULL）保持 dst 零值不变。
func unmarshalJSON(b []byte, dst any) error {
	if len(b) == 0 {
		return nil
	}
	return json.Unmarshal(b, dst)
}

// nullableString 空字符串 → nil（SQL NULL）。
func nullableString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// nullableText 将 *string 转为 nil 或 string。
func nullableText(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

// nullableTime 将 *time.Time 转为 nil 或 time.Time。
func nullableTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return *t
}
