package datasource

import (
	"context"
	"database/sql"

	"aiops/internal/dbclient"
)

// mysqlSource 是基于 *sql.DB 的 MySQL 只读数据源。
// 复用 dbclient.Client 的只读查询语义（Query 返回列名→值的行集）。
type mysqlSource struct {
	name string
	c    *dbclient.Client
}

// NewMySQLSource 构造 MySQL 数据源（接受已建立的 *sql.DB 连接，便于测试注入；
// 生产装配时由调用方用 Config.DSN 建连接后传入）。
func NewMySQLSource(name string, db *sql.DB) Source {
	return &mysqlSource{name: name, c: dbclient.New(db)}
}

func (s *mysqlSource) Name() string { return s.name }
func (s *mysqlSource) Type() Type   { return TypeMySQL }

// Ping 用 "SELECT 1" 探测连通性。
func (s *mysqlSource) Ping(ctx context.Context) error {
	_, err := s.c.Query(ctx, "SELECT 1")
	return err
}

// Describe 枚举数据库，映射为 {"count": N, "databases": [...]}。
func (s *mysqlSource) Describe(ctx context.Context) (map[string]any, error) {
	rows, err := s.c.Query(ctx, "SHOW DATABASES")
	if err != nil {
		return nil, err
	}
	// SHOW DATABASES 列名为 Database；驱动可能返回 string 或 []byte。
	databases := make([]string, 0, len(rows))
	for _, r := range rows {
		for _, col := range []string{"Database", "database"} {
			if v, ok := r[col]; ok {
				if name, ok := stringValue(v); ok && name != "" {
					databases = append(databases, name)
				}
				break
			}
		}
	}
	return map[string]any{
		"count":     len(databases),
		"databases": databases,
	}, nil
}

// stringValue 把 string / []byte 统一转为 string。
func stringValue(v any) (string, bool) {
	switch t := v.(type) {
	case string:
		return t, true
	case []byte:
		return string(t), true
	default:
		return "", false
	}
}
