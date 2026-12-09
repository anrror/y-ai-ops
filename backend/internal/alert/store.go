package alert

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"
)

// 服务级哨兵错误。
var (
	ErrEmptyFingerprint = errors.New("alert: empty source fingerprint")
	ErrNotFound         = errors.New("alert: not found")
	ErrConflict         = errors.New("alert: idempotency conflict")
)

// Feedback 是一次 👍/👎 埋点事件（不回写知识库）。
type Feedback struct {
	SourceFingerprint string
	Useful            bool
	At                time.Time
}

// Store 是告警流水线三表（alert / alert_dispatch / alert_enrichment）的读写契约。
type Store interface {
	PutAlert(ctx context.Context, a Alert) error
	GetAlert(ctx context.Context, fingerprint string) (Alert, bool)

	PutEnrichment(ctx context.Context, e Enrichment) error
	GetEnrichment(ctx context.Context, id string) (Enrichment, bool)
	ListEnrichments(ctx context.Context) []Enrichment

	PutDispatch(ctx context.Context, d Dispatch) error
	GetDispatch(ctx context.Context, id string) (Dispatch, bool)
	ListPendingDispatch(ctx context.Context) ([]Dispatch, error)
	UpdateDispatch(ctx context.Context, d Dispatch) error

	// ScheduleRetry 记录某 dispatch 的下次可投时间（指数退避重入队，方案 7.2.2）。
	ScheduleRetry(ctx context.Context, id string, nextRetry time.Time) error

	// CommitEnrichment 在单次加锁内原子写 enrichment + dispatch。
	CommitEnrichment(ctx context.Context, fingerprint string, enrichment Enrichment, dispatch Dispatch) error

	RecordFeedback(ctx context.Context, f Feedback) error
	ListFeedback(ctx context.Context) []Feedback

	// ListFiringUnenriched 返回 status=firing 且尚无富化结论的告警，
	// 供后台调度循环自动 Enrich（方案 7.2.5 时序的自治触发）。
	ListFiringUnenriched(ctx context.Context) ([]Alert, error)
}

// MemoryStore 是 Store 的内存实现，MVP 用。
type MemoryStore struct {
	mu sync.RWMutex

	alerts      map[string]Alert
	enrichments map[string]Enrichment
	dispatches  map[string]Dispatch
	// outboxKeys 维护 UNIQUE(source_fingerprint, window_start) 幂等键 -> dispatch id。
	outboxKeys map[OutboxKey]string
	// nextRetry 维护 pending 条目的下次可投时间（重试队列，方案 7.2.2）。
	nextRetry map[string]time.Time

	feedbacks []Feedback

	// Now 供 ListPendingDispatch 判定重试时间门控；默认 time.Now，测试可注入。
	Now func() time.Time
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		alerts:      make(map[string]Alert),
		enrichments: make(map[string]Enrichment),
		dispatches:  make(map[string]Dispatch),
		outboxKeys:  make(map[OutboxKey]string),
		nextRetry:   make(map[string]time.Time),
		Now:         time.Now,
	}
}

func (s *MemoryStore) now() time.Time {
	if s.Now == nil {
		return time.Now()
	}
	return s.Now()
}

func (s *MemoryStore) PutAlert(_ context.Context, a Alert) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.alerts[a.SourceFingerprint] = a
	return nil
}

func (s *MemoryStore) GetAlert(_ context.Context, fp string) (Alert, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	a, ok := s.alerts[fp]
	return a, ok
}

func (s *MemoryStore) PutEnrichment(_ context.Context, e Enrichment) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.enrichments[e.ID] = e
	return nil
}

func (s *MemoryStore) GetEnrichment(_ context.Context, id string) (Enrichment, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	e, ok := s.enrichments[id]
	return e, ok
}

// ListEnrichments 按 CreatedAt 升序返回全部富化结论的副本切片。
func (s *MemoryStore) ListEnrichments(_ context.Context) []Enrichment {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Enrichment, 0, len(s.enrichments))
	for _, e := range s.enrichments {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

func (s *MemoryStore) PutDispatch(_ context.Context, d Dispatch) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := OutboxKey{SourceFingerprint: d.SourceFingerprint, WindowStart: d.WindowStart}
	if existing, ok := s.outboxKeys[key]; ok && existing != d.ID {
		return ErrConflict
	}
	s.dispatches[d.ID] = d
	s.outboxKeys[key] = d.ID
	return nil
}

func (s *MemoryStore) GetDispatch(_ context.Context, id string) (Dispatch, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	d, ok := s.dispatches[id]
	return d, ok
}

// ListPendingDispatch 返回 status=pending 且已到重试时间的条目，
// 按 severity_level 降序、window_start 升序、id 升序。
func (s *MemoryStore) ListPendingDispatch(_ context.Context) ([]Dispatch, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := s.now()
	out := make([]Dispatch, 0, len(s.dispatches))
	for _, d := range s.dispatches {
		if d.Status != DispatchPending {
			continue
		}
		if nr, ok := s.nextRetry[d.ID]; ok && now.Before(nr) {
			continue // 未到重试时间，暂不可投。
		}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SeverityLevel != out[j].SeverityLevel {
			return out[i].SeverityLevel > out[j].SeverityLevel
		}
		if !out[i].WindowStart.Equal(out[j].WindowStart) {
			return out[i].WindowStart.Before(out[j].WindowStart)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (s *MemoryStore) UpdateDispatch(_ context.Context, d Dispatch) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.dispatches[d.ID]; !ok {
		return ErrNotFound
	}
	s.dispatches[d.ID] = d
	return nil
}

// ScheduleRetry 记录某 dispatch 的下次可投时间；仅对已存在条目生效。
func (s *MemoryStore) ScheduleRetry(_ context.Context, id string, nextRetry time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.dispatches[id]; !ok {
		return ErrNotFound
	}
	s.nextRetry[id] = nextRetry
	return nil
}

// CommitEnrichment 在单次加锁内原子写 enrichment + dispatch；
// 幂等键冲突时返回 ErrConflict 且不落任何一表（不半写）。
func (s *MemoryStore) CommitEnrichment(_ context.Context, fp string, e Enrichment, d Dispatch) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := OutboxKey{SourceFingerprint: d.SourceFingerprint, WindowStart: d.WindowStart}
	if _, exists := s.outboxKeys[key]; exists {
		return ErrConflict
	}
	s.enrichments[e.ID] = e
	s.dispatches[d.ID] = d
	s.outboxKeys[key] = d.ID
	return nil
}

func (s *MemoryStore) RecordFeedback(_ context.Context, f Feedback) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.feedbacks = append(s.feedbacks, f)
	return nil
}

func (s *MemoryStore) ListFeedback(_ context.Context) []Feedback {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Feedback, len(s.feedbacks))
	copy(out, s.feedbacks)
	return out
}

// ListFiringUnenriched 返回 status=firing 且尚无富化结论的告警（按 first_seen 升序）。
func (s *MemoryStore) ListFiringUnenriched(_ context.Context) ([]Alert, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	// 已富化的 fingerprint 集合（enrichment.source_fingerprint）。
	enriched := make(map[string]struct{}, len(s.enrichments))
	for _, e := range s.enrichments {
		enriched[e.SourceFingerprint] = struct{}{}
	}

	out := make([]Alert, 0)
	for _, a := range s.alerts {
		if a.Status != StatusFiring {
			continue
		}
		if _, ok := enriched[a.SourceFingerprint]; ok {
			continue
		}
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].FirstSeenAt.Before(out[j].FirstSeenAt) })
	return out, nil
}
