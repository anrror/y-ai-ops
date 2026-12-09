package alert

import "strings"

// 信息分级（方案 7.2.3 P0–P3）。
const (
	LevelP0 = "P0" // 摘要
	LevelP1 = "P1" // 结构化结论
	LevelP2 = "P2" // 数据原文
	LevelP3 = "P3" // 高敏感
)

// ClassifyField 按 key 判定字段分级。
func ClassifyField(key string, value any) string {
	k := strings.ToLower(key)
	switch {
	case hasAny(k, "password", "token", "secret", "api_key", "credential"):
		return LevelP3
	case hasAny(k, "config", "sql", "code", "source", "config_value"):
		return LevelP2
	case hasAny(k, "root_cause", "evidence", "conclusion", "confidence"):
		return LevelP1
	default:
		return LevelP0
	}
}

// CanBroadcast P0/P1 可群广播，P2/P3 仅私聊。
func CanBroadcast(level string) bool {
	return level == LevelP0 || level == LevelP1
}

// SplitBySensitivity 把富化结论按信息分级拆成两路：
// broadcast 只含 P0/P1（可群广播），private 只含 P2/P3（仅私聊）。
// 这是方案 7.2.3「P2/P3 不可群广播」的可执行强制点。
func SplitBySensitivity(conclusion map[string]any) (broadcast, private map[string]any) {
	broadcast = make(map[string]any)
	private = make(map[string]any)
	for k, v := range conclusion {
		splitBySensitivityValue(k, v, broadcast, private)
	}
	return broadcast, private
}

// splitBySensitivityValue 单字段拆分：P2/P3 整段进 private；P0/P1 进 broadcast，
// 但嵌套 map 内仍可能有敏感字段，递归剥离。
func splitBySensitivityValue(key string, v any, broadcast, private map[string]any) {
	switch ClassifyField(key, v) {
	case LevelP2, LevelP3:
		private[key] = v
	default:
		if nested, ok := v.(map[string]any); ok {
			b := make(map[string]any)
			p := make(map[string]any)
			for nk, nv := range nested {
				splitBySensitivityValue(nk, nv, b, p)
			}
			broadcast[key] = b
			if len(p) > 0 {
				private[key] = p
			}
			return
		}
		broadcast[key] = v
	}
}

// RenderCard 富化卡渲染：把 Enrichment.Conclusion 拆成群广播与仅私聊两路。
func RenderCard(e Enrichment) (broadcast, private map[string]any) {
	return SplitBySensitivity(e.Conclusion)
}

func hasAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}
