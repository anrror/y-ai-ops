package datasource

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

// TestPostgresSourceTypeAndName 验证 Type()/Name() 元数据。
func TestPostgresSourceTypeAndName(t *testing.T) {
	db, _ := newSQLMock(t)
	s := NewPostgresSource("pg-main", db)
	if s.Name() != "pg-main" {
		t.Fatalf("Name() = %q, want %q", s.Name(), "pg-main")
	}
	if s.Type() != TypePostgres {
		t.Fatalf("Type() = %q, want %q", s.Type(), TypePostgres)
	}
}

// TestPostgresSourcePing 验证 Ping 执行 "SELECT 1"。
func TestPostgresSourcePing(t *testing.T) {
	db, mock := newSQLMock(t)
	mock.ExpectQuery("SELECT 1").
		WillReturnRows(sqlmock.NewRows([]string{"?column?"}).AddRow(1))

	s := NewPostgresSource("pg-main", db)
	if err := s.Ping(context.Background()); err != nil {
		t.Fatalf("Ping() error = %v, want nil", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

// TestPostgresSourcePingError 验证 Ping 错误传播。
func TestPostgresSourcePingError(t *testing.T) {
	db, mock := newSQLMock(t)
	mock.ExpectQuery("SELECT 1").WillReturnError(errors.New("connection refused"))

	s := NewPostgresSource("pg-main", db)
	if err := s.Ping(context.Background()); err == nil {
		t.Fatal("Ping() error = nil, want non-nil")
	}
}

// TestPostgresSourceDescribe 验证 Describe：取版本 + 枚举 schema，
// 映射为 {"version": "...", "schemas": [...]}。
func TestPostgresSourceDescribe(t *testing.T) {
	db, mock := newSQLMock(t)
	mock.ExpectQuery("SELECT version()").
		WillReturnRows(sqlmock.NewRows([]string{"version"}).AddRow("PostgreSQL 16.2"))
	mock.ExpectQuery("SELECT schema_name FROM information_schema.schemata ORDER BY schema_name").
		WillReturnRows(sqlmock.NewRows([]string{"schema_name"}).
			AddRow("public").
			AddRow("information_schema"))

	s := NewPostgresSource("pg-main", db)
	d, err := s.Describe(context.Background())
	if err != nil {
		t.Fatalf("Describe() error = %v, want nil", err)
	}
	if d["version"] != "PostgreSQL 16.2" {
		t.Fatalf("version = %v, want %q", d["version"], "PostgreSQL 16.2")
	}
	schemas, ok := d["schemas"].([]string)
	if !ok {
		t.Fatalf("schemas = %v (%T), want []string", d["schemas"], d["schemas"])
	}
	if len(schemas) != 2 || schemas[0] != "public" || schemas[1] != "information_schema" {
		t.Fatalf("schemas = %v, want [public information_schema]", schemas)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

// TestPostgresSourceDescribeVersionError 验证取版本失败时 Describe 报错。
func TestPostgresSourceDescribeVersionError(t *testing.T) {
	db, mock := newSQLMock(t)
	mock.ExpectQuery("SELECT version()").WillReturnError(errors.New("version query failed"))

	s := NewPostgresSource("pg-main", db)
	if _, err := s.Describe(context.Background()); err == nil {
		t.Fatal("Describe() error = nil, want non-nil")
	}
}
