// Package datasource 定义 AI 智能运维平台的数据源抽象层（方案 2.1 七类异构源、
// 2.8 数据查询、6.2 需求 8 会话查运维）：统一 Source 接口 + MySQL/PostgreSQL/
// Redis/K8s 四实现 + Registry 状态查询。
//
// 本包是叶子包：只 import 标准库与 dbclient 的只读查询语义；凭据由控制面板/
// 环境注入（Config 是注入点），代码只读配置源，不硬编码任何真实地址或凭据。
package datasource

import "context"

// Type 是数据源类型。
type Type string

const (
	TypeMySQL    Type = "mysql"
	TypePostgres Type = "pgsql"
	TypeRedis    Type = "redis"
	TypeK8s      Type = "k8s"
)

// Config 是数据源连接配置（凭据由控制面板/环境注入，代码只读配置源）。
type Config struct {
	Name           string `json:"name"`
	Type           Type   `json:"type"`
	DSN            string `json:"dsn"`            // mysql/pgsql 用
	Addr           string `json:"addr"`           // redis 用（host:port）
	Password       string `json:"password"`       // redis 用
	KubeconfigPath string `json:"kubeconfigPath"` // k8s 用（kubeconfig 文件路径）
	Namespace      string `json:"namespace"`      // k8s 用
}

// Source 是只读数据源抽象：连通性 Ping + 元数据 Describe。
type Source interface {
	// Name 返回数据源在 Registry 中的显示名。
	Name() string
	Type() Type
	Ping(ctx context.Context) error
	Describe(ctx context.Context) (map[string]any, error)
}

// Status 是单个数据源的健康+元数据快照。
type Status struct {
	Name     string         `json:"name"`
	Type     Type           `json:"type"`
	Healthy  bool           `json:"healthy"`
	Error    string         `json:"error"`
	Describe map[string]any `json:"describe"`
}

// Registry 按注册顺序管理多个数据源，Status 遍历全部（单源失败不中断其余）。
type Registry struct {
	sources []Source
}

// NewRegistry 构造注册表，按传入顺序持有数据源。
func NewRegistry(sources ...Source) *Registry {
	return &Registry{sources: sources}
}

// Status 遍历全部数据源逐个探测并采集快照。单个源 Ping 或 Describe 失败
// 仅置 Healthy=false 并记录 Error，不中断其余源的探测；返回顺序与注册顺序一致。
func (r *Registry) Status(ctx context.Context) []Status {
	out := make([]Status, 0, len(r.sources))
	for _, s := range r.sources {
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
