package collector

import (
	"context"
	"sync"
	"time"
)

// Store 定义归一化落库契约：Ingest 幂等去重落库，UpdateFreshness 记录各源
// last-successful-collect 时刻（取 max）。
type Store interface {
	// Ingest 落库（幂等去重）。返回 stored=true 表示首次写入，false 表示命中去重键。
	Ingest(ctx context.Context, rec NormalizedRecord) (stored bool, err error)
	// UpdateFreshness 记录 sourceType 的 last-successful-collect 时刻。
	UpdateFreshness(ctx context.Context, sourceType string, t time.Time) error
}

// MemoryStore 是 Store 的内存实现，线程安全。
type MemoryStore struct {
	mu        sync.Mutex
	records   []NormalizedRecord
	keys      map[string]struct{}
	freshness map[string]time.Time
}

// NewMemoryStore 构造空的线程安全内存存储。
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		keys:      make(map[string]struct{}),
		freshness: make(map[string]time.Time),
	}
}

// Ingest 落库：log/metric/trace 按 (fingerprint, asset_id) 去重，
// 其余源按 asset_id 去重（方案 8.1.5）。
func (s *MemoryStore) Ingest(_ context.Context, rec NormalizedRecord) (bool, error) {
	key := dedupKey(rec)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.keys[key]; ok {
		return false, nil
	}
	s.keys[key] = struct{}{}
	s.records = append(s.records, rec)
	return true, nil
}

// UpdateFreshness 记录 last-successful-collect（取 max）。
func (s *MemoryStore) UpdateFreshness(_ context.Context, sourceType string, t time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cur, ok := s.freshness[sourceType]; !ok || t.After(cur) {
		s.freshness[sourceType] = t
	}
	return nil
}

// dedupKey 计算去重键。
func dedupKey(rec NormalizedRecord) string {
	switch rec.SourceType {
	case SourceLog, SourceMetric, SourceTrace:
		return rec.Fingerprint + "\x00" + rec.AssetID
	default:
		return rec.AssetID
	}
}

// Records 返回已落库记录的副本（测试/查询辅助，不属于 Store 契约）。
func (s *MemoryStore) Records(_ context.Context) []NormalizedRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]NormalizedRecord, len(s.records))
	copy(out, s.records)
	return out
}

// Freshness 返回某源的 last-successful-collect 时刻（测试/查询辅助）。
func (s *MemoryStore) Freshness(_ context.Context, sourceType string) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.freshness[sourceType]
}
