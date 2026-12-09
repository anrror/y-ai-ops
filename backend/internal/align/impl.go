package align

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
)

// 哨兵错误。
var (
	// ErrAliasNotFound 表示 (source,external_id) 无对应别名。
	ErrAliasNotFound = errors.New("align: alias not found")
	// ErrCandidateNotFound 表示待确认候选不存在（二次确认失败）。
	ErrCandidateNotFound = errors.New("align: pending candidate not found")
)

// 启发式置信度（方案 7.1.2：namespace 内同名/近似名 → 0.50~0.90）。
const (
	heuristicExact  = 0.80 // 归一化后同名
	heuristicApprox = 0.60 // 归一化后一方包含另一方
)

// Impl 是 Service 的真实实现，将别名/对齐边/漂移状态写入 Store。
type Impl struct {
	store Store
}

var _ Service = (*Impl)(nil)

// New 构造基于给定 Store 的对齐 Service。
func New(store Store) Service {
	return &Impl{store: store}
}

// NormalizeName 归一化服务名：统一小写，去连字符/下划线/空白（方案 7.1.2）。
func NormalizeName(name string) string {
	var b strings.Builder
	b.Grow(len(name))
	for _, r := range name {
		if r == '-' || r == '_' || unicode.IsSpace(r) {
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// blockingKey 生成 Blocking 键；铁律：必须包含 tenant + namespace，
// 严禁跨 tenant/namespace 配对。
func blockingKey(tenant, namespace, name string) string {
	return tenant + "|" + namespace + "|" + NormalizeName(name)
}

// MatchCandidate 三层匹配流水线（方案 7.1.2）：给定候选（外部身份 +
// 元数据 + 候选服务名），产出 AlignResult（规则 → 置信度 → 分层落地）。
// tenant/namespace 为待匹配 service 的租户/命名空间维度，用于启发式分支的
// 跨租户/命名空间铁律校验。
func MatchCandidate(tenant, namespace string, meta map[string]any, externalID, candidateName string) AlignResult {
	// 第一层：显式声明（catalog-info 扩展 annotation `aiops/nacos-services`）。
	if v, ok := metaString(meta, "aiops/nacos-services"); ok {
		return AlignResult{ServiceID: v, Confidence: ConfidenceExplicit, MatchRule: RuleExplicit, AutoApply: true}
	}

	// 第二层：K8s label 约定（app.kubernetes.io/name / part-of = serviceName）。
	if v, ok := metaString(meta, "app.kubernetes.io/name"); ok {
		return AlignResult{ServiceID: v, Confidence: ConfidenceNaming, MatchRule: RuleNaming, Pending: true}
	}
	if v, ok := metaString(meta, "part-of"); ok {
		return AlignResult{ServiceID: v, Confidence: ConfidenceNaming, MatchRule: RuleNaming, Pending: true}
	}

	// 第三层：启发式（namespace 内归一化名相等/近似）。
	// 铁律（方案 7.1.2）：候选 tenant/namespace 必须与给定一致且非空，
	// 严禁跨租户/命名空间配对；无法判定（候选维度缺失）时保守丢弃。
	candTenant, _ := metaString(meta, "tenant")
	candNamespace, _ := metaString(meta, "namespace")
	if candTenant == "" || candNamespace == "" || candTenant != tenant || candNamespace != namespace {
		return AlignResult{ServiceID: candidateName, Confidence: 0, MatchRule: RuleHeuristic, Discarded: true}
	}

	ext := NormalizeName(externalID)
	cand := NormalizeName(candidateName)
	switch {
	case ext != "" && ext == cand:
		return AlignResult{ServiceID: candidateName, Confidence: heuristicExact, MatchRule: RuleHeuristic, Pending: true}
	case ext != "" && cand != "" && (strings.Contains(ext, cand) || strings.Contains(cand, ext)):
		return AlignResult{ServiceID: candidateName, Confidence: heuristicApprox, MatchRule: RuleHeuristic, Pending: true}
	default:
		return AlignResult{ServiceID: candidateName, Confidence: 0, MatchRule: RuleHeuristic, Discarded: true}
	}
}

// UpsertAlias 注册别名：service 不存在则创建 ServiceRecord；同
// (source,external_id) 旧别名更新指向；写入 explicit 对齐边（1.00），旧边封口。
func (i *Impl) UpsertAlias(ctx context.Context, req UpsertAliasReq) (ServiceAlias, error) {
	cluster, _ := metaString(req.ExternalMeta, "cluster")
	namespace, _ := metaString(req.ExternalMeta, "namespace")
	tenant, _ := metaString(req.ExternalMeta, "tenant")
	if tenant == "" {
		tenant = "default"
	}
	name, ok := metaString(req.ExternalMeta, "name")
	if !ok || name == "" {
		name = req.ServiceID
	}
	owner, _ := metaString(req.ExternalMeta, "owner")

	svc, err := i.store.CreateService(ctx, ServiceRecord{
		Name:      name,
		Cluster:   cluster,
		Namespace: namespace,
		Tenant:    tenant,
		Owner:     owner,
	})
	if err != nil {
		return ServiceAlias{}, err
	}

	alias, err := i.store.UpsertAlias(ctx, ServiceAlias{
		ServiceID:    svc.ID,
		Source:       req.Source,
		ExternalID:   req.ExternalID,
		ExternalMeta: req.ExternalMeta,
	})
	if err != nil {
		return ServiceAlias{}, err
	}

	now := time.Now()
	if err := i.store.CloseAlignment(ctx, req.Source, req.ExternalID, now); err != nil {
		return ServiceAlias{}, err
	}
	if _, err := i.store.AddAlignment(ctx, Alignment{
		ServiceID:  svc.ID,
		Source:     req.Source,
		ExternalID: req.ExternalID,
		Confidence: ConfidenceExplicit,
		MatchRule:  RuleExplicit,
		ValidFrom:  now,
		AlignedAt:  now,
		Evidence:   map[string]any{"via": "upsert"},
	}); err != nil {
		return ServiceAlias{}, err
	}

	return alias, nil
}

// ResolveService 查询「某外部身份属于哪个 service」，置信度/规则取该别名
// 最新对齐边。
func (i *Impl) ResolveService(ctx context.Context, req ResolveReq) (ServiceRef, error) {
	alias, ok := i.store.GetAlias(ctx, req.Source, req.ExternalID)
	if !ok {
		return ServiceRef{}, ErrAliasNotFound
	}
	svc, ok := i.store.GetService(ctx, alias.ServiceID)
	if !ok {
		return ServiceRef{}, ErrAliasNotFound
	}
	// 租户/命名空间铁律：显式指定维度时必须匹配，否则视为不存在。
	if req.Tenant != "" && svc.Tenant != req.Tenant {
		return ServiceRef{}, ErrAliasNotFound
	}
	if req.Namespace != "" && svc.Namespace != req.Namespace {
		return ServiceRef{}, ErrAliasNotFound
	}

	ref := ServiceRef{
		ServiceID: svc.ID,
		Name:      svc.Name,
		Cluster:   svc.Cluster,
		Namespace: svc.Namespace,
		Tenant:    svc.Tenant,
	}
	if edge, ok := i.store.LatestAlignment(ctx, req.Source, req.ExternalID); ok {
		ref.Confidence = edge.Confidence
		ref.MatchRule = edge.MatchRule
	}
	return ref, nil
}

// ListAlignment 对齐看板：pending 返回待确认候选，confirmed 返回已提交对齐边。
func (i *Impl) ListAlignment(ctx context.Context, req ListAlignmentReq) (AlignmentPage, error) {
	var all []Alignment
	if req.Status == "pending" {
		all = i.store.ListPending(ctx)
	} else {
		all = i.store.ListAlignments(ctx)
	}

	filtered := i.filterByScope(ctx, all, req.Tenant, req.Namespace)

	pageSize := req.PageSize
	if pageSize <= 0 {
		pageSize = 10
	}
	page := req.Page
	if page <= 0 {
		page = 1
	}

	total := len(filtered)
	start := (page - 1) * pageSize
	if start > total {
		start = total
	}
	end := start + pageSize
	if end > total {
		end = total
	}

	return AlignmentPage{Items: filtered[start:end], Total: total}, nil
}

// ConfirmAlignment 把待确认候选提升为对齐边（valid_from=now，旧边封口），
// ConfirmedBy 记入 evidence。
func (i *Impl) ConfirmAlignment(ctx context.Context, req ConfirmAlignmentReq) (Alignment, error) {
	cand, ok := i.store.GetPending(ctx, req.AlignmentID)
	if !ok {
		return Alignment{}, ErrCandidateNotFound
	}

	now := time.Now()
	if err := i.store.CloseAlignment(ctx, cand.Source, cand.ExternalID, now); err != nil {
		return Alignment{}, err
	}

	evidence := cand.Evidence
	if evidence == nil {
		evidence = map[string]any{}
	}
	evidence["confirmed_by"] = req.ConfirmedBy

	edge, err := i.store.AddAlignment(ctx, Alignment{
		ServiceID:  cand.ServiceID,
		Source:     cand.Source,
		ExternalID: cand.ExternalID,
		Confidence: cand.Confidence,
		MatchRule:  cand.MatchRule,
		ValidFrom:  now,
		AlignedAt:  now,
		Evidence:   evidence,
	})
	if err != nil {
		return Alignment{}, err
	}
	if err := i.store.RemovePending(ctx, req.AlignmentID); err != nil {
		return Alignment{}, err
	}
	return edge, nil
}

// Reconcile 漂移对账（方案 7.1.3）：service_alias 的 external_id 不在观测集
// 内则记为 drifted 并生成 DriftAlert。ReAligned（新增同名外部身份触发的重新
// 对齐数）MVP 阶段为 0，字段保持填充。
func (i *Impl) Reconcile(ctx context.Context, req ReconcileReq) (ReconcileReport, error) {
	var report ReconcileReport
	for _, alias := range i.store.ListAliases(ctx) {
		svc, ok := i.store.GetService(ctx, alias.ServiceID)
		if !ok {
			continue
		}
		if req.Tenant != "" && svc.Tenant != req.Tenant {
			continue
		}
		if !i.store.IsObserved(ctx, alias.Source, alias.ExternalID) {
			report.Drifted++
			report.DriftAlerts = append(report.DriftAlerts, fmt.Sprintf(
				"align drift: external_id %q (source %q, service %q) not observed",
				alias.ExternalID, alias.Source, svc.Name))
		}
	}
	return report, nil
}

// filterByScope 按 tenant/namespace 过滤对齐边（经 ServiceID 回查 service）。
func (i *Impl) filterByScope(ctx context.Context, items []Alignment, tenant, namespace string) []Alignment {
	out := make([]Alignment, 0, len(items))
	for _, a := range items {
		sr, ok := i.store.GetService(ctx, a.ServiceID)
		if !ok {
			continue
		}
		if tenant != "" && sr.Tenant != tenant {
			continue
		}
		if namespace != "" && sr.Namespace != namespace {
			continue
		}
		out = append(out, a)
	}
	return out
}

// metaString 从 ExternalMeta 取字符串值（空值/类型不符视为缺省）。
func metaString(meta map[string]any, key string) (string, bool) {
	if meta == nil {
		return "", false
	}
	v, ok := meta[key]
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	if !ok || s == "" {
		return "", false
	}
	return s, true
}
