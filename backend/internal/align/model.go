// Package align 定义实体对齐子系统契约（方案 7.1）。
package align

import "time"

// 三层匹配规则（方案 7.1.2）。
const (
	RuleExplicit  = "explicit"  // catalog-info.yaml 扩展 annotation 显式声明
	RuleNaming    = "naming"    // K8s label 约定（app.kubernetes.io/name / part-of）
	RuleHeuristic = "heuristic" // namespace 内同名/近似名
)

// 置信度分界（方案 7.1.2 分层落地）。
const (
	ConfidenceExplicit = 1.00 // 显式声明
	ConfidenceNaming   = 0.90 // K8s label 约定
	ConfidenceAuto     = 0.95 // >= 0.95 且 rule=explicit/naming 自动写边
	ConfidenceMin      = 0.50 // < 0.50 丢弃不入库
)

// 别名来源（方案 7.1.1 service_alias.source）。
const (
	SourceK8sDeployment = "k8s_deployment"
	SourceK8sService    = "k8s_service"
	SourceNacos         = "nacos"
	SourceConsul        = "consul"
	SourceGitRepo       = "git_repo"
	SourceConfigMap     = "configmap"
	SourceAlertLabel    = "alert_label"
)

// ServiceRecord 聚合根（对应 service 表），权威 ID 由 Catalog 单一生成。
// 命名为 ServiceRecord 以免与包内 Service 接口重名。
type ServiceRecord struct {
	ID        string
	Name      string
	Cluster   string
	Namespace string
	Tenant    string // 一期恒为 default，但查询谓词真实注入
	Owner     string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ServiceAlias 服务名 ↔ 外部身份别名，多个外部身份指向同一 service。
type ServiceAlias struct {
	ID           string
	ServiceID    string
	Source       string
	ExternalID   string
	ExternalMeta map[string]any
}

// Alignment 对齐边（append-only，带时间区间）。
type Alignment struct {
	ID         string         `json:"id"`
	ServiceID  string         `json:"service_id"`
	Source     string         `json:"source"`
	ExternalID string         `json:"external_id"`
	Confidence float64        `json:"confidence"`
	MatchRule  string         `json:"match_rule"`
	ValidFrom  time.Time      `json:"valid_from"`
	ValidTo    *time.Time     `json:"valid_to"` // NULL = 当前有效；变更时旧边封口
	AlignedAt  time.Time      `json:"aligned_at"`
	Evidence   map[string]any `json:"evidence"`
}

// AlignResult 对齐流水线产出（规则匹配 → 分层落地）。
type AlignResult struct {
	ServiceID  string
	Confidence float64
	MatchRule  string
	AutoApply  bool // confidence >= 0.95 且 rule=explicit/naming，自动写边
	Pending    bool // 0.50 <= confidence < 0.95，进人工确认队列
	Discarded  bool // confidence < 0.50，丢弃不入库
}
