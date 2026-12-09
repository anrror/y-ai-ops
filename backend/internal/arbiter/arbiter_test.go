package arbiter

import (
	"context"
	"testing"
)

// fakeStore 在 MVP 单写者串行化之外，模拟已存在相同/更高 version 的 effective
// （并发/乱序写入），用于验证 Ingest 的 CAS 不覆盖逻辑。
type fakeStore struct {
	entries   []ConfigEntry
	effective EffectiveConfig
	hasEff    bool
	putCalls  int
}

func (f *fakeStore) AppendEntry(_ context.Context, e ConfigEntry) error {
	f.entries = append(f.entries, e)
	return nil
}

func (f *fakeStore) ListEntries(_ context.Context, service, key string) ([]ConfigEntry, error) {
	return f.entries, nil
}

func (f *fakeStore) PutEffective(_ context.Context, ec EffectiveConfig) error {
	f.putCalls++
	f.effective = ec
	f.hasEff = true
	return nil
}

func (f *fakeStore) GetEffective(_ context.Context, service, key string) (EffectiveConfig, bool) {
	return f.effective, f.hasEff
}

func mustIngest(t *testing.T, a *Arbiter, e ConfigEntry) EffectiveConfig {
	t.Helper()
	ec, err := a.Ingest(context.Background(), e)
	if err != nil {
		t.Fatalf("Ingest(%s %s/%s) error: %v", e.Source, e.Service, e.Key, err)
	}
	return ec
}

// 三源裁决：同 key，nacos（最高优先级）最新值覆盖 consul/configmap。
func TestArbitrateThreeSourcesNacosWins(t *testing.T) {
	store := NewMemoryStore()
	a := New(store, nil)
	ctx := context.Background()

	mustIngest(t, a, ConfigEntry{Source: SourceConfigMap, Service: "svc", Key: "timeout", SourceValue: "boot"})
	mustIngest(t, a, ConfigEntry{Source: SourceConsul, Service: "svc", Key: "timeout", SourceValue: "consul"})
	got := mustIngest(t, a, ConfigEntry{Source: SourceNacos, Service: "svc", Key: "timeout", SourceValue: "nacos"})

	if got.Source != SourceNacos || got.Value != "nacos" {
		t.Fatalf("effective = %q/%v, want nacos/nacos", got.Source, got.Value)
	}
	if got.Version != 3 {
		t.Fatalf("effective version = %d, want 3", got.Version)
	}

	ec, ok := store.GetEffective(ctx, "svc", "timeout")
	if !ok || ec.Value != "nacos" || ec.Source != SourceNacos {
		t.Fatalf("store effective = %v/%q (ok=%v), want nacos/nacos true", ec.Value, ec.Source, ok)
	}
}

// 优先级可配：注入 configmap 最高优先级，则 configmap 值生效（即使先写入 nacos）。
func TestPriorityConfigurable(t *testing.T) {
	a := New(NewMemoryStore(), map[string]int{SourceConfigMap: -1})

	mustIngest(t, a, ConfigEntry{Source: SourceNacos, Service: "svc", Key: "k", SourceValue: "dynamic"})
	got := mustIngest(t, a, ConfigEntry{Source: SourceConfigMap, Service: "svc", Key: "k", SourceValue: "static"})

	if got.Source != SourceConfigMap || got.Value != "static" {
		t.Fatalf("effective = %q/%v, want configmap/static", got.Source, got.Value)
	}
}

// 源端值保留：configmap 的源端值仍在 entries（append-only），但 effective 取 nacos。
func TestSourceValuePreserved(t *testing.T) {
	store := NewMemoryStore()
	a := New(store, nil)
	ctx := context.Background()

	mustIngest(t, a, ConfigEntry{Source: SourceConfigMap, Service: "svc", Key: "k", SourceValue: "boot-env"})
	got := mustIngest(t, a, ConfigEntry{Source: SourceNacos, Service: "svc", Key: "k", SourceValue: "runtime"})

	if got.Source != SourceNacos || got.Value != "runtime" {
		t.Fatalf("effective = %q/%v, want nacos/runtime", got.Source, got.Value)
	}

	entries, err := store.ListEntries(ctx, "svc", "k")
	if err != nil {
		t.Fatalf("ListEntries error: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("ListEntries len = %d, want 2 (append-only)", len(entries))
	}
	found := false
	for _, e := range entries {
		if e.Source == SourceConfigMap {
			found = true
			if e.SourceValue != "boot-env" {
				t.Fatalf("configmap source value = %v, want boot-env (preserved)", e.SourceValue)
			}
		}
	}
	if !found {
		t.Fatal("configmap entry missing from append-only entries")
	}
}

// version 递增：同 key 两次写入，version 递增，effective 取最新。
func TestVersionIncrements(t *testing.T) {
	a := New(NewMemoryStore(), nil)

	first := mustIngest(t, a, ConfigEntry{Source: SourceNacos, Service: "svc", Key: "k", SourceValue: "v1"})
	second := mustIngest(t, a, ConfigEntry{Source: SourceNacos, Service: "svc", Key: "k", SourceValue: "v2"})

	if first.Version != 1 {
		t.Fatalf("first version = %d, want 1", first.Version)
	}
	if second.Version != 2 {
		t.Fatalf("second version = %d, want 2", second.Version)
	}
	if second.Version <= first.Version {
		t.Fatalf("version must increment: %d <= %d", second.Version, first.Version)
	}
	if second.Value != "v2" {
		t.Fatalf("second effective value = %v, want v2", second.Value)
	}
}

// CAS：同 version 不覆盖（当前 effective.version 已 >= 候选 version 时保留现值）。
func TestCASDoesNotOverwriteSameVersion(t *testing.T) {
	fs := &fakeStore{
		hasEff:    true,
		effective: EffectiveConfig{Service: "svc", Key: "k", Value: "current", Source: SourceNacos, Version: 4},
	}
	a := New(fs, nil)

	got := mustIngest(t, a, ConfigEntry{Source: SourceNacos, Service: "svc", Key: "k", SourceValue: "stale", Version: 4})

	if got.Value != "current" || got.Version != 4 {
		t.Fatalf("effective = %v/v%d, want current/4 (no overwrite)", got.Value, got.Version)
	}
	if fs.putCalls != 0 {
		t.Fatalf("PutEffective called %d times, want 0 (CAS rejected)", fs.putCalls)
	}
}

// 单 key 多版本：同源多个 entry，取 version 最大。
func TestSameSourceMultipleVersions(t *testing.T) {
	a := New(NewMemoryStore(), nil)

	mustIngest(t, a, ConfigEntry{Source: SourceNacos, Service: "svc", Key: "k", SourceValue: "old"})
	got := mustIngest(t, a, ConfigEntry{Source: SourceNacos, Service: "svc", Key: "k", SourceValue: "new"})

	if got.Value != "new" {
		t.Fatalf("effective value = %v, want new (max version)", got.Value)
	}
	if got.Version != 2 {
		t.Fatalf("effective version = %d, want 2", got.Version)
	}
}

// 空 entries：首个 entry 直接成为 effective；同时验证 configmap 兜底（仅 configmap 时生效）。
func TestEmptyStoreFirstIngestFallsBackToConfigMap(t *testing.T) {
	a := New(NewMemoryStore(), nil)

	got := mustIngest(t, a, ConfigEntry{Source: SourceConfigMap, Service: "svc", Key: "k", SourceValue: "boot"})

	if got.Source != SourceConfigMap || got.Value != "boot" {
		t.Fatalf("effective = %q/%v, want configmap/boot", got.Source, got.Value)
	}
	if got.Version != 1 {
		t.Fatalf("effective version = %d, want 1", got.Version)
	}
}
