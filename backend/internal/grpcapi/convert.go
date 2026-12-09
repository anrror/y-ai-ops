// Package grpcapi 把各 proto 生成的 gRPC server 接口适配到现有 Go Service 实现。
//
// convert.go 集中承载 proto <-> Go 结构体的字段映射与 wire 序列化约定：
//   - time.Time -> RFC3339Nano string（反向 time.Parse，空串 -> 零值/nil）
//   - map[string]any -> json.Marshal 成 string（反向 json.Unmarshal，空串 -> nil）
package grpcapi

import (
	"encoding/json"
	"time"

	alertv1 "aiops/api/proto/alert"
	alignv1 "aiops/api/proto/align"
	authv1 "aiops/api/proto/auth"
	collectorv1 "aiops/api/proto/collector"
	healthv1 "aiops/api/proto/health"
	sessionv1 "aiops/api/proto/session"

	"aiops/internal/alert"
	"aiops/internal/align"
	"aiops/internal/auth"
	"aiops/internal/collector"
	"aiops/internal/health"
	"aiops/internal/session"
)

// --- wire 序列化基础 helper ---

// formatTime 将 time.Time 序列化为 RFC3339Nano；零值返回空串。
func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339Nano)
}

// formatTimePtr 将可空 *time.Time 序列化为 RFC3339Nano；nil 返回空串。
func formatTimePtr(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format(time.RFC3339Nano)
}

// parseTime 将 RFC3339Nano string 解析为 time.Time；空串返回零值。
func parseTime(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339Nano, s)
}

// parseTimePtr 将 RFC3339Nano string 解析为 *time.Time；空串返回 nil。
func parseTimePtr(s string) (*time.Time, error) {
	if s == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// marshalMap 将 map[string]any 序列化为 JSON string；nil 返回空串。
func marshalMap(m map[string]any) (string, error) {
	if m == nil {
		return "", nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// unmarshalMap 将 JSON string 反序列化为 map[string]any；空串返回 nil。
func unmarshalMap(s string) (map[string]any, error) {
	if s == "" {
		return nil, nil
	}
	m := make(map[string]any)
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		return nil, err
	}
	return m, nil
}

// strPtrValue 将可空 *string 展平为 string；nil 返回空串。
func strPtrValue(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// --- align ---

func alignUpsertReqFromProto(in *alignv1.UpsertAliasReq) (align.UpsertAliasReq, error) {
	meta, err := unmarshalMap(in.GetExternalMeta())
	if err != nil {
		return align.UpsertAliasReq{}, err
	}
	return align.UpsertAliasReq{
		ServiceID:    in.GetServiceId(),
		Source:       in.GetSource(),
		ExternalID:   in.GetExternalId(),
		ExternalMeta: meta,
	}, nil
}

func aliasToProto(a align.ServiceAlias) (*alignv1.Alias, error) {
	meta, err := marshalMap(a.ExternalMeta)
	if err != nil {
		return nil, err
	}
	return &alignv1.Alias{
		Id:           a.ID,
		ServiceId:    a.ServiceID,
		Source:       a.Source,
		ExternalId:   a.ExternalID,
		ExternalMeta: meta,
	}, nil
}

func alignResolveReqFromProto(in *alignv1.ResolveReq) align.ResolveReq {
	return align.ResolveReq{
		Source:     in.GetSource(),
		ExternalID: in.GetExternalId(),
		Tenant:     in.GetTenant(),
		Namespace:  in.GetNamespace(),
	}
}

func serviceRefToProto(ref align.ServiceRef) *alignv1.ServiceRef {
	return &alignv1.ServiceRef{
		ServiceId:  ref.ServiceID,
		Name:       ref.Name,
		Cluster:    ref.Cluster,
		Namespace:  ref.Namespace,
		Tenant:     ref.Tenant,
		Confidence: ref.Confidence,
		MatchRule:  ref.MatchRule,
	}
}

func alignListReqFromProto(in *alignv1.ListAlignmentReq) align.ListAlignmentReq {
	return align.ListAlignmentReq{
		Tenant:    in.GetTenant(),
		Namespace: in.GetNamespace(),
		Status:    in.GetStatus(),
		Page:      int(in.GetPage()),
		PageSize:  int(in.GetPageSize()),
	}
}

func alignmentToProto(a align.Alignment) (*alignv1.Alignment, error) {
	evidence, err := marshalMap(a.Evidence)
	if err != nil {
		return nil, err
	}
	return &alignv1.Alignment{
		Id:         a.ID,
		ServiceId:  a.ServiceID,
		Source:     a.Source,
		ExternalId: a.ExternalID,
		Confidence: a.Confidence,
		MatchRule:  a.MatchRule,
		ValidFrom:  formatTime(a.ValidFrom),
		ValidTo:    formatTimePtr(a.ValidTo),
		AlignedAt:  formatTime(a.AlignedAt),
		Evidence:   evidence,
	}, nil
}

func alignmentPageToProto(p align.AlignmentPage) (*alignv1.AlignmentPage, error) {
	out := &alignv1.AlignmentPage{
		Total: int32(p.Total),
		Items: make([]*alignv1.Alignment, 0, len(p.Items)),
	}
	for _, a := range p.Items {
		it, err := alignmentToProto(a)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, it)
	}
	return out, nil
}

func alignConfirmReqFromProto(in *alignv1.ConfirmAlignmentReq) align.ConfirmAlignmentReq {
	return align.ConfirmAlignmentReq{
		AlignmentID: in.GetAlignmentId(),
		ConfirmedBy: in.GetConfirmedBy(),
	}
}

func alignReconcileReqFromProto(in *alignv1.ReconcileReq) align.ReconcileReq {
	return align.ReconcileReq{Tenant: in.GetTenant()}
}

func reconcileReportToProto(r align.ReconcileReport) *alignv1.ReconcileReport {
	return &alignv1.ReconcileReport{
		Drifted:     int32(r.Drifted),
		ReAligned:   int32(r.ReAligned),
		DriftAlerts: r.DriftAlerts,
	}
}

// --- alert ---

func alertWebhookFromProto(in *alertv1.AlertmanagerWebhook) (alert.AlertmanagerWebhook, error) {
	labels, err := unmarshalMap(in.GetLabels())
	if err != nil {
		return alert.AlertmanagerWebhook{}, err
	}
	return alert.AlertmanagerWebhook{
		SourceFingerprint: in.GetSourceFingerprint(),
		SourceSystem:      in.GetSourceSystem(),
		Status:            in.GetStatus(),
		Severity:          in.GetSeverity(),
		Labels:            labels,
	}, nil
}

func alertResolveReqFromProto(in *alertv1.ResolveReq) alert.ResolveReq {
	return alert.ResolveReq{SourceFingerprint: in.GetSourceFingerprint()}
}

func alertEnrichReqFromProto(in *alertv1.EnrichReq) alert.EnrichReq {
	return alert.EnrichReq{SourceFingerprint: in.GetSourceFingerprint()}
}

func enrichmentToProto(e alert.Enrichment) (*alertv1.Enrichment, error) {
	conclusion, err := marshalMap(e.Conclusion)
	if err != nil {
		return nil, err
	}
	provenance, err := marshalMap(e.Provenance)
	if err != nil {
		return nil, err
	}
	return &alertv1.Enrichment{
		Id:                e.ID,
		SourceFingerprint: e.SourceFingerprint,
		Conclusion:        conclusion,
		Provenance:        provenance,
		DegradedLevel:     e.DegradedLevel,
		CreatedAt:         formatTime(e.CreatedAt),
	}, nil
}

func alertDispatchReqFromProto(in *alertv1.DispatchReq) alert.DispatchReq {
	return alert.DispatchReq{DispatchID: in.GetDispatchId()}
}

func dispatchResultToProto(r alert.DispatchResult) *alertv1.DispatchResult {
	return &alertv1.DispatchResult{
		Status:     r.Status,
		RetryCount: int32(r.RetryCount),
	}
}

func alertFeedbackReqFromProto(in *alertv1.FeedbackReq) alert.FeedbackReq {
	return alert.FeedbackReq{
		SourceFingerprint: in.GetSourceFingerprint(),
		Useful:            in.GetUseful(),
	}
}

// --- auth ---

func authReqFromProto(in *authv1.AuthorizeReq) auth.AuthorizeReq {
	return auth.AuthorizeReq{
		IMPlatform:  in.GetImPlatform(),
		IMUserID:    in.GetImUserid(),
		GroupChatID: in.GetGroupChatid(),
	}
}

func authorizationToProto(a auth.Authorization) *authv1.Authorization {
	return &authv1.Authorization{
		IdentityId:  a.IdentityID,
		Role:        a.Role,
		Tenant:      a.Tenant,
		Namespaces:  a.Namespaces,
		Services:    a.Services,
		IsAnonymous: a.IsAnonymous,
		P2P3Allowed: a.P2P3Allowed,
	}
}

// --- collector ---

func collectorRecordFromProto(in *collectorv1.NormalizedRecord) (collector.NormalizedRecord, error) {
	schema, err := unmarshalMap(in.GetSchema())
	if err != nil {
		return collector.NormalizedRecord{}, err
	}
	data, err := unmarshalMap(in.GetData())
	if err != nil {
		return collector.NormalizedRecord{}, err
	}
	sourceTime, err := parseTime(in.GetSourceTime())
	if err != nil {
		return collector.NormalizedRecord{}, err
	}
	collectedAt, err := parseTime(in.GetCollectedAt())
	if err != nil {
		return collector.NormalizedRecord{}, err
	}
	return collector.NormalizedRecord{
		SourceType:  in.GetSourceType(),
		AssetID:     in.GetAssetId(),
		Schema:      schema,
		Data:        data,
		SourceTime:  sourceTime,
		CollectedAt: collectedAt,
		Fingerprint: in.GetFingerprint(),
	}, nil
}

func collectorFreshnessReqFromProto(in *collectorv1.FreshnessReq) (collector.FreshnessReq, error) {
	t, err := parseTime(in.GetLastSuccessfulCollect())
	if err != nil {
		return collector.FreshnessReq{}, err
	}
	return collector.FreshnessReq{
		SourceType:            in.GetSourceType(),
		LastSuccessfulCollect: t,
	}, nil
}

// --- session ---

func sessionOpenReqFromProto(in *sessionv1.OpenReq) session.OpenReq {
	return session.OpenReq{
		Channel:    in.GetChannel(),
		ChannelRef: in.GetChannelRef(),
		IdentityID: in.GetIdentityId(),
	}
}

func sessionToProto(s session.Session) (*sessionv1.Session, error) {
	ctx, err := marshalMap(s.Context)
	if err != nil {
		return nil, err
	}
	return &sessionv1.Session{
		Id:           s.ID,
		Channel:      s.Channel,
		ChannelRef:   s.ChannelRef,
		IdentityId:   s.IdentityID,
		Status:       s.Status,
		Context:      ctx,
		LastActiveAt: formatTime(s.LastActiveAt),
	}, nil
}

func sessionCloseReqFromProto(in *sessionv1.CloseReq) session.CloseReq {
	return session.CloseReq{SessionID: in.GetSessionId()}
}

func sessionSubmitReqFromProto(in *sessionv1.SubmitReq) (session.SubmitReq, error) {
	input, err := unmarshalMap(in.GetInput())
	if err != nil {
		return session.SubmitReq{}, err
	}
	return session.SubmitReq{
		SessionID: in.GetSessionId(),
		Intent:    in.GetIntent(),
		Input:     input,
	}, nil
}

func taskToProto(t session.Task) (*sessionv1.Task, error) {
	input, err := marshalMap(t.Input)
	if err != nil {
		return nil, err
	}
	result, err := marshalMap(t.Result)
	if err != nil {
		return nil, err
	}
	return &sessionv1.Task{
		Id:          t.ID,
		SessionId:   t.SessionID,
		Intent:      t.Intent,
		Status:      t.Status,
		Input:       input,
		Result:      result,
		ErrorReason: strPtrValue(t.ErrorReason),
		StartedAt:   formatTimePtr(t.StartedAt),
		FinishedAt:  formatTimePtr(t.FinishedAt),
	}, nil
}

func sessionGetTaskReqFromProto(in *sessionv1.GetTaskReq) session.GetTaskReq {
	return session.GetTaskReq{TaskID: in.GetTaskId()}
}

func taskResultToProto(r session.TaskResult) (*sessionv1.TaskResult, error) {
	result, err := marshalMap(r.Result)
	if err != nil {
		return nil, err
	}
	return &sessionv1.TaskResult{
		TaskId:      r.TaskID,
		Status:      r.Status,
		Result:      result,
		ErrorReason: r.ErrorReason,
	}, nil
}

func sessionRejectReqFromProto(in *sessionv1.RejectReq) session.RejectReq {
	return session.RejectReq{
		TaskID: in.GetTaskId(),
		Reason: in.GetReason(),
	}
}

// --- health ---

func healthReqFromProto(in *healthv1.HealthReq) health.HealthReq {
	return health.HealthReq{
		Dependency:  in.GetDependency(),
		HealthState: in.GetHealthState(),
	}
}

func dependencyStateToProto(d health.DependencyState) *healthv1.DependencyState {
	return &healthv1.DependencyState{
		Dependency:            d.Dependency,
		HealthState:           d.HealthState,
		LastSuccessfulCollect: formatTime(d.LastSuccessfulCollect),
	}
}

func platformStateToProto(p health.PlatformState) *healthv1.State {
	out := &healthv1.State{
		DegradedLevel: p.DegradedLevel,
		Dependencies:  make([]*healthv1.DependencyState, 0, len(p.Dependencies)),
	}
	for _, d := range p.Dependencies {
		out.Dependencies = append(out.Dependencies, dependencyStateToProto(d))
	}
	return out
}

func depStatesToProto(deps []health.DependencyState) *healthv1.DepStates {
	out := &healthv1.DepStates{
		Items: make([]*healthv1.DependencyState, 0, len(deps)),
	}
	for _, d := range deps {
		out.Items = append(out.Items, dependencyStateToProto(d))
	}
	return out
}

func degradationCtxToProto(c health.DegradationContext) *healthv1.DegradationCtx {
	return &healthv1.DegradationCtx{
		DegradedLevel:      c.DegradedLevel,
		Freshness:          c.Freshness.String(),
		Banner:             c.Banner,
		ForceLowConfidence: c.ForceLowConfidence,
	}
}
