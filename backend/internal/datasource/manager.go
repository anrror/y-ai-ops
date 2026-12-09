package datasource

import (
	"context"
	"database/sql"
	"fmt"
	"sync"

	_ "github.com/go-sql-driver/mysql" // 注册 "mysql" 驱动。
	_ "github.com/jackc/pgx/v5/stdlib" // 注册 "pgx" 驱动。

	"aiops/internal/redisclient"
)

// Manager 是动态数据源管理：运行期可增删 Source，Status 遍历全部源采集快照
// （单个源 Ping/Describe 失败折进 Status.Error/Healthy，不中断其余源）。
// 与 Registry 不同，Manager 持锁且支持按名覆盖/删除，供管理 API 使用。
type Manager struct {
	mu      sync.RWMutex
	sources map[string]Source
	order   []string // 加入顺序（同名覆盖不重复追加）。
}

// NewManager 构造空的数据源管理器。
func NewManager() *Manager {
	return &Manager{sources: make(map[string]Source)}
}

// Add 注册数据源；同名覆盖（保留原加入顺序）。
func (m *Manager) Add(s Source) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.sources[s.Name()]; !exists {
		m.order = append(m.order, s.Name())
	}
	m.sources[s.Name()] = s
}

// Remove 按名删除数据源；不存在返回 false。
func (m *Manager) Remove(name string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.sources[name]; !exists {
		return false
	}
	delete(m.sources, name)
	for i, n := range m.order {
		if n == name {
			m.order = append(m.order[:i], m.order[i+1:]...)
			break
		}
	}
	return true
}

// List 按加入顺序返回全部 Source 的快照（副本切片）。
func (m *Manager) List() []Source {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Source, 0, len(m.order))
	for _, n := range m.order {
		if s, ok := m.sources[n]; ok {
			out = append(out, s)
		}
	}
	return out
}

// Status 遍历全部数据源逐个探测并采集快照，语义与 Registry.Status 一致：
// 单个源失败仅置 Healthy=false 并记录 Error，不中断其余源的探测；
// 返回顺序与加入顺序一致。探测在锁外进行，不阻塞 Add/Remove。
func (m *Manager) Status(ctx context.Context) []Status {
	sources := m.List()
	out := make([]Status, 0, len(sources))
	for _, s := range sources {
		st := Status{Name: s.Name(), Type: s.Type()}
		if err := s.Ping(ctx); err != nil {
			st.Healthy = false
			st.Error = err.Error()
			out = append(out, st)
			continue
		}
		d, err := s.Describe(ctx)
		if err != nil {
			st.Healthy = false
			st.Error = err.Error()
			out = append(out, st)
			continue
		}
		st.Healthy = true
		st.Describe = d
		out = append(out, st)
	}
	return out
}

// BuildSource 按 cfg.Type 构建真实 Source（管理 API 动态建源入口）。
// 连接类配置（DSN/Addr/KubeconfigPath）为空时返回 error（fail-closed）。
func BuildSource(cfg Config) (Source, error) {
	switch cfg.Type {
	case TypeMySQL:
		if cfg.DSN == "" {
			return nil, fmt.Errorf("datasource: mysql DSN is empty")
		}
		db, err := sql.Open("mysql", cfg.DSN)
		if err != nil {
			return nil, fmt.Errorf("datasource: open mysql: %w", err)
		}
		return NewMySQLSource(cfg.Name, db), nil
	case TypePostgres:
		if cfg.DSN == "" {
			return nil, fmt.Errorf("datasource: postgres DSN is empty")
		}
		db, err := sql.Open("pgx", cfg.DSN)
		if err != nil {
			return nil, fmt.Errorf("datasource: open postgres: %w", err)
		}
		return NewPostgresSource(cfg.Name, db), nil
	case TypeRedis:
		if cfg.Addr == "" {
			return nil, fmt.Errorf("datasource: redis addr is empty")
		}
		c, err := redisclient.Dial(context.Background(), cfg.Addr)
		if err != nil {
			return nil, err
		}
		if cfg.Password != "" {
			if err := c.Auth(context.Background(), cfg.Password); err != nil {
				_ = c.Close()
				return nil, err
			}
		}
		return NewRedisSource(cfg.Name, c), nil
	case TypeK8s:
		if cfg.KubeconfigPath == "" {
			return nil, fmt.Errorf("datasource: k8s kubeconfig path is empty")
		}
		c, err := NewK8sClient(cfg.KubeconfigPath)
		if err != nil {
			return nil, err
		}
		return NewK8sSource(cfg.Name, c), nil
	default:
		return nil, fmt.Errorf("datasource: unsupported type %q", cfg.Type)
	}
}
