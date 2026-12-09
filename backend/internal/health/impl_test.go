package health

import (
	"context"
	"sync"
	"testing"
	"time"
)

// TestTransition 覆盖方案 8.3.2 的四种迁移 + 两个稳定态。
func TestTransition(t *testing.T) {
	cases := []struct {
		name    string
		current string
		ok      bool
		want    string
	}{
		{"healthy_fail_to_degraded", StateHealthy, false, StateDegraded},
		{"degraded_fail_to_down", StateDegraded, false, StateDown},
		{"down_recover_to_degraded", StateDown, true, StateDegraded},
		{"degraded_recover_to_healthy", StateDegraded, true, StateHealthy},
		{"healthy_ok_stays_healthy", StateHealthy, true, StateHealthy},
		{"down_fail_stays_down", StateDown, false, StateDown},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Transition(c.current, c.ok); got != c.want {
				t.Fatalf("Transition(%q, %v) = %q, want %q", c.current, c.ok, got, c.want)
			}
		})
	}
}

// TestReportHealthInvalidState 非法状态返回 error 且不落库。
func TestReportHealthInvalidState(t *testing.T) {
	svc := New()
	ctx := context.Background()
	if _, err := svc.ReportHealth(ctx, HealthReq{Dependency: "k8s", HealthState: "unknown"}); err == nil {
		t.Fatal("expected error for invalid health state, got nil")
	}
	st, err := svc.GetPlatformState(ctx, GetStateReq{})
	if err != nil {
		t.Fatalf("GetPlatformState: %v", err)
	}
	if len(st.Dependencies) != 0 {
		t.Fatalf("invalid report must not be recorded, got %d deps", len(st.Dependencies))
	}
}

// ---- ReportHealth 迟滞（N8：经 Transition 迟滞驱动，单次失败不降级）----

func TestReportHealthSingleFailureNoDegrade(t *testing.T) {
	svc := New()
	ctx := context.Background()
	if _, err := svc.ReportHealth(ctx, HealthReq{Dependency: "k8s", HealthState: StateDown}); err != nil {
		t.Fatalf("ReportHealth: %v", err)
	}
	deps, err := svc.GetDependencyStates(ctx, GetDepsReq{})
	if err != nil {
		t.Fatalf("GetDependencyStates: %v", err)
	}
	if len(deps) != 1 || deps[0].HealthState != StateHealthy {
		t.Fatalf("single failure must not degrade, got %+v", deps)
	}
}

func TestReportHealthThreeFailuresDegrade(t *testing.T) {
	svc := New()
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if _, err := svc.ReportHealth(ctx, HealthReq{Dependency: "k8s", HealthState: StateDown}); err != nil {
			t.Fatalf("ReportHealth#%d: %v", i+1, err)
		}
	}
	deps, _ := svc.GetDependencyStates(ctx, GetDepsReq{})
	if len(deps) != 1 || deps[0].HealthState != StateDegraded {
		t.Fatalf("3 consecutive failures must degrade to degraded, got %+v", deps)
	}
}

func TestReportHealthHealthyRecoversImmediately(t *testing.T) {
	svc := New()
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		_, _ = svc.ReportHealth(ctx, HealthReq{Dependency: "k8s", HealthState: StateDown})
	}
	if _, err := svc.ReportHealth(ctx, HealthReq{Dependency: "k8s", HealthState: StateHealthy}); err != nil {
		t.Fatalf("healthy report: %v", err)
	}
	deps, _ := svc.GetDependencyStates(ctx, GetDepsReq{})
	if len(deps) != 1 || deps[0].HealthState != StateHealthy {
		t.Fatalf("healthy must recover immediately, got %+v", deps)
	}
}

func TestReportHealthDownNeedsConsecutiveFailures(t *testing.T) {
	svc := New()
	ctx := context.Background()
	// 3 次 → degraded，再 3 次 → down。
	for i := 0; i < 6; i++ {
		_, _ = svc.ReportHealth(ctx, HealthReq{Dependency: "k8s", HealthState: StateDown})
	}
	deps, _ := svc.GetDependencyStates(ctx, GetDepsReq{})
	if len(deps) != 1 || deps[0].HealthState != StateDown {
		t.Fatalf("down needs consecutive failures, got %+v", deps)
	}
}

func TestReportHealthThresholdInjectable(t *testing.T) {
	svc := NewWithThreshold(1)
	ctx := context.Background()
	if _, err := svc.ReportHealth(ctx, HealthReq{Dependency: "k8s", HealthState: StateDown}); err != nil {
		t.Fatalf("ReportHealth: %v", err)
	}
	deps, _ := svc.GetDependencyStates(ctx, GetDepsReq{})
	if len(deps) != 1 || deps[0].HealthState != StateDegraded {
		t.Fatalf("threshold=1: single failure must degrade, got %+v", deps)
	}
}

// TestGetPlatformStateAggregation 覆盖 8.3.1 聚合判定。
// 直接注入依赖状态表（迟滞由 ReportHealth 负责，聚合判定与上报解耦）。
func TestGetPlatformStateAggregation(t *testing.T) {
	healthy := func(name string) DependencyState {
		return DependencyState{Dependency: name, HealthState: StateHealthy}
	}
	cases := []struct {
		name string
		deps map[string]DependencyState
		want string
	}{
		{"empty_normal", nil, DegradedNormal},
		{
			"all_healthy_normal",
			map[string]DependencyState{
				"k8s": healthy("k8s"), "vault": healthy("vault"), "catalog": healthy("catalog"),
				"audit": healthy("audit"), "code": healthy("code"), "docs": healthy("docs"), "history": healthy("history"),
			},
			DegradedNormal,
		},
		{"critical_down_severe", map[string]DependencyState{"k8s": {Dependency: "k8s", HealthState: StateDown}}, DegradedSevere},
		{"critical_down_severe_audit", map[string]DependencyState{"audit": {Dependency: "audit", HealthState: StateDown}}, DegradedSevere},
		{"critical_degraded_partial", map[string]DependencyState{"vault": {Dependency: "vault", HealthState: StateDegraded}}, DegradedPartial},
		{"noncritical_down_partial", map[string]DependencyState{"code": {Dependency: "code", HealthState: StateDown}}, DegradedPartial},
		{"noncritical_degraded_partial", map[string]DependencyState{"docs": {Dependency: "docs", HealthState: StateDegraded}}, DegradedPartial},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := New(c.deps)
			ctx := context.Background()
			st, err := svc.GetPlatformState(ctx, GetStateReq{})
			if err != nil {
				t.Fatalf("GetPlatformState: %v", err)
			}
			if st.DegradedLevel != c.want {
				t.Fatalf("DegradedLevel = %q, want %q", st.DegradedLevel, c.want)
			}
		})
	}
}

// TestDependenciesSorted 依赖列表按名字典序稳定排序。
func TestDependenciesSorted(t *testing.T) {
	svc := New()
	ctx := context.Background()
	// 乱序上报。
	for _, r := range []HealthReq{
		{Dependency: "audit", HealthState: StateHealthy},
		{Dependency: "k8s", HealthState: StateHealthy},
		{Dependency: "code", HealthState: StateHealthy},
		{Dependency: "history", HealthState: StateHealthy},
		{Dependency: "vault", HealthState: StateHealthy},
		{Dependency: "docs", HealthState: StateHealthy},
		{Dependency: "catalog", HealthState: StateHealthy},
	} {
		if _, err := svc.ReportHealth(ctx, r); err != nil {
			t.Fatalf("ReportHealth(%+v): %v", r, err)
		}
	}
	want := []string{"audit", "catalog", "code", "docs", "history", "k8s", "vault"}

	assertNames := func(got []DependencyState) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("len = %d, want %d", len(got), len(want))
		}
		for i, d := range got {
			if d.Dependency != want[i] {
				t.Fatalf("deps[%d].Dependency = %q, want %q", i, d.Dependency, want[i])
			}
		}
	}

	st, err := svc.GetPlatformState(ctx, GetStateReq{})
	if err != nil {
		t.Fatalf("GetPlatformState: %v", err)
	}
	assertNames(st.Dependencies)

	deps, err := svc.GetDependencyStates(ctx, GetDepsReq{})
	if err != nil {
		t.Fatalf("GetDependencyStates: %v", err)
	}
	assertNames(deps)
}

// TestGetDegradationContextSevere severe 时 ForceLowConfidence=true 且 Banner 非空。
func TestGetDegradationContextSevere(t *testing.T) {
	svc := New(map[string]DependencyState{
		"k8s":   {Dependency: "k8s", HealthState: StateHealthy},
		"vault": {Dependency: "vault", HealthState: StateDown}, // critical down -> severe
	})
	ctx := context.Background()
	dctx, err := svc.GetDegradationContext(ctx, GetReq{})
	if err != nil {
		t.Fatalf("GetDegradationContext: %v", err)
	}
	if dctx.DegradedLevel != DegradedSevere {
		t.Fatalf("DegradedLevel = %q, want %q", dctx.DegradedLevel, DegradedSevere)
	}
	if !dctx.ForceLowConfidence {
		t.Fatal("ForceLowConfidence = false, want true in severe")
	}
	if dctx.Banner == "" {
		t.Fatal("Banner empty, want non-empty in degraded state")
	}
}

// TestGetDegradationContextNormal normal 时 Banner 空、ForceLowConfidence=false。
func TestGetDegradationContextNormal(t *testing.T) {
	svc := New()
	ctx := context.Background()
	if _, err := svc.ReportHealth(ctx, HealthReq{Dependency: "k8s", HealthState: StateHealthy}); err != nil {
		t.Fatalf("ReportHealth: %v", err)
	}
	dctx, err := svc.GetDegradationContext(ctx, GetReq{})
	if err != nil {
		t.Fatalf("GetDegradationContext: %v", err)
	}
	if dctx.DegradedLevel != DegradedNormal {
		t.Fatalf("DegradedLevel = %q, want %q", dctx.DegradedLevel, DegradedNormal)
	}
	if dctx.ForceLowConfidence {
		t.Fatal("ForceLowConfidence = true, want false in normal")
	}
	if dctx.Banner != "" {
		t.Fatalf("Banner = %q, want empty in normal", dctx.Banner)
	}
	if dctx.Freshness < 0 {
		t.Fatalf("Freshness negative: %v", dctx.Freshness)
	}
}

// TestFreshness freshness = now - 最早(最旧)的 Critical 依赖 last_successful_collect。
func TestFreshness(t *testing.T) {
	ctx := context.Background()

	t.Run("no_reports_zero", func(t *testing.T) {
		svc := New()
		dctx, err := svc.GetDegradationContext(ctx, GetReq{})
		if err != nil {
			t.Fatalf("GetDegradationContext: %v", err)
		}
		if dctx.Freshness != 0 {
			t.Fatalf("Freshness = %v, want 0 with no reports", dctx.Freshness)
		}
	})

	t.Run("noncritical_only_zero", func(t *testing.T) {
		svc := New()
		if _, err := svc.ReportHealth(ctx, HealthReq{Dependency: "code", HealthState: StateHealthy}); err != nil {
			t.Fatalf("ReportHealth: %v", err)
		}
		dctx, err := svc.GetDegradationContext(ctx, GetReq{})
		if err != nil {
			t.Fatalf("GetDegradationContext: %v", err)
		}
		if dctx.Freshness != 0 {
			t.Fatalf("Freshness = %v, want 0 when only non-critical reported", dctx.Freshness)
		}
	})

	t.Run("critical_reported_uses_oldest", func(t *testing.T) {
		svc := New()
		if _, err := svc.ReportHealth(ctx, HealthReq{Dependency: "k8s", HealthState: StateHealthy}); err != nil {
			t.Fatalf("ReportHealth: %v", err)
		}
		time.Sleep(5 * time.Millisecond)
		if _, err := svc.ReportHealth(ctx, HealthReq{Dependency: "vault", HealthState: StateHealthy}); err != nil {
			t.Fatalf("ReportHealth: %v", err)
		}
		deps, err := svc.GetDependencyStates(ctx, GetDepsReq{})
		if err != nil {
			t.Fatalf("GetDependencyStates: %v", err)
		}
		var oldest time.Time
		for _, d := range deps {
			if d.Dependency == "k8s" {
				oldest = d.LastSuccessfulCollect
			}
		}
		if oldest.IsZero() {
			t.Fatal("k8s LastSuccessfulCollect is zero")
		}
		dctx, err := svc.GetDegradationContext(ctx, GetReq{})
		if err != nil {
			t.Fatalf("GetDegradationContext: %v", err)
		}
		if dctx.Freshness < 0 {
			t.Fatalf("Freshness negative: %v", dctx.Freshness)
		}
		// 用最早采集时刻校验（允许极小时间差）。
		want := time.Since(oldest)
		if dctx.Freshness > want+2*time.Second {
			t.Fatalf("Freshness = %v, want ~%v (now - oldest)", dctx.Freshness, want)
		}
	})
}

// TestReportHealthUpdatesTimestamp healthy 上报刷新 LastSuccessfulCollect。
func TestReportHealthUpdatesTimestamp(t *testing.T) {
	svc := New()
	ctx := context.Background()
	if _, err := svc.ReportHealth(ctx, HealthReq{Dependency: "k8s", HealthState: StateHealthy}); err != nil {
		t.Fatalf("ReportHealth: %v", err)
	}
	deps, err := svc.GetDependencyStates(ctx, GetDepsReq{})
	if err != nil {
		t.Fatalf("GetDependencyStates: %v", err)
	}
	if len(deps) != 1 {
		t.Fatalf("len = %d, want 1", len(deps))
	}
	if deps[0].LastSuccessfulCollect.IsZero() {
		t.Fatal("LastSuccessfulCollect not set on healthy report")
	}
}

// TestConcurrentAccess 并发上报 + 读取不 panic 且无数据竞争（配合 -race）。
func TestConcurrentAccess(t *testing.T) {
	svc := New()
	ctx := context.Background()
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			dep := CriticalDependencies[i%len(CriticalDependencies)]
			state := StateHealthy
			if i%3 == 0 {
				state = StateDown
			}
			_, _ = svc.ReportHealth(ctx, HealthReq{Dependency: dep, HealthState: state})
		}(i)
	}
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = svc.GetPlatformState(ctx, GetStateReq{})
			_, _ = svc.GetDependencyStates(ctx, GetDepsReq{})
			_, _ = svc.GetDegradationContext(ctx, GetReq{})
		}()
	}
	wg.Wait()
	if _, err := svc.GetPlatformState(ctx, GetStateReq{}); err != nil {
		t.Fatalf("final GetPlatformState: %v", err)
	}
}
