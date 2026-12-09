package redisclient

import (
	"bufio"
	"reflect"
	"strings"
	"testing"
)

// deepEqual 供本包各测试文件复用的 reflect.DeepEqual 简写。
func deepEqual(a, b any) bool {
	return reflect.DeepEqual(a, b)
}

// decodeString 把一段真实 RESP 帧字符串解析为 Go 值，方便逐帧断言解码结果。
func decodeString(t *testing.T, frame string) (any, error) {
	t.Helper()
	return readReply(bufio.NewReader(strings.NewReader(frame)))
}

func TestEncodeCommand(t *testing.T) {
	cases := []struct {
		name string
		cmd  string
		args []string
		want string
	}{
		{"get", "GET", []string{"k"}, "*2\r\n$3\r\nGET\r\n$1\r\nk\r\n"},
		{"mget multi arg", "MGET", []string{"a", "b", "c"}, "*4\r\n$4\r\nMGET\r\n$1\r\na\r\n$1\r\nb\r\n$1\r\nc\r\n"},
		{"no args", "PING", nil, "*1\r\n$4\r\nPING\r\n"},
		{"empty arg", "GET", []string{""}, "*2\r\n$3\r\nGET\r\n$0\r\n\r\n"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := string(encodeCommand(tc.cmd, tc.args...))
			if got != tc.want {
				t.Fatalf("encodeCommand(%q, %v) = %q, want %q", tc.cmd, tc.args, got, tc.want)
			}
		})
	}
}

func TestDecodeReply(t *testing.T) {
	cases := []struct {
		name    string
		frame   string
		want    any
		wantErr string
	}{
		{"simple string", "+OK\r\n", "OK", ""},
		{"error", "-ERR wrong type\r\n", nil, "ERR wrong type"},
		{"integer", ":123\r\n", int64(123), ""},
		{"negative integer", ":-42\r\n", int64(-42), ""},
		{"bulk", "$5\r\nhello\r\n", "hello", ""},
		{"empty bulk", "$0\r\n\r\n", "", ""},
		{"nil bulk", "$-1\r\n", nil, ""},
		{"array", "*2\r\n$3\r\nfoo\r\n:42\r\n", []any{"foo", int64(42)}, ""},
		{"empty array", "*0\r\n", []any{}, ""},
		{"nil array", "*-1\r\n", nil, ""},
		{"nested array", "*2\r\n*1\r\n:1\r\n$2\r\nok\r\n", []any{[]any{int64(1)}, "ok"}, ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := decodeString(t, tc.frame)
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil (value %#v)", tc.wantErr, got)
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %q, want contains %q", err.Error(), tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !deepEqual(got, tc.want) {
				t.Fatalf("decoded = %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestDecodePipelinedFrames(t *testing.T) {
	// 粘包/流水线：一个 bufio.Reader 里连续多帧，逐帧读出仍能正确切分。
	r := bufio.NewReader(strings.NewReader("+OK\r\n$5\r\nhello\r\n:7\r\n"))

	v1, err := readReply(r)
	if err != nil || v1 != "OK" {
		t.Fatalf("frame 1 = %#v, err %v; want OK", v1, err)
	}
	v2, err := readReply(r)
	if err != nil || v2 != "hello" {
		t.Fatalf("frame 2 = %#v, err %v; want hello", v2, err)
	}
	v3, err := readReply(r)
	if err != nil || v3 != int64(7) {
		t.Fatalf("frame 3 = %#v, err %v; want 7", v3, err)
	}
}

func TestDecodeBulkMissingCRLF(t *testing.T) {
	// 声明了 $5 却只给了 4 字节内容且无 CRLF：必须报错而不是截断/挂起。
	_, err := readReply(bufio.NewReader(strings.NewReader("$5\r\nhell")))
	if err == nil {
		t.Fatal("expected error for truncated bulk string, got nil")
	}
}
