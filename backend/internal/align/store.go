package align

import (
	"context"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// Store 定义实体对齐子系统的持久化契约（方案 7.1.1 五张逻辑集合）。
// 一期为进程内实现；方法以副本返回，避免调用方改写内部状态。
// 写路径返回 error 便于二期 pgstore 持久化；读路径透传 ctx。
type Store interface {
	// --- service（聚合根，UNIQUE(cluster,namespace,tenant,name) 由 store 保证）---
	CreateService(ctx context.Context, sr ServiceRecord) (ServiceRecord, error)
	GetService(ctx context.Context, id string) (ServiceRecord, bool)

	// --- service_alias（UNIQUE(source,external_id)）---
	UpsertAlias(ctx context.Context, a ServiceAlias) (ServiceAlias, error)
	GetAlias(ctx context.Context, source, externalID string) (ServiceAlias, bool)
	ListAliases(ctx context.Context) []ServiceAlias

	// --- service_align（对齐边，append-only，带时间区间）---
	AddAlignment(ctx context.Context, a Alignment) (Alignment, error)
	CloseAlignment(ctx context.Context, source, externalID string, at time.Time) error
	LatestAlignment(ctx context.Context, source, externalID string) (Alignment, bool)
	ListAlignments(ctx context.Context) []Alignment

	// --- 待确认候选（对齐看板）---
	AddPending(ctx context.Context, a Alignment) (Alignment, error)
	GetPending(ctx context.Context, id string) (Alignment, bool)
	ListPending(ctx context.Context) []Alignment
	RemovePending(ctx context.Context, id string) error

	// --- 漂移观测集（K8s watch / git webhook 侧调用）---
	MarkObserved(ctx context.Context, source, externalID string) error
	IsObserved(ctx context.Context, source, externalID string) bool
}

// MemoryStore 是 Store 的线程安全内存实现。
type MemoryStore struct {
	mu  sync.RWMutex
	seq atomic.Uint64

	services      map[string]ServiceRecord // by ID
	serviceByName map[string]string        // (cluster|namespace|tenant|name) -> service ID
	aliases       map[string]ServiceAlias  // (source|external_id) -> alias
	aligns        []Alignment              // append-only
	pending       map[string]Alignment     // by ID
	observed      map[string]struct{}      // (source|external_id)
}

// NewMemoryStore 构造空的线程安全内存存储。
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		services:      make(map[string]ServiceRecord),
		serviceByName: make(map[string]string),
		aliases:       make(map[string]ServiceAlias),
		pending:       make(map[string]Alignment),
		observed:      make(map[string]struct{}),
	}
}

// serviceUniqueKey 计算 service 的唯一键（cluster, namespace, tenant, name）。
// 复用 blockingKey(tenant, namespace, name) 显式锚定 tenant/namespace/归一化名，
// 严禁跨 tenant/namespace 合并同名 service；cluster 作为附加维度保留。
func serviceUniqueKey(cluster, namespace, tenant, name string) string {
	return blockingKey(tenant, namespace, name) + "|" + cluster
}

// aliasKey 计算 service_alias 的唯一键（source, external_id）。
func aliasKey(source, externalID string) string {
	return source + "|" + externalID
}

// CreateService 若 (cluster,namespace,tenant,name) 已存在则返回既有记录，否则新建。
func (s *MemoryStore) CreateService(ctx context.Context, sr ServiceRecord) (ServiceRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := serviceUniqueKey(sr.Cluster, sr.Namespace, sr.Tenant, sr.Name)
	if id, ok := s.serviceByName[key]; ok {
		return s.services[id], nil
	}
	sr.ID = "svc-" + itoa(s.seq.Add(1))
	now := time.Now()
	sr.CreatedAt = now
	sr.UpdatedAt = now
	s.services[sr.ID] = sr
	s.serviceByName[key] = sr.ID
	return sr, nil
}

// GetService 按 ID 返回 service。
func (s *MemoryStore) GetService(ctx context.Context, id string) (ServiceRecord, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sr, ok := s.services[id]
	return sr, ok
}

// UpsertAlias 同 (source,external_id) 旧别名更新指向，否则新建。
func (s *MemoryStore) UpsertAlias(ctx context.Context, a ServiceAlias) (ServiceAlias, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := aliasKey(a.Source, a.ExternalID)
	if existing, ok := s.aliases[key]; ok {
		existing.ServiceID = a.ServiceID
		existing.ExternalMeta = a.ExternalMeta
		s.aliases[key] = existing
		return existing, nil
	}
	a.ID = "alias-" + itoa(s.seq.Add(1))
	s.aliases[key] = a
	return a, nil
}

// GetAlias 按 (source,external_id) 返回别名。
func (s *MemoryStore) GetAlias(ctx context.Context, source, externalID string) (ServiceAlias, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	a, ok := s.aliases[aliasKey(source, externalID)]
	return a, ok
}

// ListAliases 返回全部别名（按 (source,external_id) 排序保证确定性）。
func (s *MemoryStore) ListAliases(ctx context.Context) []ServiceAlias {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]ServiceAlias, 0, len(s.aliases))
	for _, a := range s.aliases {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool {
		return aliasKey(out[i].Source, out[i].ExternalID) < aliasKey(out[j].Source, out[j].ExternalID)
	})
	return out
}

// AddAlignment 追加一条对齐边并分配 ID。
func (s *MemoryStore) AddAlignment(ctx context.Context, a Alignment) (Alignment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a.ID = "align-" + itoa(s.seq.Add(1))
	s.aligns = append(s.aligns, a)
	return a, nil
}

// CloseAlignment 把 (source,external_id) 当前开放的边（ValidTo == nil）封口。
func (s *MemoryStore) CloseAlignment(ctx context.Context, source, externalID string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for idx := range s.aligns {
		a := &s.aligns[idx]
		if a.Source == source && a.ExternalID == externalID && a.ValidTo == nil {
			a.ValidTo = &at
		}
	}
	return nil
}

// LatestAlignment 返回 (source,external_id) 最新（ValidFrom 最大）的对齐边。
func (s *MemoryStore) LatestAlignment(ctx context.Context, source, externalID string) (Alignment, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var best Alignment
	found := false
	for _, a := range s.aligns {
		if a.Source != source || a.ExternalID != externalID {
			continue
		}
		if !found || !a.ValidFrom.Before(best.ValidFrom) {
			best = a
			found = true
		}
	}
	return best, found
}

// ListAlignments 返回全部已提交对齐边（append-only 顺序）。
func (s *MemoryStore) ListAlignments(ctx context.Context) []Alignment {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]Alignment(nil), s.aligns...)
}

// AddPending 入队一条待确认候选并分配 ID。
func (s *MemoryStore) AddPending(ctx context.Context, a Alignment) (Alignment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a.ID = "pending-" + itoa(s.seq.Add(1))
	s.pending[a.ID] = a
	return a, nil
}

// GetPending 按 ID 返回待确认候选。
func (s *MemoryStore) GetPending(ctx context.Context, id string) (Alignment, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	a, ok := s.pending[id]
	return a, ok
}

// ListPending 返回全部待确认候选（按 ID 排序保证确定性）。
func (s *MemoryStore) ListPending(ctx context.Context) []Alignment {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Alignment, 0, len(s.pending))
	for _, a := range s.pending {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// RemovePending 出队一条待确认候选（不存在则为 no-op）。
func (s *MemoryStore) RemovePending(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.pending, id)
	return nil
}

// MarkObserved 记录某外部身份在当前观测中被看到。
func (s *MemoryStore) MarkObserved(ctx context.Context, source, externalID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.observed[aliasKey(source, externalID)] = struct{}{}
	return nil
}

// IsObserved 判断某外部身份是否在观测集内。
func (s *MemoryStore) IsObserved(ctx context.Context, source, externalID string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.observed[aliasKey(source, externalID)]
	return ok
}

// itoa 以极低成本将 uint64 转为十进制（内部 ID 前缀拼接用）。
func itoa(n uint64) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
