package align

import "context"

// Service 定义实体对齐子系统契约（方案 7.1.4）。
type Service interface {
	// UpsertAlias 显式声明/命名规则注册别名。
	UpsertAlias(ctx context.Context, req UpsertAliasReq) (ServiceAlias, error)
	// ResolveService 查询「某外部身份属于哪个 service」。
	ResolveService(ctx context.Context, req ResolveReq) (ServiceRef, error)
	// ListAlignment 对齐看板（待确认/低置信度）。
	ListAlignment(ctx context.Context, req ListAlignmentReq) (AlignmentPage, error)
	// ConfirmAlignment 人工确认（二次确认）。
	ConfirmAlignment(ctx context.Context, req ConfirmAlignmentReq) (Alignment, error)
	// Reconcile 漂移对账。
	Reconcile(ctx context.Context, req ReconcileReq) (ReconcileReport, error)
}

type UpsertAliasReq struct {
	ServiceID    string
	Source       string
	ExternalID   string
	ExternalMeta map[string]any
}

type ResolveReq struct {
	Source     string
	ExternalID string
	Tenant     string
	Namespace  string
}

// ServiceRef 解析结果：外部身份所属的 service。
type ServiceRef struct {
	ServiceID  string
	Name       string
	Cluster    string
	Namespace  string
	Tenant     string
	Confidence float64
	MatchRule  string
}

type ListAlignmentReq struct {
	Tenant    string
	Namespace string
	Status    string // pending | confirmed
	Page      int
	PageSize  int
}

type AlignmentPage struct {
	Items []Alignment `json:"items"`
	Total int         `json:"total"`
}

type ConfirmAlignmentReq struct {
	AlignmentID string
	ConfirmedBy string
}

type ReconcileReq struct {
	Tenant string
}

type ReconcileReport struct {
	Drifted     int
	ReAligned   int
	DriftAlerts []string
}
