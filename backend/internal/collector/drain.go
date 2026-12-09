package collector

import "regexp"

// 日志模板挖掘（drain3 风格，方案 8.1.3）：
//
//	原始日志行 → Drain → 模板「connected to <*>」，用于降噪/模式发现。
//
// 与错误指纹（见 fingerprint.go）严格分离：drain3 不做堆栈异常分组。
var (
	reUUID   = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)
	reIP     = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	reQuoted = regexp.MustCompile(`"[^"]*"|'[^']*'`)
	reBrace  = regexp.MustCompile(`\{[^{}]*\}`)
	reNumber = regexp.MustCompile(`\b\d+(?:\.\d+)?\b`)
)

// DrainTemplate 把数字/IP/UUID/引号内内容/大括号内变量替换为 <*>，
// 保留单词与结构；不同实参的同类日志行得到相同模板。
func DrainTemplate(line string) string {
	out := reUUID.ReplaceAllString(line, "<*>")
	out = reIP.ReplaceAllString(out, "<*>")
	out = reQuoted.ReplaceAllString(out, "<*>")
	out = reBrace.ReplaceAllString(out, "<*>")
	out = reNumber.ReplaceAllString(out, "<*>")
	return out
}
