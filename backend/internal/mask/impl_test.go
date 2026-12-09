package mask

import (
	"context"
	"strings"
	"testing"
)

// TestMaskString_Builtin 验证内置默认正则对各类敏感串的掩码。
// 断言：结果含 [MASKED]，且不含明文片段。
func TestMaskString_Builtin(t *testing.T) {
	cases := []struct {
		name   string
		input  string
		secret string // 结果中不得出现的明文
	}{
		{"api token", "token=sk-abcdefghijklmnopqrstuvwxyz", "sk-abcdefghijklmnopqrstuvwxyz"},
		{"bearer token", "Authorization: Bearer abcdefghijklmnopqrstuvwxyz123456", "abcdefghijklmnopqrstuvwxyz123456"},
		{"password", "password=supersecret123", "supersecret123"},
		{"phone", "13800138000", "13800138000"},
		{"id card", "11010519491231002X", "11010519491231002X"},
		{"email", "user@example.com", "user@example.com"},
		{"ipv4", "192.168.1.100", "192.168.1.100"},
		{"embedded phone", "call 13800138000 now", "13800138000"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := MaskString(tc.input, MaskRule{})
			if !strings.Contains(got, "[MASKED]") {
				t.Fatalf("MaskString(%q) = %q, want to contain [MASKED]", tc.input, got)
			}
			if strings.Contains(got, tc.secret) {
				t.Fatalf("MaskString(%q) = %q, must not contain plaintext %q", tc.input, got, tc.secret)
			}
		})
	}
}

// TestMaskString_NoMatch 验证无命中/空串原样返回。
func TestMaskString_NoMatch(t *testing.T) {
	cases := []struct {
		name  string
		input string
	}{
		{"plain text", "hello world"},
		{"empty", ""},
		{"short number", "123"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := MaskString(tc.input, MaskRule{}); got != tc.input {
				t.Fatalf("MaskString(%q) = %q, want unchanged", tc.input, got)
			}
		})
	}
}

// TestMask_Recursive 验证 map/slice 递归脱敏与非字符串透传。
func TestMask_Recursive(t *testing.T) {
	m := New()
	in := map[string]any{
		"user": map[string]any{
			"phone":  "13800138000",
			"emails": []any{"a@example.com", "b@example.com"},
		},
		"meta": []any{
			map[string]any{"token": "sk-abcdefghijklmnopqrstuvwxyz"},
			42,
		},
		"count": 42,
		"flag":  true,
		"nil":   nil,
	}
	got, err := m.Mask(context.Background(), in, MaskRule{})
	if err != nil {
		t.Fatalf("Mask() error = %v", err)
	}

	user := got["user"].(map[string]any)
	if user["phone"] != "[MASKED]" {
		t.Errorf("nested phone = %v, want [MASKED]", user["phone"])
	}
	emails := user["emails"].([]any)
	for i, e := range emails {
		if e != "[MASKED]" {
			t.Errorf("nested email[%d] = %v, want [MASKED]", i, e)
		}
	}
	meta := got["meta"].([]any)
	if meta[0].(map[string]any)["token"] != "[MASKED]" {
		t.Errorf("nested token = %v, want [MASKED]", meta[0].(map[string]any)["token"])
	}

	if got["count"] != 42 {
		t.Errorf("count = %v, want 42", got["count"])
	}
	if got["flag"] != true {
		t.Errorf("flag = %v, want true", got["flag"])
	}
	if got["nil"] != nil {
		t.Errorf("nil = %v, want nil", got["nil"])
	}
	if meta[1] != 42 {
		t.Errorf("meta[1] = %v, want 42", meta[1])
	}
}

// TestMask_FailSafe 验证空 rule / 空 Level 仍应用内置默认正则（最高脱敏）。
func TestMask_FailSafe(t *testing.T) {
	m := New()

	got, err := m.Mask(context.Background(), map[string]any{"phone": "13800138000"}, MaskRule{})
	if err != nil {
		t.Fatalf("Mask() error = %v", err)
	}
	if got["phone"] != "[MASKED]" {
		t.Fatalf("fail-safe: empty rule phone = %v, want [MASKED]", got["phone"])
	}

	got, err = m.Mask(context.Background(), map[string]any{"email": "x@y.com"}, MaskRule{Level: ""})
	if err != nil {
		t.Fatalf("Mask() error = %v", err)
	}
	if got["email"] != "[MASKED]" {
		t.Fatalf("fail-safe: empty level email = %v, want [MASKED]", got["email"])
	}
}

// TestMask_CustomPatternUnion 验证自定义规则生效且内置规则并集恒生效。
func TestMask_CustomPatternUnion(t *testing.T) {
	m := New()
	rule := MaskRule{
		Level:    LevelP3,
		Patterns: []string{`CUSTOM-[0-9]{6}`},
	}

	got, err := m.Mask(context.Background(), map[string]any{"code": "CUSTOM-123456"}, rule)
	if err != nil {
		t.Fatalf("Mask() error = %v", err)
	}
	if got["code"] != "[MASKED]" {
		t.Fatalf("custom pattern code = %v, want [MASKED]", got["code"])
	}

	got, err = m.Mask(context.Background(), map[string]any{"both": "CUSTOM-123456 13800138000"}, rule)
	if err != nil {
		t.Fatalf("Mask() error = %v", err)
	}
	both := got["both"].(string)
	if !strings.Contains(both, "[MASKED]") {
		t.Fatalf("union both = %q, want to contain [MASKED]", both)
	}
	if strings.Contains(both, "13800138000") {
		t.Fatalf("union both = %q, must not contain phone plaintext", both)
	}
	if strings.Contains(both, "CUSTOM-123456") {
		t.Fatalf("union both = %q, must not contain custom plaintext", both)
	}
}

// TestMask_InvalidPatternError 验证非法自定义规则返回错误而非吞掉。
func TestMask_InvalidPatternError(t *testing.T) {
	m := New()
	_, err := m.Mask(context.Background(), map[string]any{"a": "b"}, MaskRule{Patterns: []string{"("}})
	if err == nil {
		t.Fatal("Mask() with invalid pattern = nil error, want error")
	}
}
