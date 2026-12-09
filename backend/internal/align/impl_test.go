package align

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestNormalizeName(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"My-Service", "myservice"},
		{"my_service", "myservice"},
		{"My Service", "myservice"},
		{"Order_Service-API", "orderserviceapi"},
		{"  Foo\tBar\nBaz  ", "foobarbaz"},
		{"AlreadyNormal", "alreadynormal"},
		{"A-B_c d", "abcd"},
	}
	for _, c := range cases {
		if got := NormalizeName(c.in); got != c.want {
			t.Errorf("NormalizeName(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestBlockingKeyIncludesTenantAndNamespace(t *testing.T) {
	a := blockingKey("tenant-a", "ns-1", "Order-Service")
	b := blockingKey("tenant-a", "ns-2", "Order-Service") // 跨 namespace
	c := blockingKey("tenant-b", "ns-1", "Order-Service") // 跨 tenant
	if a == b {
		t.Fatalf("blockingKey must differ across namespace: %q == %q", a, b)
	}
	if a == c {
		t.Fatalf("blockingKey must differ across tenant: %q == %q", a, c)
	}
	// 同一 (tenant, namespace, normalized name) 收敛到同一键。
	d := blockingKey("tenant-a", "ns-1", "order_service")
	if a != d {
		t.Fatalf("blockingKey must normalize name: %q != %q", a, d)
	}
}

func TestMatchExplicitAuto(t *testing.T) {
	res := MatchCandidate("t1", "ns-1", map[string]any{"aiops/nacos-services": "order-svc"}, "whatever", "other")
	if res.Confidence != ConfidenceExplicit {
		t.Fatalf("confidence = %v, want %v", res.Confidence, ConfidenceExplicit)
	}
	if res.MatchRule != RuleExplicit {
		t.Fatalf("match_rule = %q, want %q", res.MatchRule, RuleExplicit)
	}
	if !res.AutoApply {
		t.Fatal("AutoApply = false, want true")
	}
	if res.Pending || res.Discarded {
		t.Fatalf("Pending/Discarded = %v/%v, want false/false", res.Pending, res.Discarded)
	}
}

func TestMatchNamingPending(t *testing.T) {
	res := MatchCandidate("t1", "ns-1", map[string]any{"app.kubernetes.io/name": "order-svc"}, "whatever", "other")
	if res.Confidence != ConfidenceNaming {
		t.Fatalf("confidence = %v, want %v", res.Confidence, ConfidenceNaming)
	}
	if res.MatchRule != RuleNaming {
		t.Fatalf("match_rule = %q, want %q", res.MatchRule, RuleNaming)
	}
	if res.AutoApply {
		t.Fatal("AutoApply = true, want false")
	}
	if !res.Pending {
		t.Fatal("Pending = false, want true")
	}
}

func TestMatchHeuristicSameNamePending(t *testing.T) {
	res := MatchCandidate("t1", "ns-1", map[string]any{"tenant": "t1", "namespace": "ns-1"}, "order-service", "orderservice")
	if res.MatchRule != RuleHeuristic {
		t.Fatalf("match_rule = %q, want %q", res.MatchRule, RuleHeuristic)
	}
	if res.Confidence < ConfidenceMin || res.Confidence >= ConfidenceAuto {
		t.Fatalf("confidence = %v, want in [%v, %v)", res.Confidence, ConfidenceMin, ConfidenceAuto)
	}
	if !res.Pending || res.Discarded {
		t.Fatalf("Pending/Discarded = %v/%v, want true/false", res.Pending, res.Discarded)
	}
}

func TestMatchHeuristicDifferentDiscarded(t *testing.T) {
	res := MatchCandidate("t1", "ns-1", map[string]any{"tenant": "t1", "namespace": "ns-1"}, "order-service", "payment-service")
	if res.Confidence >= ConfidenceMin {
		t.Fatalf("confidence = %v, want < %v", res.Confidence, ConfidenceMin)
	}
	if !res.Discarded {
		t.Fatal("Discarded = false, want true")
	}
	if res.Pending || res.AutoApply {
		t.Fatalf("Pending/AutoApply = %v/%v, want false/false", res.Pending, res.AutoApply)
	}
}

func TestMatchHeuristicCrossNamespaceDiscarded(t *testing.T) {
	res := MatchCandidate("t1", "ns-1", map[string]any{"tenant": "t1", "namespace": "ns-2"}, "order-service", "orderservice")
	if !res.Discarded {
		t.Fatalf("cross-namespace candidate must be Discarded, got Discarded=%v Confidence=%v", res.Discarded, res.Confidence)
	}
	if res.Pending || res.AutoApply {
		t.Fatalf("Pending/AutoApply = %v/%v, want false/false", res.Pending, res.AutoApply)
	}
}

func TestMatchHeuristicCrossTenantDiscarded(t *testing.T) {
	res := MatchCandidate("t1", "ns-1", map[string]any{"tenant": "t2", "namespace": "ns-1"}, "order-service", "orderservice")
	if !res.Discarded {
		t.Fatalf("cross-tenant candidate must be Discarded, got Discarded=%v", res.Discarded)
	}
}

func TestMatchHeuristicMissingTenantNamespaceDiscarded(t *testing.T) {
	res := MatchCandidate("t1", "ns-1", map[string]any{}, "order-service", "orderservice")
	if !res.Discarded {
		t.Fatalf("candidate without tenant/namespace must be Discarded (cannot determine), got Discarded=%v", res.Discarded)
	}
}

func TestMatchHeuristicSameNamespaceHit(t *testing.T) {
	res := MatchCandidate("t1", "ns-1", map[string]any{"tenant": "t1", "namespace": "ns-1"}, "order-service", "orderservice")
	if res.Discarded {
		t.Fatalf("same-namespace same-name candidate should hit, got Discarded=%v", res.Discarded)
	}
	if res.MatchRule != RuleHeuristic {
		t.Fatalf("match_rule = %q, want %q", res.MatchRule, RuleHeuristic)
	}
	if res.Confidence != heuristicExact {
		t.Fatalf("confidence = %v, want %v (exact)", res.Confidence, heuristicExact)
	}
	if !res.Pending {
		t.Fatal("Pending = false, want true")
	}
}

func TestUpsertThenResolve(t *testing.T) {
	store := NewMemoryStore()
	svc := New(store)
	ctx := context.Background()

	alias, err := svc.UpsertAlias(ctx, UpsertAliasReq{
		ServiceID:  "order-service",
		Source:     SourceK8sDeployment,
		ExternalID: "deploy/order-svc",
		ExternalMeta: map[string]any{
			"cluster":   "prod",
			"namespace": "ns-1",
			"tenant":    "default",
		},
	})
	if err != nil {
		t.Fatalf("UpsertAlias returned error: %v", err)
	}
	if alias.ServiceID == "" {
		t.Fatal("UpsertAlias returned empty ServiceID")
	}

	ref, err := svc.ResolveService(ctx, ResolveReq{
		Source:     SourceK8sDeployment,
		ExternalID: "deploy/order-svc",
		Tenant:     "default",
		Namespace:  "ns-1",
	})
	if err != nil {
		t.Fatalf("ResolveService returned error: %v", err)
	}
	if ref.Name != "order-service" {
		t.Fatalf("ref.Name = %q, want %q", ref.Name, "order-service")
	}
	if ref.ServiceID != alias.ServiceID {
		t.Fatalf("ref.ServiceID = %q, want %q", ref.ServiceID, alias.ServiceID)
	}
	if ref.Confidence != ConfidenceExplicit || ref.MatchRule != RuleExplicit {
		t.Fatalf("ref confidence/rule = %v/%q, want %v/%q", ref.Confidence, ref.MatchRule, ConfidenceExplicit, RuleExplicit)
	}
	if ref.Namespace != "ns-1" || ref.Tenant != "default" {
		t.Fatalf("ref namespace/tenant = %q/%q, want ns-1/default", ref.Namespace, ref.Tenant)
	}
}

func TestResolveNotFound(t *testing.T) {
	svc := New(NewMemoryStore())
	_, err := svc.ResolveService(context.Background(), ResolveReq{
		Source:     SourceNacos,
		ExternalID: "ghost",
		Tenant:     "default",
		Namespace:  "ns-1",
	})
	if !errors.Is(err, ErrAliasNotFound) {
		t.Fatalf("ResolveService error = %v, want ErrAliasNotFound", err)
	}
}

func TestResolveFiltersTenantAndNamespace(t *testing.T) {
	store := NewMemoryStore()
	svc := New(store)
	ctx := context.Background()

	if _, err := svc.UpsertAlias(ctx, UpsertAliasReq{
		ServiceID:  "order-service",
		Source:     SourceK8sDeployment,
		ExternalID: "deploy/order-svc",
		ExternalMeta: map[string]any{
			"cluster": "prod", "namespace": "ns-1", "tenant": "default",
		},
	}); err != nil {
		t.Fatalf("UpsertAlias returned error: %v", err)
	}

	// 跨 tenant 查询 → ErrAliasNotFound。
	if _, err := svc.ResolveService(ctx, ResolveReq{
		Source: SourceK8sDeployment, ExternalID: "deploy/order-svc",
		Tenant: "other", Namespace: "ns-1",
	}); !errors.Is(err, ErrAliasNotFound) {
		t.Fatalf("cross-tenant ResolveService error = %v, want ErrAliasNotFound", err)
	}

	// 跨 namespace 查询 → ErrAliasNotFound。
	if _, err := svc.ResolveService(ctx, ResolveReq{
		Source: SourceK8sDeployment, ExternalID: "deploy/order-svc",
		Tenant: "default", Namespace: "other",
	}); !errors.Is(err, ErrAliasNotFound) {
		t.Fatalf("cross-namespace ResolveService error = %v, want ErrAliasNotFound", err)
	}

	// 同 tenant/namespace 命中。
	ref, err := svc.ResolveService(ctx, ResolveReq{
		Source: SourceK8sDeployment, ExternalID: "deploy/order-svc",
		Tenant: "default", Namespace: "ns-1",
	})
	if err != nil {
		t.Fatalf("same tenant/namespace ResolveService error = %v, want nil", err)
	}
	if ref.Name != "order-service" {
		t.Fatalf("ref.Name = %q, want %q", ref.Name, "order-service")
	}

	// 不指定维度（空）不触发过滤。
	if _, err := svc.ResolveService(ctx, ResolveReq{
		Source: SourceK8sDeployment, ExternalID: "deploy/order-svc",
	}); err != nil {
		t.Fatalf("unscoped ResolveService error = %v, want nil", err)
	}
}

func TestConfirmAlignmentClosesOldEdgeOpensNew(t *testing.T) {
	store := NewMemoryStore()
	svc := New(store)
	ctx := context.Background()

	alias, err := svc.UpsertAlias(ctx, UpsertAliasReq{
		ServiceID:  "order-service",
		Source:     SourceK8sDeployment,
		ExternalID: "deploy/order-svc",
		ExternalMeta: map[string]any{
			"cluster": "prod", "namespace": "ns-1", "tenant": "default",
		},
	})
	if err != nil {
		t.Fatalf("UpsertAlias returned error: %v", err)
	}

	// 播种一条待确认候选（启发式命中同名）。
	cand, err := store.AddPending(ctx, Alignment{
		ServiceID:  alias.ServiceID,
		Source:     SourceK8sDeployment,
		ExternalID: "deploy/order-svc",
		Confidence: 0.80,
		MatchRule:  RuleHeuristic,
		Evidence:   map[string]any{},
	})
	if err != nil {
		t.Fatalf("AddPending returned error: %v", err)
	}

	confirmed, err := svc.ConfirmAlignment(ctx, ConfirmAlignmentReq{
		AlignmentID: cand.ID,
		ConfirmedBy: "alice",
	})
	if err != nil {
		t.Fatalf("ConfirmAlignment returned error: %v", err)
	}
	if confirmed.ValidTo != nil {
		t.Fatal("confirmed edge ValidTo should be nil (open)")
	}
	if got, _ := confirmed.Evidence["confirmed_by"]; got != "alice" {
		t.Fatalf("confirmed Evidence[confirmed_by] = %v, want alice", got)
	}

	// 候选已出队。
	if _, ok := store.GetPending(ctx, cand.ID); ok {
		t.Fatal("pending candidate still present after confirm")
	}

	// 旧边封口、新边开启。
	edges := store.ListAlignments(ctx)
	if len(edges) != 2 {
		t.Fatalf("ListAlignments len = %d, want 2", len(edges))
	}
	var oldOpen, newOpen int
	for _, e := range edges {
		if e.Source != SourceK8sDeployment || e.ExternalID != "deploy/order-svc" {
			continue
		}
		if e.ValidTo == nil {
			newOpen++
		} else {
			oldOpen++
		}
	}
	if oldOpen != 1 || newOpen != 1 {
		t.Fatalf("open/closed edges = %d/%d, want 1/1", newOpen, oldOpen)
	}
}

func TestConfirmNotFound(t *testing.T) {
	svc := New(NewMemoryStore())
	_, err := svc.ConfirmAlignment(context.Background(), ConfirmAlignmentReq{
		AlignmentID: "pending-999",
		ConfirmedBy: "alice",
	})
	if !errors.Is(err, ErrCandidateNotFound) {
		t.Fatalf("ConfirmAlignment error = %v, want ErrCandidateNotFound", err)
	}
}

func TestReconcileDetectsDrift(t *testing.T) {
	store := NewMemoryStore()
	svc := New(store)
	ctx := context.Background()

	_, err := svc.UpsertAlias(ctx, UpsertAliasReq{
		ServiceID:  "order-service",
		Source:     SourceK8sDeployment,
		ExternalID: "deploy/order-svc",
		ExternalMeta: map[string]any{
			"cluster": "prod", "namespace": "ns-1", "tenant": "default",
		},
	})
	if err != nil {
		t.Fatalf("UpsertAlias returned error: %v", err)
	}

	// 未观测 → 漂移。
	rep, err := svc.Reconcile(ctx, ReconcileReq{Tenant: "default"})
	if err != nil {
		t.Fatalf("Reconcile returned error: %v", err)
	}
	if rep.Drifted != 1 {
		t.Fatalf("Drifted = %d, want 1", rep.Drifted)
	}
	if len(rep.DriftAlerts) != 1 || !strings.Contains(rep.DriftAlerts[0], "deploy/order-svc") {
		t.Fatalf("DriftAlerts = %v, want one alert mentioning deploy/order-svc", rep.DriftAlerts)
	}

	// 观测后 → 无漂移。
	if err := store.MarkObserved(ctx, SourceK8sDeployment, "deploy/order-svc"); err != nil {
		t.Fatalf("MarkObserved returned error: %v", err)
	}
	rep, err = svc.Reconcile(ctx, ReconcileReq{Tenant: "default"})
	if err != nil {
		t.Fatalf("Reconcile returned error: %v", err)
	}
	if rep.Drifted != 0 {
		t.Fatalf("Drifted = %d, want 0", rep.Drifted)
	}
}

func TestListAlignmentPendingAndConfirmed(t *testing.T) {
	store := NewMemoryStore()
	svc := New(store)
	ctx := context.Background()

	alias, err := svc.UpsertAlias(ctx, UpsertAliasReq{
		ServiceID:  "order-service",
		Source:     SourceK8sDeployment,
		ExternalID: "deploy/order-svc",
		ExternalMeta: map[string]any{
			"cluster": "prod", "namespace": "ns-1", "tenant": "default",
		},
	})
	if err != nil {
		t.Fatalf("UpsertAlias returned error: %v", err)
	}
	if _, err := store.AddPending(ctx, Alignment{
		ServiceID:  alias.ServiceID,
		Source:     SourceK8sDeployment,
		ExternalID: "deploy/order-svc-v2",
		Confidence: 0.80,
		MatchRule:  RuleHeuristic,
		Evidence:   map[string]any{},
	}); err != nil {
		t.Fatalf("AddPending returned error: %v", err)
	}

	pending, err := svc.ListAlignment(ctx, ListAlignmentReq{Tenant: "default", Status: "pending", Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("ListAlignment(pending) returned error: %v", err)
	}
	if pending.Total != 1 || len(pending.Items) != 1 {
		t.Fatalf("pending Total/len = %d/%d, want 1/1", pending.Total, len(pending.Items))
	}

	confirmed, err := svc.ListAlignment(ctx, ListAlignmentReq{Tenant: "default", Status: "confirmed", Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("ListAlignment(confirmed) returned error: %v", err)
	}
	if confirmed.Total != 1 || len(confirmed.Items) != 1 {
		t.Fatalf("confirmed Total/len = %d/%d, want 1/1", confirmed.Total, len(confirmed.Items))
	}
}
