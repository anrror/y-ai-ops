package mask

import (
	"context"
	"fmt"
	"regexp"
)

// builtinPatterns 内置默认脱敏正则（方案 8.1.4 采集端统一脱敏，安全底线一）。
// Go 使用 RE2（无 lookaround），以下均为保守、可编译的模式，覆盖：
// API 密钥/token、密码、手机号、身份证、邮箱、IPv4。
var builtinPatterns = []string{
	// 密钥 / token：常见关键字 + 足够长度的密钥体，整段掩码防部分明文。
	`(?i)\b(?:api[_-]?key|access[_-]?token|auth[_-]?token|secret[_-]?key|token)\b["'\s:=]+[A-Za-z0-9_\-./+]{16,}`,
	`sk-[A-Za-z0-9]{16,}`,
	`AKIA[0-9A-Z]{16}`,
	`(?i)\bBearer\s+[A-Za-z0-9._-]{16,}`,
	// 密码：password 关键字后跟非空值。
	`(?i)\bpassword\b["'\s:=]+[^\s"']{6,}`,
	// 手机号：11 位，1 开头，第二位 3-9。
	`\b1[3-9][0-9]{9}\b`,
	// 身份证：18 位，末位可为 X/x。
	`\b[0-9]{17}[0-9Xx]\b`,
	// 邮箱。
	`\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}\b`,
	// IPv4：四段 0-255。
	`\b(?:25[0-5]|2[0-4][0-9]|1[0-9]{2}|[1-9]?[0-9])(?:\.(?:25[0-5]|2[0-4][0-9]|1[0-9]{2}|[1-9]?[0-9])){3}\b`,
}

// builtinRegexps 包级预编译，New 与 MaskString 共用同一份，避免重复编译。
var builtinRegexps = mustCompile(builtinPatterns)

// mustCompile 编译一组正则；用于编译期已知合法的内置模式。
func mustCompile(patterns []string) []*regexp.Regexp {
	out := make([]*regexp.Regexp, 0, len(patterns))
	for _, p := range patterns {
		out = append(out, regexp.MustCompile(p))
	}
	return out
}

// compile 编译一组正则，任一失败即返回错误（不吞错误）。
func compile(patterns []string) ([]*regexp.Regexp, error) {
	out := make([]*regexp.Regexp, 0, len(patterns))
	for _, p := range patterns {
		re, err := regexp.Compile(p)
		if err != nil {
			return nil, err
		}
		out = append(out, re)
	}
	return out, nil
}

// Impl 是 Masker 的真实实现。
type Impl struct {
	builtin []*regexp.Regexp
}

// New 构造脱敏器，预装内置默认脱敏正则。
func New() *Impl {
	return &Impl{builtin: builtinRegexps}
}

var _ Masker = (*Impl)(nil)

// Mask 依据规则对 in 递归脱敏，返回脱敏后的副本。
// 内置正则恒生效（防明文直出）；rule.Patterns 为附加规则的并集。
// 空 rule（无 Patterns / 无 Level）时即只应用内置默认正则，达成最高脱敏的 fail-safe。
func (m *Impl) Mask(ctx context.Context, in map[string]any, rule MaskRule) (map[string]any, error) {
	extra, err := compile(rule.Patterns)
	if err != nil {
		return nil, fmt.Errorf("mask: compile rule patterns: %w", err)
	}
	res := make([]*regexp.Regexp, 0, len(m.builtin)+len(extra))
	res = append(res, m.builtin...)
	res = append(res, extra...)

	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = maskValue(v, res)
	}
	return out, nil
}

// MaskString 对单个字符串脱敏；纯函数，便于单独测试。
// 内置正则恒生效，rule.Patterns 为附加规则的并集。
func MaskString(s string, rule MaskRule) string {
	if s == "" {
		return s
	}
	res := make([]*regexp.Regexp, 0, len(builtinRegexps)+len(rule.Patterns))
	res = append(res, builtinRegexps...)
	res = append(res, mustCompile(rule.Patterns)...)
	return applyPatterns(s, res)
}

// maskValue 递归遍历值：string 脱敏，map/slice 递归，其余原样透传。
func maskValue(v any, res []*regexp.Regexp) any {
	switch val := v.(type) {
	case string:
		return applyPatterns(val, res)
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, vv := range val {
			out[k] = maskValue(vv, res)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, vv := range val {
			out[i] = maskValue(vv, res)
		}
		return out
	default:
		return v
	}
}

// applyPatterns 依次用所有正则替换命中子串为掩码占位符。
func applyPatterns(s string, res []*regexp.Regexp) string {
	for _, re := range res {
		s = re.ReplaceAllString(s, "[MASKED]")
	}
	return s
}
