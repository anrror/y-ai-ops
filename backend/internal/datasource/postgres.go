package datasource

import (
	"context"
	"database/sql"

	"aiops/internal/dbclient"
)

// postgresSource 是基于 *sql.DB 的 PostgreSQL 只读数据源。
type postgresSource struct {
	name string
	c    *dbclient.Client
}

// NewPostgresSource 构造 PostgreSQL 数据源（接受已建立的 *sql.DB 连接）。
func NewPostgresSource(name string, db *sql.DB) Source {
	return &postgresSource{name: name, c: dbclient.New(db)}
}

func (s *postgresSource) Name() string { return s.name }
func (s *postgresSource) Type() Type   { return TypePostgres }

// Ping 用 "SELECT 1" 探测连通性。
func (s *postgresSource) Ping(ctx context.Context) error {
	_, err := s.c.Query(ctx, "SELECT 1")
	return err
}

// Describe 取版本 + 枚举 schema，映射为 {"version": "...", "schemas": [...]}。
func (s *postgresSource) Describe(ctx context.Context) (map[string]any, error) {
	verRows, err := s.c.Query(ctx, "SELECT version()")
	if err != nil {
		return nil, err
	}
	version := ""
	if len(verRows) > 0 {
		for _, v := range verRows[0] {
			if s, ok := v.(string); ok {
				version = s
				break
			}
		}
	}

	schemaRows, err := s.c.Query(ctx, "SELECT schema_name FROM information_schema.schemata ORDER BY schema_name")
	if err != nil {
		return nil, err
	}
	schemas := make([]string, 0, len(schemaRows))
	for _, r := range schemaRows {
		for _, v := range r {
			if name, ok := v.(string); ok {
				schemas = append(schemas, name)
			}
		}
	}

	return map[string]any{
		"version": version,
		"schemas": schemas,
	}, nil
}
