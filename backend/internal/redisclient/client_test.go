package redisclient

import (
	"bufio"
	"context"
	"io"
	"net"
	"testing"
	"time"
)

func TestAllowed(t *testing.T) {
	cases := []struct {
		cmd  string
		want bool
	}{
		{"GET", true},
		{"get", true},     // 大小写不敏感
		{"  GET  ", true}, // 去空白
		{"mget", true},
		{"HGETALL", true},
		{"ZRANGEBYSCORE", true},
		{"AUTH", true}, // 唯一连接级允许命令
		{"SET", false},
		{"DEL", false},
		{"FLUSHALL", false},
		{"FLUSHDB", false},
		{"EVAL", false},
		{"EVALSHA", false},
		{"CONFIG", false},
		{"SLAVEOF", false},
		{"REPLICAOF", false},
		{"MIGRATE", false},
		{"RESTORE", false},
		{"BGREWRITEAOF", false},
		{"BGSAVE", false},
		{"SHUTDOWN", false},
		{"DEBUG", false},
		{"SCRIPT", false},
		{"KEYS", false}, // KEYS * 物理阻断
		{"", false},
	}

	for _, tc := range cases {
		if got := allowed(tc.cmd); got != tc.want {
			t.Errorf("allowed(%q) = %v, want %v", tc.cmd, got, tc.want)
		}
	}
}

// TestWriteCommandNotSent 验证白名单在发送前硬阻断：Do 返回错误时，
// 对端（fake server）没有收到任何字节。
func TestWriteCommandNotSent(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()

	c := &Client{conn: client, r: bufio.NewReader(client)}

	if _, err := c.Do(context.Background(), "SET", "k", "v"); err == nil {
		t.Fatal("expected error for non-whitelisted command SET")
	}

	server.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	buf := make([]byte, 16)
	n, _ := server.Read(buf)
	if n != 0 {
		t.Fatalf("server received %q; write command must be blocked before sending", buf[:n])
	}
}

func TestDoBlockedFLUSHALL(t *testing.T) {
	c := &Client{} // 无连接：阻断路径不应触碰 conn
	if _, err := c.Do(context.Background(), "FLUSHALL"); err == nil {
		t.Fatal("expected error for FLUSHALL")
	}
	if _, err := c.Do(context.Background(), "flushall"); err == nil {
		t.Fatal("expected error for lowercase flushall")
	}
}

func TestDoEndToEnd(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()

	c := &Client{conn: client, r: bufio.NewReader(client)}

	const expected = "*2\r\n$3\r\nGET\r\n$1\r\nk\r\n"

	go func() {
		buf := make([]byte, len(expected))
		if _, err := io.ReadFull(server, buf); err != nil {
			t.Errorf("server read command: %v", err)
			return
		}
		if string(buf) != expected {
			t.Errorf("server received %q, want %q", string(buf), expected)
		}
		if _, err := server.Write([]byte("$5\r\nhello\r\n")); err != nil {
			t.Errorf("server write response: %v", err)
		}
	}()

	got, err := c.Do(context.Background(), "GET", "k")
	if err != nil {
		t.Fatalf("Do(GET k) error: %v", err)
	}
	if got != "hello" {
		t.Fatalf("Do(GET k) = %#v, want \"hello\"", got)
	}
}

// TestDoCaseInsensitiveOnWire 小写 get 通过白名单后，编码到线上的命令名应为规范化后的 GET。
func TestDoCaseInsensitiveOnWire(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()

	c := &Client{conn: client, r: bufio.NewReader(client)}

	const expected = "*2\r\n$3\r\nGET\r\n$1\r\nk\r\n"

	go func() {
		buf := make([]byte, len(expected))
		if _, err := io.ReadFull(server, buf); err != nil {
			t.Errorf("server read: %v", err)
			return
		}
		if string(buf) != expected {
			t.Errorf("server received %q, want %q", string(buf), expected)
		}
		server.Write([]byte(":1\r\n"))
	}()

	got, err := c.Do(context.Background(), " get ", "k")
	if err != nil {
		t.Fatalf("Do error: %v", err)
	}
	if got != int64(1) {
		t.Fatalf("Do = %#v, want int64(1)", got)
	}
}

func TestAuth(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()

	c := &Client{conn: client, r: bufio.NewReader(client)}

	const expected = "*2\r\n$4\r\nAUTH\r\n$3\r\npwd\r\n"

	go func() {
		buf := make([]byte, len(expected))
		if _, err := io.ReadFull(server, buf); err != nil {
			t.Errorf("server read: %v", err)
			return
		}
		if string(buf) != expected {
			t.Errorf("server received %q, want %q", string(buf), expected)
		}
		server.Write([]byte("+OK\r\n"))
	}()

	if err := c.Auth(context.Background(), "pwd"); err != nil {
		t.Fatalf("Auth error: %v", err)
	}
}

// TestDialAndClose 用本地 TCP listener 验证真实连接建立与关闭。
func TestDialAndClose(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		// 读取 *1\r\n$4\r\nPING\r\n 后回 PONG，验证 Dial+Do 全链路。
		r := bufio.NewReader(conn)
		v, err := readReply(r)
		if err != nil {
			t.Errorf("server decode command: %v", err)
			return
		}
		if !deepEqual(v, []any{"PING"}) {
			t.Errorf("server got %#v, want [PING]", v)
		}
		conn.Write([]byte("+PONG\r\n"))
	}()

	c, err := Dial(context.Background(), ln.Addr().String())
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}

	got, err := c.Do(context.Background(), "PING")
	if err != nil {
		t.Fatalf("Do(PING): %v", err)
	}
	if got != "PONG" {
		t.Fatalf("Do(PING) = %#v, want PONG", got)
	}

	if err := c.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}
