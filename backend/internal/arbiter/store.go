package arbiter

import (
	"context"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// 配置源枚举（对应迁移 0002_phase2.sql 的 CHECK 约束）。
const (
	SourceNacos     = "nacos"
	SourceConsul    = "consul"
	SourceConfigMap = "configmap"
)

// ConfigEntry 是一条配置源端记录（append-only，可审计）。SourceValue 存源端
// 原始值（可能是启动引导 env / ConfigMap 静态值等），不经过裁决变换。
type ConfigEntry struct {
	ID          string
	Source      string
	Service     string
	Key         string
	SourceValue any
	CollectedAt time.Time
	Version     int64
}

// EffectiveConfig 是裁决后的运行态值，(service, key) 唯一。Value 存运行态生效值，
// Source/Version 指向产出该值的源与 entry 版本。
type EffectiveConfig struct {
	Service   string
	Key       string
	Value     any
	Source    string
	Version   int64
	UpdatedAt time.Time
}

// Store 定义配置裁决器的持久化契约（为二期 pgstore 预留，字段对齐
// config_entry / effective_config 表）。写路径返回 error 便于持久化；读路径透传 ctx。
type Store interface {
	AppendEntry(ctx context.Context, e ConfigEntry) error
	ListEntries(ctx context.Context, service, key string) ([]ConfigEntry, error)
	PutEffective(ctx context.Context, ec EffectiveConfig) error
	GetEffective(ctx context.Context, service, key string) (EffectiveConfig, bool)
}

// MemoryStore 是 Store 的线程安全内存实现。
// version 为进程内全局单调递增计数器，AppendEntry 时为 entry 分配版本；
// effective 以 (service|key) 为键保存裁决结果。
type MemoryStore struct {
	mu        sync.RWMutex
	seq       atomic.Uint64 // entry ID 序号
	version   atomic.Int64  // 全局版本计数器
	entries   map[string][]ConfigEntry
	effective map[string]EffectiveConfig
}

// NewMemoryStore 构造空的线程安全内存存储。
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		entries:   make(map[string][]ConfigEntry),
		effective: make(map[string]EffectiveConfig),
	}
}

// entryKey 计算 (service, key) 的内存键。
func entryKey(service, key string) string {
	return service + "|" + key
}

// AppendEntry 追加一条 entry：补齐 ID 与采集时间，分配全局自增版本。
func (s *MemoryStore) AppendEntry(_ context.Context, e ConfigEntry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.ID == "" {
		e.ID = "cfg-" + strconv.FormatUint(s.seq.Add(1), 10)
	}
	if e.CollectedAt.IsZero() {
		e.CollectedAt = time.Now()
	}
	e.Version = s.version.Add(1)
	k := entryKey(e.Service, e.Key)
	s.entries[k] = append(s.entries[k], e)
	return nil
}

// ListEntries 按追加顺序返回 (service, key) 的全部 entry 副本。
func (s *MemoryStore) ListEntries(_ context.Context, service, key string) ([]ConfigEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]ConfigEntry(nil), s.entries[entryKey(service, key)]...), nil
}

// PutEffective 覆盖写入 (service, key) 的生效态。
func (s *MemoryStore) PutEffective(_ context.Context, ec EffectiveConfig) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ec.UpdatedAt.IsZero() {
		ec.UpdatedAt = time.Now()
	}
	s.effective[entryKey(ec.Service, ec.Key)] = ec
	return nil
}

// GetEffective 返回 (service, key) 的当前生效态。
func (s *MemoryStore) GetEffective(_ context.Context, service, key string) (EffectiveConfig, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ec, ok := s.effective[entryKey(service, key)]
	return ec, ok
}
