// Package health 定义降级状态机契约（方案 8.3）。
package health

import "time"

// 依赖健康状态（方案 8.3.1 health_state）。
const (
	StateHealthy  = "healthy"
	StateDegraded = "degraded"
	StateDown     = "down"
)

// 平台整体降级级别（方案 8.3.1 degraded_level）。
const (
	DegradedNormal  = "normal"  // 所有关键依赖 healthy
	DegradedPartial = "partial" // 非关键依赖 down（代码/文档等离线源）
	DegradedSevere  = "severe"  // 关键依赖 down（实时源 / Vault / Catalog / 审计）
)

// 关键/非关键依赖划分（方案 8.3.1）。
var (
	CriticalDependencies    = []string{"k8s", "vault", "catalog", "audit"}
	NonCriticalDependencies = []string{"code", "docs", "history"}
)

// Transition 依据探针结果迁移依赖健康态（方案 8.3.2）：
//
//	失败：healthy → degraded → down
//	恢复：down → degraded → healthy（degraded → healthy）
func Transition(current string, ok bool) string {
	if ok {
		switch current {
		case StateDown:
			return StateDegraded
		default:
			return StateHealthy
		}
	}
	switch current {
	case StateHealthy:
		return StateDegraded
	default:
		return StateDown
	}
}

// DependencyState 单依赖健康态。
type DependencyState struct {
	Dependency            string
	HealthState           string
	LastSuccessfulCollect time.Time
}

// PlatformState 平台整体状态。
type PlatformState struct {
	DegradedLevel string // normal | partial | severe
	Dependencies  []DependencyState
}

// DegradationContext 回答渲染时注入的降级标注。
type DegradationContext struct {
	DegradedLevel      string
	Freshness          time.Duration // now - last_successful_collect
	Banner             string        // "平台降级态，仅供参考"
	ForceLowConfidence bool          // severe 时置信度强制 ≤ 低
}
