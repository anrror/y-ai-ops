package alert

import "context"

// IngestService 上游接入（方案 7.2.4）。
type IngestService interface {
	// IngestAlert 接收告警，5s 内 Ack。
	IngestAlert(ctx context.Context, req AlertmanagerWebhook) (Ack, error)
	// ResolveAlert firing -> resolved。
	ResolveAlert(ctx context.Context, req ResolveReq) (Ack, error)
}

// EnrichmentService 分析（方案 7.2.4）。
type EnrichmentService interface {
	// Enrich 规则前置 + LLM 分析。
	Enrich(ctx context.Context, req EnrichReq) (Enrichment, error)
}

// DispatchService 投递（方案 7.2.4）。
type DispatchService interface {
	// Dispatch outbox 消费 + IM 投递。
	Dispatch(ctx context.Context, req DispatchReq) (DispatchResult, error)
	// Feedback 👍👎 反馈（一次性，不回写知识库）。
	Feedback(ctx context.Context, req FeedbackReq) (Ack, error)
}

type AlertmanagerWebhook struct {
	SourceFingerprint string
	SourceSystem      string
	Status            string
	Severity          string
	Labels            map[string]any
}

type ResolveReq struct {
	SourceFingerprint string
}

type Ack struct {
	OK bool
}

type EnrichReq struct {
	SourceFingerprint string
}

type DispatchReq struct {
	DispatchID string
}

type DispatchResult struct {
	Status     string
	RetryCount int
}

type FeedbackReq struct {
	SourceFingerprint string
	Useful            bool // 👍 true / 👎 false
}
