package audit

import (
	"context"
	"sync"
)

// Store 定义审计事件的持久化契约：追加并保序读取。
type Store interface {
	// Append 追加一条审计事件，保持追加顺序。
	Append(ctx context.Context, ev AuditEvent) error
	// List 按追加顺序返回全部审计事件。
	List(ctx context.Context) []AuditEvent
}

// MemoryStore 是 Store 的内存实现，线程安全。
type MemoryStore struct {
	mu     sync.RWMutex
	events []AuditEvent
}

// NewMemoryStore 返回一个空的 MemoryStore。
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{}
}

// Append 追加一条审计事件。内存实现无真实失败路径，恒返 nil。
func (s *MemoryStore) Append(_ context.Context, ev AuditEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, ev)
	return nil
}

// List 按追加顺序返回全部审计事件。
func (s *MemoryStore) List(_ context.Context) []AuditEvent {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]AuditEvent(nil), s.events...)
}
