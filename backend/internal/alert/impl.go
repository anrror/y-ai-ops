package alert

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const defaultBacklogLimit = 100
const defaultMaxRetries = 5

// 依赖小接口：构造注入，nil 则跳过对应步骤，避免硬依赖其他包。
type Aligner interface {
	ResolveService(ctx context.Context, source, externalID string) (string, bool)
}

type HealthProbe interface {
	DegradedLevel(ctx context.Context) string
}

type Masker interface {
	MaskMap(ctx context.Context, in map[string]any) (map[string]any, error)
}

type Auditor interface {
	Record(ctx context.Context, who, what, target string) error
}

// Service 聚合三个服务接口。
type Service interface {
	IngestService
	EnrichmentService
	DispatchService
}

// Impl 同时实现 IngestService / EnrichmentService / DispatchService。
type Impl struct {
	store   Store
	analyst Analyst
	llm     LLMClient
	aligner Aligner
	health  HealthProbe
	masker  Masker
	auditor Auditor

	sender       Sender
	backlogLimit int
	Now          func() time.Time

	rlMu sync.Mutex
	rl   *rateLimiter
}

var (
	_ IngestService     = (*Impl)(nil)
	_ EnrichmentService = (*Impl)(nil)
	_ DispatchService   = (*Impl)(nil)
)

var idCounter int64

func New(store Store, analyst Analyst, llm LLMClient, aligner Aligner, health HealthProbe, masker Masker, auditor Auditor) Service {
	return NewImpl(store, analyst, llm, aligner, health, masker, auditor)
}

// NewImpl 返回具体 *Impl，供装配层访问 Service 接口之外的 SetSender/SetBacklogLimit。
func NewImpl(store Store, analyst Analyst, llm LLMClient, aligner Aligner, health HealthProbe, masker Masker, auditor Auditor) *Impl {
	return &Impl{
		store:        store,
		analyst:      analyst,
		llm:          llm,
		aligner:      aligner,
		health:       health,
		masker:       masker,
		auditor:      auditor,
		backlogLimit: defaultBacklogLimit,
		Now:          time.Now,
	}
}

func (impl *Impl) SetSender(s Sender)    { impl.sender = s }
func (impl *Impl) SetBacklogLimit(n int) { impl.backlogLimit = n }

func (impl *Impl) now() time.Time {
	if impl.Now == nil {
		return time.Now()
	}
	return impl.Now()
}

func (impl *Impl) limiter() *rateLimiter {
	impl.rlMu.Lock()
	defer impl.rlMu.Unlock()
	if impl.rl == nil {
		impl.rl = newRateLimiter(30, 0.5, impl.now)
	}
	return impl.rl
}

// IngestAlert 接收告警（5s 内 Ack），firing 时新建或幂等更新 labels。
func (impl *Impl) IngestAlert(ctx context.Context, req AlertmanagerWebhook) (Ack, error) {
	if req.SourceFingerprint == "" {
		return Ack{}, ErrEmptyFingerprint
	}
	now := impl.now()
	if a, ok := impl.store.GetAlert(ctx, req.SourceFingerprint); ok {
		a.SourceSystem = req.SourceSystem
		a.Severity = req.Severity
		if req.Status != "" {
			a.Status = req.Status
		}
		if req.Labels != nil {
			a.Labels = req.Labels
		}
		a.LastChangeAt = now
		_ = impl.store.PutAlert(ctx, a)
		return Ack{OK: true}, nil
	}
	status := req.Status
	if status == "" {
		status = StatusFiring
	}
	_ = impl.store.PutAlert(ctx, Alert{
		SourceFingerprint: req.SourceFingerprint,
		SourceSystem:      req.SourceSystem,
		Status:            status,
		Severity:          req.Severity,
		Labels:            req.Labels,
		FirstSeenAt:       now,
		LastChangeAt:      now,
	})
	return Ack{OK: true}, nil
}

// ResolveAlert firing -> resolved。
func (impl *Impl) ResolveAlert(ctx context.Context, req ResolveReq) (Ack, error) {
	a, ok := impl.store.GetAlert(ctx, req.SourceFingerprint)
	if !ok {
		return Ack{}, ErrNotFound
	}
	a.Status = StatusResolved
	a.LastChangeAt = impl.now()
	_ = impl.store.PutAlert(ctx, a)
	return Ack{OK: true}, nil
}

// Enrich 规则前置 + LLM 分析，同事务写 enrichment + dispatch(outbox)。
func (impl *Impl) Enrich(ctx context.Context, req EnrichReq) (Enrichment, error) {
	a, ok := impl.store.GetAlert(ctx, req.SourceFingerprint)
	if !ok {
		return Enrichment{}, ErrNotFound
	}

	// 对齐 service_id（仅当未对齐且 aligner 命中）。
	aligned := false
	if a.ServiceID == nil && impl.aligner != nil {
		if svc := serviceNameFromLabels(a.Labels); svc != "" {
			if id, hit := impl.aligner.ResolveService(ctx, a.SourceSystem, svc); hit && id != "" {
				a.ServiceID = &id
				aligned = true
			}
		}
	}

	in := AnalysisInput{Labels: a.Labels, Severity: a.Severity}
	if a.ServiceID != nil {
		in.ServiceID = *a.ServiceID
	}

	// 规则前置 -> LLM -> 降级。
	concl, degraded, err := impl.analyze(ctx, in)
	if err != nil {
		return Enrichment{}, err
	}

	// health severe 联动：置信度强制 <= 0.3。
	healthLevel := DegradedNormal
	if impl.health != nil {
		healthLevel = impl.health.DegradedLevel(ctx)
		if healthLevel == DegradedSevere && concl.Confidence > 0.3 {
			concl.Confidence = 0.3
		}
	}

	// 对 Evidence/Provenance 脱敏。
	if impl.masker != nil {
		if concl.Evidence != nil {
			m, err := impl.masker.MaskMap(ctx, concl.Evidence)
			if err != nil {
				return Enrichment{}, err
			}
			concl.Evidence = m
		}
		if concl.Provenance != nil {
			m, err := impl.masker.MaskMap(ctx, concl.Provenance)
			if err != nil {
				return Enrichment{}, err
			}
			concl.Provenance = m
		}
	}

	enrichment := Enrichment{
		ID:                genID("enr"),
		SourceFingerprint: a.SourceFingerprint,
		Conclusion:        conclusionToMap(concl),
		Provenance:        provenanceToMap(concl, degraded),
		DegradedLevel:     healthLevel,
		CreatedAt:         impl.now(),
	}

	dispatch := Dispatch{
		ID:                genID("dsp"),
		SourceFingerprint: a.SourceFingerprint,
		WindowStart:       impl.now().Truncate(time.Minute),
		Status:            DispatchPending,
		ConclusionID:      &enrichment.ID,
		SeverityLevel:     severityLevel(a.Severity),
	}

	if aligned {
		_ = impl.store.PutAlert(ctx, a)
	}
	if err := impl.store.CommitEnrichment(ctx, a.SourceFingerprint, enrichment, dispatch); err != nil {
		return Enrichment{}, err
	}

	if impl.auditor != nil {
		// 审计为尽力而为埋点：失败不回滚已提交的富化结论。
		_ = impl.auditor.Record(ctx, "system", "enrich", a.SourceFingerprint)
	}
	return enrichment, nil
}

// analyze 规则命中 -> 结论；未命中 -> llm -> 降级结论。
func (impl *Impl) analyze(ctx context.Context, in AnalysisInput) (Conclusion, bool, error) {
	if impl.analyst != nil {
		c, err := impl.analyst.Analyze(ctx, in)
		if err == nil {
			return c, false, nil
		}
		if !errors.Is(err, ErrNoRuleMatch) {
			return Conclusion{}, false, err
		}
	}
	c, degraded := impl.llmOrDegraded(ctx, in)
	return c, degraded, nil
}

// llmOrDegraded 未命中规则时：有 llm 用 llm 文本，否则生成降级结论。
func (impl *Impl) llmOrDegraded(ctx context.Context, in AnalysisInput) (Conclusion, bool) {
	if impl.llm != nil {
		if text, err := impl.llm.Complete(ctx, buildPrompt(in)); err == nil && text != "" {
			return Conclusion{RootCause: text, Confidence: 0.6}, false
		}
	}
	return Conclusion{
		RootCause:  "规则未覆盖，LLM 未接入，仅输出规则降级摘要",
		Confidence: 0.3,
		Evidence:   labelsSummary(in.Labels),
	}, true
}

// Feedback 一次性 👍/👎 埋点。
func (impl *Impl) Feedback(ctx context.Context, req FeedbackReq) (Ack, error) {
	if req.SourceFingerprint == "" {
		return Ack{}, ErrEmptyFingerprint
	}
	_ = impl.store.RecordFeedback(ctx, Feedback{
		SourceFingerprint: req.SourceFingerprint,
		Useful:            req.Useful,
		At:                impl.now(),
	})
	return Ack{OK: true}, nil
}

func conclusionToMap(c Conclusion) map[string]any {
	m := map[string]any{
		"root_cause": c.RootCause,
		"confidence": c.Confidence,
	}
	if c.Evidence != nil {
		m["evidence"] = c.Evidence
	}
	return m
}

func provenanceToMap(c Conclusion, degraded bool) map[string]any {
	m := make(map[string]any)
	for k, v := range c.Provenance {
		m[k] = v
	}
	if degraded {
		m["degraded"] = true
	}
	return m
}

func severityLevel(severity string) int {
	switch strings.ToLower(severity) {
	case "critical":
		return 3
	case "warning":
		return 2
	default:
		return 1
	}
}

func serviceNameFromLabels(labels map[string]any) string {
	for _, k := range []string{"service", "service_name", "app"} {
		if v, ok := labels[k]; ok {
			if s, ok := v.(string); ok && s != "" {
				return s
			}
		}
	}
	return ""
}

func labelsSummary(labels map[string]any) map[string]any {
	out := make(map[string]any, len(labels))
	for k, v := range labels {
		out[k] = v
	}
	return out
}

func buildPrompt(in AnalysisInput) string {
	keys := make([]string, 0, len(in.Labels))
	for k := range in.Labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("分析以下告警：\n")
	fmt.Fprintf(&b, "severity=%s\n", in.Severity)
	for _, k := range keys {
		fmt.Fprintf(&b, "%s=%v\n", k, in.Labels[k])
	}
	return b.String()
}

func genID(prefix string) string {
	return fmt.Sprintf("%s-%d", prefix, atomic.AddInt64(&idCounter, 1))
}

// Tick 执行一次后台调度：对 firing 未富化的告警 Enrich，然后消费 outbox
// 投递 pending 条目（方案 7.2.5 时序的自治触发）。返回富化数与投递摘要。
// 单条 Enrich 失败不中断整体调度（告警洪峰时继续处理其余告警）。
func (impl *Impl) Tick(ctx context.Context) (enriched int, summary DispatchSummary, err error) {
	firing, err := impl.store.ListFiringUnenriched(ctx)
	if err != nil {
		return 0, DispatchSummary{}, err
	}
	for _, a := range firing {
		if _, e := impl.Enrich(ctx, EnrichReq{SourceFingerprint: a.SourceFingerprint}); e != nil {
			continue // 幂等冲突/单条失败不阻断整体。
		}
		enriched++
	}
	summary, err = impl.DispatchPending(ctx)
	return enriched, summary, err
}

// RunScheduler 启动后台调度循环，周期 interval；ctx 取消即停止。
// 返回 stop 函数供优雅关闭。
func (impl *Impl) RunScheduler(ctx context.Context, interval time.Duration) (stop func()) {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	ticker := time.NewTicker(interval)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				impl.tickSafely(ctx)
			}
		}
	}()
	return func() {
		ticker.Stop()
		select {
		case <-done:
		default:
		}
	}
}

// tickSafely 执行 Tick 并吞掉内部错误（调度循环不允许中断）；错误留痕日志，
// 避免接入 pgstore 后真实 DB 故障被静默。
func (impl *Impl) tickSafely(ctx context.Context) {
	_, _, err := impl.Tick(ctx)
	if err != nil {
		log.Printf("alert scheduler tick: %v", err)
	}
}
