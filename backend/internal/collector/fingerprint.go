package collector

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
)

// 错误指纹（Sentry 风格，方案 8.1.3）：
//
//	堆栈 → 系统帧剥离 → 递归检测（相邻重复帧折叠）→ 关键帧签名 → fingerprint。
//
// 与日志模板挖掘（drain3，见 drain.go）严格分离；不全局剥离行号
// （行号是区分同函数两处 bug 的关键）。
//
// 帧格式约定：单行「函数名 文件:行号 [噪音]」，例如
// `main.handleError /app/service.go:123`。
var fileLineRe = regexp.MustCompile(`([^\s()]+\.go):(\d+)`)

// systemFrameMarkers 命中的帧视为系统帧（运行时/测试/框架），不参与签名。
var systemFrameMarkers = []string{
	"runtime.",
	"/usr/local/go/",
	"testing.",
	"vendor/",
	"goroutine",
	"net/http.(*conn).serve",
}

// FingerprintError 由堆栈帧序列计算错误指纹。
// 同一根因（不同线程 id / 相同应用堆栈）得到相同 fingerprint；
// 同函数不同行号得到不同 fingerprint（行号保留）。
func FingerprintError(stack []string) string {
	frames := stripSystemFrames(stack)
	frames = collapseAdjacent(frames)
	frames = collapseRecursion(frames)

	var sig string
	switch {
	case len(frames) > 0:
		n := len(frames)
		if n > 3 {
			n = 3
		}
		parts := make([]string, 0, n)
		for _, f := range frames[:n] {
			parts = append(parts, frameSignature(f))
		}
		sig = strings.Join(parts, "|")
	case len(stack) > 0:
		// 无有效应用帧：用首帧原文哈希兜底。
		sig = stack[0]
	}

	sum := sha256.Sum256([]byte(sig))
	return hex.EncodeToString(sum[:8])
}

// stripSystemFrames 剔除系统帧。
func stripSystemFrames(stack []string) []string {
	out := make([]string, 0, len(stack))
	for _, f := range stack {
		if isSystemFrame(f) {
			continue
		}
		out = append(out, f)
	}
	return out
}

func isSystemFrame(frame string) bool {
	for _, m := range systemFrameMarkers {
		if strings.Contains(frame, m) {
			return true
		}
	}
	return false
}

// collapseAdjacent 将相邻重复帧序列折叠为一次（递归检测）。
func collapseAdjacent(frames []string) []string {
	out := make([]string, 0, len(frames))
	for _, f := range frames {
		if len(out) > 0 && out[len(out)-1] == f {
			continue
		}
		out = append(out, f)
	}
	return out
}

// collapseRecursion 折叠非相邻递归展开（方案 8.1.3）：A→B→A→B→... 折叠为 A→B。
// 保守实现：仅当整段帧序列是某个前缀的整数次重复时折叠为单个周期；
// 相邻重复由 collapseAdjacent 先处理，此处只负责非相邻周期。帧按原文比较，
// 行号不同即视为不同帧，因此不同行号不会被误折叠。
func collapseRecursion(frames []string) []string {
	if len(frames) < 2 {
		return frames
	}
	for p := 1; p <= len(frames)/2; p++ {
		if len(frames)%p != 0 {
			continue
		}
		periodic := true
		for i := p; i < len(frames); i++ {
			if frames[i] != frames[i%p] {
				periodic = false
				break
			}
		}
		if periodic {
			return frames[:p]
		}
	}
	return frames
}

// frameSignature 取「函数名 + 文件 + 行号」（保留行号），丢弃偏移等噪音。
func frameSignature(frame string) string {
	frame = strings.TrimSpace(frame)
	loc := fileLineRe.FindStringSubmatch(frame)
	if loc == nil {
		return frame
	}
	idx := strings.Index(frame, loc[0])
	fn := strings.TrimSpace(frame[:idx])
	fn = strings.TrimSuffix(fn, "()")
	return fn + "|" + loc[1] + ":" + loc[2]
}
