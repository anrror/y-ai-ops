package alert

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

// ---- fakes ----

type fakeLLM struct {
	text   string
	err    error
	called int
}

func (f *fakeLLM) Complete(_ context.Context, _ string) (string, error) {
	f.called++
	if f.err != nil {
		return "", f.err
	}
	return f.text, nil
}

type fakeAligner struct {
	serviceID string
	hit       bool
	called    int
}

func (f *fakeAligner) ResolveService(_ context.Context, _, _ string) (string, bool) {
	f.called++
	return f.serviceID, f.hit
}

type fakeHealth struct{ level string }

func (f *fakeHealth) DegradedLevel(_ context.Context) string { return f.level }

type fakeMasker struct{ called int }

func (f *fakeMasker) MaskMap(_ context.Context, in map[string]any) (map[string]any, error) {
	f.called++
	out := make(map[string]any, len(in)+1)
	for k, v := range in {
		out[k] = v
	}
	out["masked"] = true
	return out, nil
}

type fakeAuditor struct{ calls []string }

func (f *fakeAuditor) Record(_ context.Context, who, what, target string) error {
	f.calls = append(f.calls, who+"/"+what+"/"+target)
	return nil
}

type fakeSender struct {
	err   error
	calls []Dispatch
}

func (f *fakeSender) Send(_ context.Context, d Dispatch) error {
	f.calls = append(f.calls, d)
	return f.err
}

// ---- helpers ----

func mk(store Store, analyst Analyst, llm LLMClient, aligner Aligner, health HealthProbe, masker Masker, auditor Auditor) *Impl {
	return New(store, analyst, llm, aligner, health, masker, auditor).(*Impl)
}

func fixedNow() func() time.Time {
	fixed := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	return func() time.Time { return fixed }
}

// testClock 是可控时钟，用于验证指数退避的时间门控。
type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *testClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *testClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func newTestClock() *testClock {
	return &testClock{t: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
}

func seedAlert(s Store, fp string, labels map[string]any) {
	if err := s.PutAlert(context.Background(), Alert{
		SourceFingerprint: fp,
		SourceSystem:      "alertmanager",
		Status:            StatusFiring,
		Severity:          "critical",
		Labels:            labels,
	}); err != nil {
		panic(err)
	}
}

// ---- IngestAlert ----

func TestIngestAlertWritesAndAck(t *testing.T) {
	s := NewMemoryStore()
	impl := mk(s, nil, nil, nil, nil, nil, nil)
	req := AlertmanagerWebhook{
		SourceFingerprint: "fp-1",
		SourceSystem:      "alertmanager",
		Status:            "firing",
		Severity:          "critical",
		Labels:            map[string]any{"service": "checkout", "cluster": "prod"},
	}
	ack, err := impl.IngestAlert(context.Background(), req)
	if err != nil {
		t.Fatalf("IngestAlert: %v", err)
	}
	if !ack.OK {
		t.Fatalf("expected OK ack, got %+v", ack)
	}
	got, ok := s.GetAlert(context.Background(), "fp-1")
	if !ok {
		t.Fatal("alert not written")
	}
	if got.SourceFingerprint != "fp-1" || got.Status != StatusFiring {
		t.Fatalf("unexpected alert: %+v", got)
	}
	if got.Labels["service"] != "checkout" {
		t.Fatalf("labels not stored: %+v", got.Labels)
	}
	if got.FirstSeenAt.IsZero() || got.LastChangeAt.IsZero() {
		t.Fatal("timestamps not set")
	}
}

func TestIngestAlertEmptyFingerprint(t *testing.T) {
	s := NewMemoryStore()
	impl := mk(s, nil, nil, nil, nil, nil, nil)
	_, err := impl.IngestAlert(context.Background(), AlertmanagerWebhook{})
	if !errors.Is(err, ErrEmptyFingerprint) {
		t.Fatalf("expected ErrEmptyFingerprint, got %v", err)
	}
}

func TestIngestAlertIdempotentUpdate(t *testing.T) {
	s := NewMemoryStore()
	impl := mk(s, nil, nil, nil, nil, nil, nil)
	impl.IngestAlert(context.Background(), AlertmanagerWebhook{
		SourceFingerprint: "fp-1", SourceSystem: "alertmanager", Severity: "warning",
		Labels: map[string]any{"service": "a"},
	})
	a1, _ := s.GetAlert(context.Background(), "fp-1")

	impl.IngestAlert(context.Background(), AlertmanagerWebhook{
		SourceFingerprint: "fp-1", SourceSystem: "alertmanager", Severity: "critical",
		Labels: map[string]any{"service": "b"},
	})
	a2, ok := s.GetAlert(context.Background(), "fp-1")
	if !ok {
		t.Fatal("missing alert")
	}
	if a2.Labels["service"] != "b" {
		t.Fatalf("labels not updated: %+v", a2.Labels)
	}
	if !a2.FirstSeenAt.Equal(a1.FirstSeenAt) {
		t.Fatal("first_seen should stay stable on idempotent update")
	}
	if a2.Severity != "critical" {
		t.Fatalf("severity not updated: %+v", a2.Severity)
	}
}

// ---- ResolveAlert ----

func TestResolveAlertFiringToResolved(t *testing.T) {
	s := NewMemoryStore()
	impl := mk(s, nil, nil, nil, nil, nil, nil)
	impl.IngestAlert(context.Background(), AlertmanagerWebhook{SourceFingerprint: "fp-1", SourceSystem: "alertmanager"})
	ack, err := impl.ResolveAlert(context.Background(), ResolveReq{SourceFingerprint: "fp-1"})
	if err != nil {
		t.Fatalf("ResolveAlert: %v", err)
	}
	if !ack.OK {
		t.Fatalf("expected OK ack, got %+v", ack)
	}
	a, _ := s.GetAlert(context.Background(), "fp-1")
	if a.Status != StatusResolved {
		t.Fatalf("expected resolved, got %+v", a)
	}
}

func TestResolveAlertNotFound(t *testing.T) {
	s := NewMemoryStore()
	impl := mk(s, nil, nil, nil, nil, nil, nil)
	_, err := impl.ResolveAlert(context.Background(), ResolveReq{SourceFingerprint: "nope"})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

// ---- Enrich ----

func TestEnrichRuleHit(t *testing.T) {
	s := NewMemoryStore()
	seedAlert(s, "fp-1", map[string]any{"service": "checkout"})
	re := NewRuleEngine()
	re.RegisterRule("known", func(l map[string]any) bool { return l["service"] == "checkout" },
		Conclusion{RootCause: "磁盘满", Confidence: 0.9})
	llm := &fakeLLM{text: "LLM_TEXT"}
	impl := mk(s, re, llm, nil, nil, nil, nil)

	enr, err := impl.Enrich(context.Background(), EnrichReq{SourceFingerprint: "fp-1"})
	if err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	if enr.Conclusion["root_cause"] != "磁盘满" {
		t.Fatalf("rule conclusion not used: %+v", enr.Conclusion)
	}
	if llm.called != 0 {
		t.Fatalf("llm must not be called on rule hit, called=%d", llm.called)
	}
}

func TestEnrichLLMFallback(t *testing.T) {
	s := NewMemoryStore()
	seedAlert(s, "fp-1", map[string]any{"service": "checkout"})
	re := NewRuleEngine() // no rules registered
	llm := &fakeLLM{text: "LLM_ROOT_CAUSE"}
	impl := mk(s, re, llm, nil, nil, nil, nil)

	enr, err := impl.Enrich(context.Background(), EnrichReq{SourceFingerprint: "fp-1"})
	if err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	if enr.Conclusion["root_cause"] != "LLM_ROOT_CAUSE" {
		t.Fatalf("llm text not used: %+v", enr.Conclusion)
	}
	if llm.called != 1 {
		t.Fatalf("expected 1 llm call, got %d", llm.called)
	}
}

func TestEnrichDegradedNoLLM(t *testing.T) {
	s := NewMemoryStore()
	seedAlert(s, "fp-1", map[string]any{"service": "checkout"})
	impl := mk(s, NewRuleEngine(), nil, nil, nil, nil, nil) // no rules, no llm

	enr, err := impl.Enrich(context.Background(), EnrichReq{SourceFingerprint: "fp-1"})
	if err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	if enr.Conclusion["root_cause"] != "规则未覆盖，LLM 未接入，仅输出规则降级摘要" {
		t.Fatalf("unexpected degraded root cause: %+v", enr.Conclusion)
	}
	if conf, ok := enr.Conclusion["confidence"].(float64); !ok || conf != 0.3 {
		t.Fatalf("expected confidence 0.3, got %v", enr.Conclusion["confidence"])
	}
	if enr.Provenance["degraded"] != true {
		t.Fatalf("expected degraded:true in provenance, got %+v", enr.Provenance)
	}
}

func TestEnrichHealthSevereCapsConfidence(t *testing.T) {
	s := NewMemoryStore()
	seedAlert(s, "fp-1", map[string]any{"service": "checkout"})
	re := NewRuleEngine()
	re.RegisterRule("known", func(l map[string]any) bool { return true }, Conclusion{RootCause: "x", Confidence: 0.9})
	impl := mk(s, re, nil, nil, &fakeHealth{level: DegradedSevere}, nil, nil)

	enr, err := impl.Enrich(context.Background(), EnrichReq{SourceFingerprint: "fp-1"})
	if err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	if conf := enr.Conclusion["confidence"].(float64); conf > 0.3 {
		t.Fatalf("expected confidence capped to <=0.3, got %v", conf)
	}
	if enr.DegradedLevel != DegradedSevere {
		t.Fatalf("expected DegradedLevel severe, got %v", enr.DegradedLevel)
	}
}

func TestEnrichIdempotencyConflict(t *testing.T) {
	s := NewMemoryStore()
	seedAlert(s, "fp-1", map[string]any{})
	impl := mk(s, NewRuleEngine(), nil, nil, nil, nil, nil)
	impl.Now = fixedNow()

	if _, err := impl.Enrich(context.Background(), EnrichReq{SourceFingerprint: "fp-1"}); err != nil {
		t.Fatalf("first enrich: %v", err)
	}
	_, err := impl.Enrich(context.Background(), EnrichReq{SourceFingerprint: "fp-1"})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict on same window, got %v", err)
	}
}

func TestEnrichAlignerFillsServiceID(t *testing.T) {
	s := NewMemoryStore()
	seedAlert(s, "fp-1", map[string]any{"service": "checkout"})
	al := &fakeAligner{serviceID: "svc-123", hit: true}
	impl := mk(s, NewRuleEngine(), nil, al, nil, nil, nil)

	if _, err := impl.Enrich(context.Background(), EnrichReq{SourceFingerprint: "fp-1"}); err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	a, _ := s.GetAlert(context.Background(), "fp-1")
	if a.ServiceID == nil || *a.ServiceID != "svc-123" {
		t.Fatalf("expected ServiceID filled, got %v", a.ServiceID)
	}
}

func TestEnrichAuditorRecords(t *testing.T) {
	s := NewMemoryStore()
	seedAlert(s, "fp-1", map[string]any{})
	aud := &fakeAuditor{}
	impl := mk(s, NewRuleEngine(), nil, nil, nil, nil, aud)

	if _, err := impl.Enrich(context.Background(), EnrichReq{SourceFingerprint: "fp-1"}); err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	if len(aud.calls) != 1 || aud.calls[0] != "system/enrich/fp-1" {
		t.Fatalf("unexpected audit calls: %v", aud.calls)
	}
}

func TestEnrichMaskerMasksEvidence(t *testing.T) {
	s := NewMemoryStore()
	seedAlert(s, "fp-1", map[string]any{"password": "secret"})
	m := &fakeMasker{}
	impl := mk(s, NewRuleEngine(), nil, nil, nil, m, nil)

	enr, err := impl.Enrich(context.Background(), EnrichReq{SourceFingerprint: "fp-1"})
	if err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	ev, ok := enr.Conclusion["evidence"].(map[string]any)
	if !ok {
		t.Fatalf("evidence missing: %+v", enr.Conclusion)
	}
	if ev["masked"] != true {
		t.Fatalf("expected masked evidence, got %+v", ev)
	}
}

// ---- CommitEnrichment atomicity ----

func TestCommitEnrichmentAtomicNoHalfWrite(t *testing.T) {
	s := NewMemoryStore()
	fp := "fp-1"
	win := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	if err := s.CommitEnrichment(context.Background(), fp, Enrichment{ID: "e1", SourceFingerprint: fp},
		Dispatch{ID: "d1", SourceFingerprint: fp, WindowStart: win, Status: DispatchPending}); err != nil {
		t.Fatalf("first commit: %v", err)
	}

	err := s.CommitEnrichment(context.Background(), fp, Enrichment{ID: "e2", SourceFingerprint: fp},
		Dispatch{ID: "d2", SourceFingerprint: fp, WindowStart: win, Status: DispatchPending})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict, got %v", err)
	}
	if _, ok := s.GetEnrichment(context.Background(), "e2"); ok {
		t.Fatal("enrichment e2 must not be written on conflict")
	}
	if _, ok := s.GetDispatch(context.Background(), "d2"); ok {
		t.Fatal("dispatch d2 must not be written on conflict")
	}
}

// ---- Dispatch ----

func TestDispatchTokenBucketLimit(t *testing.T) {
	s := NewMemoryStore()
	impl := mk(s, NewRuleEngine(), nil, nil, nil, nil, nil)
	impl.Now = fixedNow()
	sender := &fakeSender{}
	impl.SetSender(sender)

	for i := 0; i < 40; i++ {
		if err := s.PutDispatch(context.Background(), Dispatch{
			ID: fmt.Sprintf("d-%d", i), SourceFingerprint: fmt.Sprintf("fp-%d", i),
			WindowStart: fixedNow()(), Status: DispatchPending, SeverityLevel: 1,
		}); err != nil {
			t.Fatalf("PutDispatch: %v", err)
		}
	}

	summary, err := impl.DispatchPending(context.Background())
	if err != nil {
		t.Fatalf("DispatchPending: %v", err)
	}
	if summary.Sent != 30 {
		t.Fatalf("expected 30 sent (rate limited), got %+v", summary)
	}
	if len(sender.calls) != 30 {
		t.Fatalf("expected 30 sender calls, got %d", len(sender.calls))
	}
	remaining, _ := s.ListPendingDispatch(context.Background())
	if len(remaining) != 10 {
		t.Fatalf("expected 10 remaining pending, got %d", len(remaining))
	}
}

func TestDispatchFailureRetry(t *testing.T) {
	s := NewMemoryStore()
	impl := mk(s, NewRuleEngine(), nil, nil, nil, nil, nil)
	clk := newTestClock()
	impl.Now = clk.now
	s.Now = clk.now
	impl.SetSender(&fakeSender{err: errors.New("send failed")})

	if err := s.PutDispatch(context.Background(), Dispatch{
		ID: "d-1", SourceFingerprint: "fp-1", WindowStart: clk.now(),
		Status: DispatchPending, SeverityLevel: 2,
	}); err != nil {
		t.Fatalf("PutDispatch: %v", err)
	}

	res, err := impl.Dispatch(context.Background(), DispatchReq{DispatchID: "d-1"})
	if err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if res.Status != DispatchPending || res.RetryCount != 1 {
		t.Fatalf("expected pending retry=1, got %+v", res)
	}
	d, _ := s.GetDispatch(context.Background(), "d-1")
	if d.Status != DispatchPending || d.RetryCount != 1 {
		t.Fatalf("store not updated: %+v", d)
	}
	// 未到重试时间：ListPendingDispatch 不应返回该条目。
	pending, err := s.ListPendingDispatch(context.Background())
	if err != nil {
		t.Fatalf("ListPendingDispatch: %v", err)
	}
	if len(pending) != 0 {
		t.Fatalf("entry must not be returned before next_retry, got %d", len(pending))
	}
	// 推进到重试时间后应返回。
	clk.advance(2 * time.Second)
	pending, _ = s.ListPendingDispatch(context.Background())
	if len(pending) != 1 {
		t.Fatalf("entry must be returned after next_retry, got %d", len(pending))
	}
}

func TestDispatchFailureExceedsMaxRetries(t *testing.T) {
	s := NewMemoryStore()
	impl := mk(s, NewRuleEngine(), nil, nil, nil, nil, nil)
	clk := newTestClock()
	impl.Now = clk.now
	s.Now = clk.now
	impl.SetSender(&fakeSender{err: errors.New("send failed")})

	if err := s.PutDispatch(context.Background(), Dispatch{
		ID: "d-1", SourceFingerprint: "fp-1", WindowStart: clk.now(),
		Status: DispatchPending, SeverityLevel: 2,
	}); err != nil {
		t.Fatalf("PutDispatch: %v", err)
	}

	// 上限 5：第 6 次失败应置 failed（不再重试）。
	for i := 0; i < 6; i++ {
		if _, err := impl.Dispatch(context.Background(), DispatchReq{DispatchID: "d-1"}); err != nil {
			t.Fatalf("Dispatch#%d: %v", i+1, err)
		}
	}
	d, _ := s.GetDispatch(context.Background(), "d-1")
	if d.Status != DispatchFailed || d.RetryCount != 6 {
		t.Fatalf("expected failed retry=6 after exceeding max, got %+v", d)
	}
	pending, _ := s.ListPendingDispatch(context.Background())
	if len(pending) != 0 {
		t.Fatalf("failed entry must not be pending, got %d", len(pending))
	}
}

func TestDispatchSuccessResetsRetryCount(t *testing.T) {
	s := NewMemoryStore()
	impl := mk(s, NewRuleEngine(), nil, nil, nil, nil, nil)
	clk := newTestClock()
	impl.Now = clk.now
	s.Now = clk.now
	sender := &fakeSender{err: errors.New("send failed")}
	impl.SetSender(sender)

	if err := s.PutDispatch(context.Background(), Dispatch{
		ID: "d-1", SourceFingerprint: "fp-1", WindowStart: clk.now(),
		Status: DispatchPending, SeverityLevel: 2,
	}); err != nil {
		t.Fatalf("PutDispatch: %v", err)
	}

	if _, err := impl.Dispatch(context.Background(), DispatchReq{DispatchID: "d-1"}); err != nil {
		t.Fatalf("first Dispatch: %v", err)
	}
	// 改为成功投递，验证成功清零重试计数。
	sender.err = nil
	if _, err := impl.Dispatch(context.Background(), DispatchReq{DispatchID: "d-1"}); err != nil {
		t.Fatalf("second Dispatch: %v", err)
	}
	d, _ := s.GetDispatch(context.Background(), "d-1")
	if d.Status != DispatchSent || d.RetryCount != 0 {
		t.Fatalf("expected sent retry=0, got %+v", d)
	}
	if d.DeliveredAt == nil {
		t.Fatal("DeliveredAt must be set on success")
	}
}

func TestDispatchIdempotentOnce(t *testing.T) {
	s := NewMemoryStore()
	impl := mk(s, NewRuleEngine(), nil, nil, nil, nil, nil)
	impl.Now = fixedNow()
	sender := &fakeSender{}
	impl.SetSender(sender)

	if err := s.PutDispatch(context.Background(), Dispatch{
		ID: "d-1", SourceFingerprint: "fp-1", WindowStart: fixedNow()(),
		Status: DispatchPending, SeverityLevel: 2,
	}); err != nil {
		t.Fatalf("PutDispatch: %v", err)
	}

	if _, err := impl.DispatchPending(context.Background()); err != nil {
		t.Fatalf("first DispatchPending: %v", err)
	}
	if _, err := impl.DispatchPending(context.Background()); err != nil {
		t.Fatalf("second DispatchPending: %v", err)
	}
	if len(sender.calls) != 1 {
		t.Fatalf("same key must be delivered once, got %d calls", len(sender.calls))
	}
}

func TestDispatchBacklogSuppression(t *testing.T) {
	s := NewMemoryStore()
	impl := mk(s, NewRuleEngine(), nil, nil, nil, nil, nil)
	impl.Now = fixedNow()
	sender := &fakeSender{}
	impl.SetSender(sender)
	impl.SetBacklogLimit(2)

	for i := 0; i < 5; i++ {
		if err := s.PutDispatch(context.Background(), Dispatch{
			ID: fmt.Sprintf("d-%d", i), SourceFingerprint: fmt.Sprintf("fp-%d", i),
			WindowStart: fixedNow()(), Status: DispatchPending, SeverityLevel: 1,
		}); err != nil {
			t.Fatalf("PutDispatch: %v", err)
		}
	}

	summary, err := impl.DispatchPending(context.Background())
	if err != nil {
		t.Fatalf("DispatchPending: %v", err)
	}
	if summary.Suppressed != 3 {
		t.Fatalf("expected 3 suppressed, got %+v", summary)
	}
	if summary.Message == "" {
		t.Fatal("expected summary message on backlog suppression")
	}
	if summary.Sent != 2 {
		t.Fatalf("expected 2 sent, got %+v", summary)
	}
}

// ---- ClassifyField / CanBroadcast ----

func TestClassifyField(t *testing.T) {
	cases := []struct {
		key  string
		want string
	}{
		{"password", LevelP3},
		{"api_key", LevelP3},
		{"auth_token", LevelP3},
		{"config_value", LevelP2},
		{"sql", LevelP2},
		{"code", LevelP2},
		{"root_cause", LevelP1},
		{"evidence", LevelP1},
		{"confidence", LevelP1},
		{"cluster", LevelP0},
		{"namespace", LevelP0},
	}
	for _, c := range cases {
		if got := ClassifyField(c.key, "some-value"); got != c.want {
			t.Errorf("ClassifyField(%q) = %s, want %s", c.key, got, c.want)
		}
	}
}

func TestCanBroadcast(t *testing.T) {
	cases := []struct {
		level string
		want  bool
	}{
		{LevelP0, true},
		{LevelP1, true},
		{LevelP2, false},
		{LevelP3, false},
		{"unknown", false},
	}
	for _, c := range cases {
		if got := CanBroadcast(c.level); got != c.want {
			t.Errorf("CanBroadcast(%q) = %v, want %v", c.level, got, c.want)
		}
	}
}

// ---- Feedback ----

func TestFeedback(t *testing.T) {
	s := NewMemoryStore()
	impl := mk(s, NewRuleEngine(), nil, nil, nil, nil, nil)

	ack, err := impl.Feedback(context.Background(), FeedbackReq{SourceFingerprint: "fp-1", Useful: true})
	if err != nil || !ack.OK {
		t.Fatalf("Feedback: ack=%+v err=%v", ack, err)
	}
	fbs := s.ListFeedback(context.Background())
	if len(fbs) != 1 || fbs[0].SourceFingerprint != "fp-1" || !fbs[0].Useful {
		t.Fatalf("feedback not recorded: %+v", fbs)
	}
}

func TestFeedbackEmptyFingerprint(t *testing.T) {
	s := NewMemoryStore()
	impl := mk(s, NewRuleEngine(), nil, nil, nil, nil, nil)
	_, err := impl.Feedback(context.Background(), FeedbackReq{})
	if !errors.Is(err, ErrEmptyFingerprint) {
		t.Fatalf("expected ErrEmptyFingerprint, got %v", err)
	}
}

// ---- Tick（后台调度：自动 Enrich + 投递）----

func TestTickEnrichesAndDispatches(t *testing.T) {
	s := NewMemoryStore()
	impl := mk(s, NewRuleEngine(), nil, nil, nil, nil, nil)

	// 种子一条 firing 告警。
	seedAlert(s, "fp-1", map[string]any{"service": "order", "severity": "critical"})

	enriched, summary, err := impl.Tick(context.Background())
	if err != nil {
		t.Fatalf("Tick: %v", err)
	}
	if enriched != 1 {
		t.Fatalf("enriched = %d, want 1", enriched)
	}
	if summary.Sent != 1 {
		t.Fatalf("summary.Sent = %d, want 1", summary.Sent)
	}

	// 再次 Tick：已富化，不应重复富化（幂等）。
	enriched2, _, err := impl.Tick(context.Background())
	if err != nil {
		t.Fatalf("Tick2: %v", err)
	}
	if enriched2 != 0 {
		t.Fatalf("second enriched = %d, want 0（幂等）", enriched2)
	}
}

func TestTickSkipsResolved(t *testing.T) {
	s := NewMemoryStore()
	impl := mk(s, NewRuleEngine(), nil, nil, nil, nil, nil)

	seedAlert(s, "fp-1", nil)
	// 直接置为 resolved。
	a, _ := s.GetAlert(context.Background(), "fp-1")
	a.Status = StatusResolved
	_ = s.PutAlert(context.Background(), a)

	enriched, _, err := impl.Tick(context.Background())
	if err != nil {
		t.Fatalf("Tick: %v", err)
	}
	if enriched != 0 {
		t.Fatalf("enriched = %d, want 0（resolved 不富化）", enriched)
	}
}
