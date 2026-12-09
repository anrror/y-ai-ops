package datasource

import (
	"context"
	"errors"
	"testing"

	"aiops/internal/redisclient"
)

// 编译期断言：*redisclient.Client 满足 Doer 窄接口。
var _ Doer = (*redisclient.Client)(nil)

// fakeDoer 记录调用并返回固定响应，用于验证 Redis 源的命令与解析逻辑。
type fakeDoer struct {
	pingReply any
	pingErr   error
	infoReply any
	infoErr   error
	dbsize    any
	dbsizeErr error
	calls     []string
}

func (f *fakeDoer) Auth(ctx context.Context, password string) error { return nil }

func (f *fakeDoer) Do(ctx context.Context, cmd string, args ...string) (any, error) {
	f.calls = append(f.calls, cmd)
	switch cmd {
	case "PING":
		return f.pingReply, f.pingErr
	case "INFO":
		return f.infoReply, f.infoErr
	case "DBSIZE":
		return f.dbsize, f.dbsizeErr
	}
	return nil, nil
}

const sampleInfoServer = "# Server\r\nredis_version:7.2.4\r\nredis_git_sha1:00000000\r\nredis_build_id:abc123\r\n"

// TestRedisSourceTypeAndName 验证 Type()/Name()。
func TestRedisSourceTypeAndName(t *testing.T) {
	s := NewRedisSource("redis-main", &fakeDoer{})
	if s.Name() != "redis-main" {
		t.Fatalf("Name() = %q, want %q", s.Name(), "redis-main")
	}
	if s.Type() != TypeRedis {
		t.Fatalf("Type() = %q, want %q", s.Type(), TypeRedis)
	}
}

// TestRedisSourcePing 验证 Ping 发送 PING 命令且成功。
func TestRedisSourcePing(t *testing.T) {
	f := &fakeDoer{pingReply: "PONG"}
	s := NewRedisSource("redis-main", f)
	if err := s.Ping(context.Background()); err != nil {
		t.Fatalf("Ping() error = %v, want nil", err)
	}
	if len(f.calls) != 1 || f.calls[0] != "PING" {
		t.Fatalf("calls = %v, want [PING]", f.calls)
	}
}

// TestRedisSourcePingError 验证 PING 失败时 Ping 报错。
func TestRedisSourcePingError(t *testing.T) {
	f := &fakeDoer{pingErr: errors.New("dial refused")}
	s := NewRedisSource("redis-main", f)
	if err := s.Ping(context.Background()); err == nil {
		t.Fatal("Ping() error = nil, want non-nil")
	}
}

// TestRedisSourceDescribe 验证 Describe 解析 INFO server 的 redis_version
// 与 DBSIZE，映射为 {"redis_version": "...", "dbsize": N}。
func TestRedisSourceDescribe(t *testing.T) {
	f := &fakeDoer{infoReply: sampleInfoServer, dbsize: int64(3)}
	s := NewRedisSource("redis-main", f)

	d, err := s.Describe(context.Background())
	if err != nil {
		t.Fatalf("Describe() error = %v, want nil", err)
	}
	if d["redis_version"] != "7.2.4" {
		t.Fatalf("redis_version = %v, want %q", d["redis_version"], "7.2.4")
	}
	if d["dbsize"] != int64(3) {
		t.Fatalf("dbsize = %v (%T), want int64(3)", d["dbsize"], d["dbsize"])
	}
	if len(f.calls) != 2 || f.calls[0] != "INFO" || f.calls[1] != "DBSIZE" {
		t.Fatalf("calls = %v, want [INFO DBSIZE]", f.calls)
	}
}

// TestRedisSourceDescribeNonStringInfo 验证 INFO 返回非 string 时报错（fail-closed）。
func TestRedisSourceDescribeNonStringInfo(t *testing.T) {
	f := &fakeDoer{infoReply: int64(42), dbsize: int64(1)}
	s := NewRedisSource("redis-main", f)

	if _, err := s.Describe(context.Background()); err == nil {
		t.Fatal("Describe() error = nil, want non-nil for non-string INFO")
	}
}

// TestRedisSourceDescribeMissingVersion 验证 INFO 缺少 redis_version 时版本为空串。
func TestRedisSourceDescribeMissingVersion(t *testing.T) {
	f := &fakeDoer{infoReply: "# Server\r\nredis_git_sha1:00000000\r\n", dbsize: int64(0)}
	s := NewRedisSource("redis-main", f)

	d, err := s.Describe(context.Background())
	if err != nil {
		t.Fatalf("Describe() error = %v, want nil", err)
	}
	if d["redis_version"] != "" {
		t.Fatalf("redis_version = %v, want empty string", d["redis_version"])
	}
}

// TestRedisSourceDescribeDBSizeError 验证 DBSIZE 失败时 Describe 报错。
func TestRedisSourceDescribeDBSizeError(t *testing.T) {
	f := &fakeDoer{infoReply: sampleInfoServer, dbsizeErr: errors.New("dbsize failed")}
	s := NewRedisSource("redis-main", f)

	if _, err := s.Describe(context.Background()); err == nil {
		t.Fatal("Describe() error = nil, want non-nil on DBSIZE failure")
	}
}
