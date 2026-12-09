// Package alert 定义告警富化流水线契约（方案 7.2）。
package alert

import "time"

// 告警状态（方案 7.2.1 alert.status）。
const (
	StatusFiring   = "firing"
	StatusResolved = "resolved"
)

// 投递状态（方案 7.2.1 alert_dispatch.status）。
const (
	DispatchPending    = "pending"
	DispatchSent       = "sent"
	DispatchFailed     = "failed"
	DispatchSuppressed = "suppressed"
)

// 降级级别（方案 7.2.1 alert_enrichment.degraded_level）。
const (
	DegradedNormal  = "normal"
	DegradedPartial = "partial"
	DegradedSevere  = "severe"
)

// Alert 上游告警的投影，权威告警身份 = 上游 fingerprint。
type Alert struct {
	SourceFingerprint string
	SourceSystem      string // alertmanager | kubesphere
	Status            string // firing | resolved
	Severity          string
	ServiceID         *string // 经 7.1 对齐后关联；未对齐为 NULL，不参与跨域
	Labels            map[string]any
	FirstSeenAt       time.Time
	LastChangeAt      time.Time
}

// Enrichment 富化结论（append-only）。
type Enrichment struct {
	ID                string         `json:"id"`
	SourceFingerprint string         `json:"source_fingerprint"`
	Conclusion        map[string]any `json:"conclusion"`     // 根因 + 置信度 + 证据清单 + 反证
	Provenance        map[string]any `json:"provenance"`     // PromQL 原文 + 脱敏快照 + 数据窗口 + freshness
	DegradedLevel     string         `json:"degraded_level"` // normal | partial | severe
	CreatedAt         time.Time      `json:"created_at"`
}

// Dispatch 持久化 outbox 条目，与富化结论同事务原子写入。
type Dispatch struct {
	ID                string
	SourceFingerprint string
	WindowStart       time.Time // 对齐到固定时间桶（整点分钟）
	Status            string    // pending | sent | failed | suppressed
	ConclusionID      *string
	SeverityLevel     int
	DeliveredAt       *time.Time
	RetryCount        int
}

// OutboxKey 是 alert_dispatch 的幂等键：UNIQUE(source_fingerprint, window_start)。
type OutboxKey struct {
	SourceFingerprint string
	WindowStart       time.Time
}
