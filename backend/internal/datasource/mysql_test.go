package datasource

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

// newSQLMock 构造 sqlmock 数据库；关闭由 t.Cleanup 负责。
func newSQLMock(t *testing.T) (*sql.DB, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db, mock
}

// TestMySQLSourceTypeAndName 验证 Type()/Name() 元数据。
func TestMySQLSourceTypeAndName(t *testing.T) {
	db, _ := newSQLMock(t)
	s := NewMySQLSource("mysql-main", db)
	if s.Name() != "mysql-main" {
		t.Fatalf("Name() = %q, want %q", s.Name(), "mysql-main")
	}
	if s.Type() != TypeMySQL {
		t.Fatalf("Type() = %q, want %q", s.Type(), TypeMySQL)
	}
}

// TestMySQLSourcePing 验证 Ping 执行 "SELECT 1" 且成功。
func TestMySQLSourcePing(t *testing.T) {
	db, mock := newSQLMock(t)
	mock.ExpectQuery("SELECT 1").
		WillReturnRows(sqlmock.NewRows([]string{"1"}).AddRow(1))

	s := NewMySQLSource("mysql-main", db)
	if err := s.Ping(context.Background()); err != nil {
		t.Fatalf("Ping() error = %v, want nil", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

// TestMySQLSourcePingError 验证 Ping 错误传播。
func TestMySQLSourcePingError(t *testing.T) {
	db, mock := newSQLMock(t)
	mock.ExpectQuery("SELECT 1").WillReturnError(errors.New("connection refused"))

	s := NewMySQLSource("mysql-main", db)
	if err := s.Ping(context.Background()); err == nil {
		t.Fatal("Ping() error = nil, want non-nil")
	}
}

// TestMySQLSourceDescribe 验证 Describe 执行 "SHOW DATABASES" 并映射
// 为 {"count": N, "databases": [...]}。
func TestMySQLSourceDescribe(t *testing.T) {
	db, mock := newSQLMock(t)
	mock.ExpectQuery("SHOW DATABASES").
		WillReturnRows(sqlmock.NewRows([]string{"Database"}).
			AddRow("information_schema").
			AddRow("mysql").
			AddRow("app"))

	s := NewMySQLSource("mysql-main", db)
	d, err := s.Describe(context.Background())
	if err != nil {
		t.Fatalf("Describe() error = %v, want nil", err)
	}
	if d["count"] != 3 {
		t.Fatalf("count = %v, want 3", d["count"])
	}
	dbs, ok := d["databases"].([]string)
	if !ok {
		t.Fatalf("databases = %v (%T), want []string", d["databases"], d["databases"])
	}
	if len(dbs) != 3 || dbs[0] != "information_schema" || dbs[1] != "mysql" || dbs[2] != "app" {
		t.Fatalf("databases = %v, want [information_schema mysql app]", dbs)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

// TestMySQLSourceDescribeBytes 验证驱动返回 []byte 时（真实 MySQL driver 行为）
// 也能正确解析库名（回归修复：曾因 v.(string) 断言失败导致 databases 为空）。
func TestMySQLSourceDescribeBytes(t *testing.T) {
	db, mock := newSQLMock(t)
	mock.ExpectQuery("SHOW DATABASES").
		WillReturnRows(sqlmock.NewRows([]string{"Database"}).
			AddRow([]byte("information_schema")).
			AddRow([]byte("app")))

	s := NewMySQLSource("mysql-main", db)
	d, err := s.Describe(context.Background())
	if err != nil {
		t.Fatalf("Describe() error = %v, want nil", err)
	}
	if d["count"] != 2 {
		t.Fatalf("count = %v, want 2", d["count"])
	}
	dbs := d["databases"].([]string)
	if len(dbs) != 2 || dbs[0] != "information_schema" || dbs[1] != "app" {
		t.Fatalf("databases = %v, want [information_schema app]", dbs)
	}
}

// TestMySQLSourceDescribeEmpty 验证无数据库时 databases 为非 nil 空切片。
func TestMySQLSourceDescribeEmpty(t *testing.T) {
	db, mock := newSQLMock(t)
	mock.ExpectQuery("SHOW DATABASES").
		WillReturnRows(sqlmock.NewRows([]string{"Database"}))

	s := NewMySQLSource("mysql-main", db)
	d, err := s.Describe(context.Background())
	if err != nil {
		t.Fatalf("Describe() error = %v, want nil", err)
	}
	if d["count"] != 0 {
		t.Fatalf("count = %v, want 0", d["count"])
	}
	dbs := d["databases"].([]string)
	if dbs == nil {
		t.Fatal("databases = nil, want non-nil empty slice")
	}
	if len(dbs) != 0 {
		t.Fatalf("len(databases) = %d, want 0", len(dbs))
	}
}
