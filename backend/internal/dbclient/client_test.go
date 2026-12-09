package dbclient

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

// newMock 构造 sqlmock 数据库与只读客户端；关闭由 t.Cleanup 负责。
func newMock(t *testing.T) (*Client, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return New(db), mock
}

// TestClientQuerySuccess 验证成功查询：2 行 3 列，列名正确，值类型
// 还原为 string / int64 / time.Time。
func TestClientQuerySuccess(t *testing.T) {
	client, mock := newMock(t)

	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	ts2 := ts.Add(time.Minute)
	rows := sqlmock.NewRows([]string{"name", "value", "ts"}).
		AddRow("cpu_usage", int64(42), ts).
		AddRow("mem_usage", int64(80), ts2)
	mock.ExpectQuery(`SELECT name, value, ts FROM metric WHERE name = $1 ORDER BY ts DESC LIMIT $2`).
		WithArgs("cpu_usage", 10).
		WillReturnRows(rows)

	got, err := client.Query(context.Background(),
		`SELECT name, value, ts FROM metric WHERE name = $1 ORDER BY ts DESC LIMIT $2`,
		"cpu_usage", 10)
	if err != nil {
		t.Fatalf("Query() error = %v, want nil", err)
	}
	if len(got) != 2 {
		t.Fatalf("Query() len = %d, want 2", len(got))
	}

	r0 := got[0]
	if r0["name"] != "cpu_usage" {
		t.Fatalf("row0 name = %v, want cpu_usage", r0["name"])
	}
	if v, ok := r0["value"].(int64); !ok || v != 42 {
		t.Fatalf("row0 value = %v (%T), want int64(42)", r0["value"], r0["value"])
	}
	if v, ok := r0["ts"].(time.Time); !ok || !v.Equal(ts) {
		t.Fatalf("row0 ts = %v (%T), want %v", r0["ts"], r0["ts"], ts)
	}

	r1 := got[1]
	if r1["name"] != "mem_usage" {
		t.Fatalf("row1 name = %v, want mem_usage", r1["name"])
	}
	if v, ok := r1["value"].(int64); !ok || v != 80 {
		t.Fatalf("row1 value = %v (%T), want int64(80)", r1["value"], r1["value"])
	}
	if v, ok := r1["ts"].(time.Time); !ok || !v.Equal(ts2) {
		t.Fatalf("row1 ts = %v (%T), want %v", r1["ts"], r1["ts"], ts2)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

// TestClientQueryEmptyResult 验证空结果：返回非 nil 空切片。
func TestClientQueryEmptyResult(t *testing.T) {
	client, mock := newMock(t)

	mock.ExpectQuery(`SELECT name, value FROM metric WHERE name = $1`).
		WithArgs("nonexistent").
		WillReturnRows(sqlmock.NewRows([]string{"name", "value"}))

	got, err := client.Query(context.Background(), `SELECT name, value FROM metric WHERE name = $1`, "nonexistent")
	if err != nil {
		t.Fatalf("Query() error = %v, want nil", err)
	}
	if got == nil {
		t.Fatal("Query() returned nil slice, want non-nil empty slice")
	}
	if len(got) != 0 {
		t.Fatalf("Query() len = %d, want 0", len(got))
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

// TestClientQueryError 验证查询错误传播。
func TestClientQueryError(t *testing.T) {
	client, mock := newMock(t)

	mock.ExpectQuery(`SELECT name, value FROM metric WHERE name = $1`).
		WithArgs("cpu_usage").
		WillReturnError(errors.New("connection refused"))

	got, err := client.Query(context.Background(), `SELECT name, value FROM metric WHERE name = $1`, "cpu_usage")
	if err == nil {
		t.Fatal("Query() error = nil, want non-nil")
	}
	if err.Error() != "connection refused" {
		t.Fatalf("Query() error = %q, want %q", err.Error(), "connection refused")
	}
	if got != nil {
		t.Fatalf("Query() returned %v on error, want nil", got)
	}
}

// TestClientQueryNullValue 验证列值含 NULL 时扫描为 nil 不 panic。
func TestClientQueryNullValue(t *testing.T) {
	client, mock := newMock(t)

	mock.ExpectQuery(`SELECT name, value FROM metric WHERE name = $1`).
		WithArgs("cpu_usage").
		WillReturnRows(sqlmock.NewRows([]string{"name", "value"}).
			AddRow("cpu_usage", nil))

	got, err := client.Query(context.Background(), `SELECT name, value FROM metric WHERE name = $1`, "cpu_usage")
	if err != nil {
		t.Fatalf("Query() error = %v, want nil", err)
	}
	if len(got) != 1 {
		t.Fatalf("Query() len = %d, want 1", len(got))
	}
	if got[0]["name"] != "cpu_usage" {
		t.Fatalf("name = %v, want cpu_usage", got[0]["name"])
	}
	if got[0]["value"] != nil {
		t.Fatalf("value = %v (%T), want nil", got[0]["value"], got[0]["value"])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

// TestClientQueryParameterizedArgs 验证 SQL 参数化：args 独立传参（非拼接）。
// 若实现把 args 拼进 SQL 文本，查询串将不再等于含 $1/$2 占位符的模板，
// ExpectationsWereMet 会报 unmet expectation。
func TestClientQueryParameterizedArgs(t *testing.T) {
	client, mock := newMock(t)

	const q = `SELECT name, value FROM metric WHERE name = $1 LIMIT $2`
	mock.ExpectQuery(q).
		WithArgs("cpu_usage", 10).
		WillReturnRows(sqlmock.NewRows([]string{"name", "value"}).
			AddRow("cpu_usage", int64(99)))

	got, err := client.Query(context.Background(), q, "cpu_usage", 10)
	if err != nil {
		t.Fatalf("Query() error = %v, want nil", err)
	}
	if len(got) != 1 || got[0]["name"] != "cpu_usage" {
		t.Fatalf("Query() result mismatch: %v", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("args not passed as separate parameters (concatenated into SQL?): %v", err)
	}
}

// TestClientQueryJSONBReturnsBytes 验证 jsonb 列以 []byte 原样返回（调用方自行 unmarshal）。
func TestClientQueryJSONBReturnsBytes(t *testing.T) {
	client, mock := newMock(t)

	raw := []byte(`{"cpu":0.8}`)
	mock.ExpectQuery(`SELECT name, labels FROM service WHERE name = $1`).
		WithArgs("svc-1").
		WillReturnRows(sqlmock.NewRows([]string{"name", "labels"}).
			AddRow("svc-1", raw))

	got, err := client.Query(context.Background(), `SELECT name, labels FROM service WHERE name = $1`, "svc-1")
	if err != nil {
		t.Fatalf("Query() error = %v, want nil", err)
	}
	if len(got) != 1 {
		t.Fatalf("Query() len = %d, want 1", len(got))
	}
	b, ok := got[0]["labels"].([]byte)
	if !ok {
		t.Fatalf("labels = %v (%T), want []byte", got[0]["labels"], got[0]["labels"])
	}
	if string(b) != string(raw) {
		t.Fatalf("labels = %q, want %q", string(b), string(raw))
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}
