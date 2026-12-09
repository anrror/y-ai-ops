package session

import (
	"context"
	"sort"
	"sync"
)

// Store 提供 session/task 的读写（方案 8.2.4 存储契约）。
type Store interface {
	SaveSession(ctx context.Context, s Session) error
	GetSession(ctx context.Context, id string) (Session, bool)
	FindActiveSession(ctx context.Context, channel, channelRef string) (Session, bool)
	ListSessions(ctx context.Context) []Session

	SaveTask(ctx context.Context, t Task) error
	GetTask(ctx context.Context, id string) (Task, bool)
	ListTasks(ctx context.Context) []Task
}

// MemoryStore 线程安全的进程内实现。
type MemoryStore struct {
	mu       sync.RWMutex
	sessions map[string]Session
	tasks    map[string]Task
}

// NewMemoryStore 构造空的进程内存储。
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		sessions: make(map[string]Session),
		tasks:    make(map[string]Task),
	}
}

func (m *MemoryStore) SaveSession(ctx context.Context, s Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[s.ID] = s
	return nil
}

func (m *MemoryStore) GetSession(ctx context.Context, id string) (Session, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.sessions[id]
	return s, ok
}

func (m *MemoryStore) FindActiveSession(ctx context.Context, channel, channelRef string) (Session, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, s := range m.sessions {
		if s.Channel == channel && s.ChannelRef == channelRef && s.Status == SessionActive {
			return s, true
		}
	}
	return Session{}, false
}

func (m *MemoryStore) SaveTask(ctx context.Context, t Task) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tasks[t.ID] = t
	return nil
}

func (m *MemoryStore) GetTask(ctx context.Context, id string) (Task, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	t, ok := m.tasks[id]
	return t, ok
}

// ListSessions 按 ID 升序返回全部会话的副本切片。
func (m *MemoryStore) ListSessions(ctx context.Context) []Session {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// ListTasks 按 ID 升序返回全部任务的副本切片。
func (m *MemoryStore) ListTasks(ctx context.Context) []Task {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Task, 0, len(m.tasks))
	for _, t := range m.tasks {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
