package redisclient

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"
)

// readOnlyCommands 是允许执行的只读命令白名单（方案 2.1.1）。
// 唯一的连接级例外是 AUTH：仅用于认证，不改变数据。
var readOnlyCommands = map[string]struct{}{
	"PING":          {},
	"ECHO":          {},
	"GET":           {},
	"MGET":          {},
	"HGET":          {},
	"HGETALL":       {},
	"HEXISTS":       {},
	"HLEN":          {},
	"HKEYS":         {},
	"HVALS":         {},
	"LRANGE":        {},
	"LLEN":          {},
	"SMEMBERS":      {},
	"SCARD":         {},
	"SISMEMBER":     {},
	"ZRANGE":        {},
	"ZRANGEBYSCORE": {},
	"ZCARD":         {},
	"ZSCORE":        {},
	"TYPE":          {},
	"EXISTS":        {},
	"TTL":           {},
	"PTTL":          {},
	"STRLEN":        {},
	"SCAN":          {},
	"INFO":          {},
	"DBSIZE":        {},
	"AUTH":          {},
}

// normalizeCommand 将命令名统一为去空白的大写形式，供白名单匹配与线上编码。
func normalizeCommand(cmd string) string {
	return strings.ToUpper(strings.TrimSpace(cmd))
}

// allowed 判断 cmd（大小写不敏感、去空白）是否在只读白名单内。
// 写命令（SET/DEL/FLUSHALL/EVAL/CONFIG/...）一律返回 false。
func allowed(cmd string) bool {
	_, ok := readOnlyCommands[normalizeCommand(cmd)]
	return ok
}

// Client 是 Redis RESP 只读客户端。
type Client struct {
	addr        string
	conn        net.Conn
	r           *bufio.Reader
	readTimeout time.Duration
}

// Dial 建立到 addr 的 TCP 连接并返回客户端。
func Dial(ctx context.Context, addr string) (*Client, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("redisclient: dial %s: %w", addr, err)
	}
	return &Client{
		addr: addr,
		conn: conn,
		r:    bufio.NewReader(conn),
	}, nil
}

// Do 执行一条命令：先做白名单校验（不在白名单 → 直接返回错误、绝不发送），
// 再编码 → 写入连接 → 读取并解码响应。
func (c *Client) Do(ctx context.Context, cmd string, args ...string) (any, error) {
	norm := normalizeCommand(cmd)
	if !allowed(norm) {
		return nil, fmt.Errorf("redisclient: command %q is not in the read-only whitelist; blocked before send", cmd)
	}
	return c.do(ctx, norm, args...)
}

// Auth 使用密码认证连接。AUTH 是唯一连接级允许命令，不改变数据。
func (c *Client) Auth(ctx context.Context, password string) error {
	_, err := c.do(ctx, "AUTH", password)
	return err
}

// do 编码并发送命令，读取并解码一帧响应。假设命令已通过白名单校验。
func (c *Client) do(ctx context.Context, cmd string, args ...string) (any, error) {
	if c.conn == nil {
		return nil, errors.New("redisclient: not connected")
	}

	var deadline time.Time
	if dl, ok := ctx.Deadline(); ok {
		deadline = dl
	} else if c.readTimeout > 0 {
		deadline = time.Now().Add(c.readTimeout)
	}
	if err := c.conn.SetDeadline(deadline); err != nil {
		return nil, fmt.Errorf("redisclient: set deadline: %w", err)
	}

	if _, err := c.conn.Write(encodeCommand(cmd, args...)); err != nil {
		return nil, fmt.Errorf("redisclient: write: %w", err)
	}
	return readReply(c.r)
}

// Close 关闭底层连接。
func (c *Client) Close() error {
	if c.conn == nil {
		return nil
	}
	return c.conn.Close()
}
