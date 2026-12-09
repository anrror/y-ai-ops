package datasource

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// Doer 是 Redis 数据源依赖的最小命令执行接口。
// *redisclient.Client 满足它（见 redis_test.go 的编译期断言）。
type Doer interface {
	Auth(ctx context.Context, password string) error
	Do(ctx context.Context, cmd string, args ...string) (any, error)
}

// redisSource 是基于 Doer 的 Redis 只读数据源。
type redisSource struct {
	name string
	doer Doer
}

// NewRedisSource 构造 Redis 数据源（接受已建立的 Doer 连接，便于测试注入）。
func NewRedisSource(name string, doer Doer) Source {
	return &redisSource{name: name, doer: doer}
}

func (s *redisSource) Name() string { return s.name }
func (s *redisSource) Type() Type   { return TypeRedis }

// Ping 用 PING 命令探测连通性。
func (s *redisSource) Ping(ctx context.Context) error {
	_, err := s.doer.Do(ctx, "PING")
	return err
}

// Describe 解析 INFO server 的 redis_version + DBSIZE，
// 映射为 {"redis_version": "...", "dbsize": N}。
func (s *redisSource) Describe(ctx context.Context) (map[string]any, error) {
	infoVal, err := s.doer.Do(ctx, "INFO", "server")
	if err != nil {
		return nil, err
	}
	info, ok := infoVal.(string)
	if !ok {
		return nil, fmt.Errorf("datasource: redis INFO server returned %T, want string", infoVal)
	}

	szVal, err := s.doer.Do(ctx, "DBSIZE")
	if err != nil {
		return nil, err
	}
	var dbsize int64
	switch v := szVal.(type) {
	case int64:
		dbsize = v
	case string:
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("datasource: redis DBSIZE invalid integer %q: %w", v, err)
		}
		dbsize = n
	default:
		return nil, fmt.Errorf("datasource: redis DBSIZE returned %T, want int64 or string", szVal)
	}

	return map[string]any{
		"redis_version": parseRedisVersion(info),
		"dbsize":        dbsize,
	}, nil
}

// parseRedisVersion 从 INFO server 文本中提取 redis_version 行（缺省返回空串）。
func parseRedisVersion(info string) string {
	for _, line := range strings.Split(info, "\n") {
		line = strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(line, "redis_version:"); ok {
			return strings.TrimSpace(rest)
		}
	}
	return ""
}
