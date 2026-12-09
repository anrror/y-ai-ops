package collector

import (
	"context"
	"time"
)

// Service 定义采集归一化契约（方案 8.1.5）。
// 采集面（异步，不经 MCP）与查询面（同步，经 MCP）物理分离。
type Service interface {
	// Ingest 归一化写入（幂等，按 fingerprint+asset_id 去重）。
	Ingest(ctx context.Context, rec NormalizedRecord) (Ack, error)
	// UpdateFreshness 各源 last-successful-collect 上报。
	UpdateFreshness(ctx context.Context, req FreshnessReq) (Ack, error)
}

type FreshnessReq struct {
	SourceType            string
	LastSuccessfulCollect time.Time
}

type Ack struct {
	OK bool
}
