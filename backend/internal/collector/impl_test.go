package collector

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"aiops/internal/mask"
)

// fakeMasker 在 Data 上打一个标记，证明脱敏确实被调用。
type fakeMasker struct {
	applied bool
}

func (f *fakeMasker) Mask(_ context.Context, in map[string]any, _ mask.MaskRule) (map[string]any, error) {
	f.applied = true
	out := make(map[string]any, len(in)+1)
	for k, v := range in {
		out[k] = v
	}
	out["masked"] = true
	return out, nil
}

func (f *fakeMasker) Reset() { f.applied = false }

func rec(sourceType, assetID, fingerprint string) NormalizedRecord {
	return NormalizedRecord{
		SourceType:  sourceType,
		AssetID:     assetID,
		Data:        map[string]any{"raw": "secret"},
		SourceTime:  time.Now(),
		CollectedAt: time.Now(),
		Fingerprint: fingerprint,
	}
}

// --- FingerprintError ---

func TestFingerprintError_SameErrorDifferentThread(t *testing.T) {
	stackA := []string{
		"goroutine 19 [running]:",
		"runtime/debug.Stack() /usr/local/go/src/runtime/debug/stack.go:24",
		"main.handleError /app/service.go:123",
		"main.process /app/service.go:80",
	}
	stackB := []string{
		"goroutine 42 [running]:",
		"runtime/debug.Stack() /usr/local/go/src/runtime/debug/stack.go:24",
		"main.handleError /app/service.go:123",
		"main.process /app/service.go:80",
	}
	if FingerprintError(stackA) != FingerprintError(stackB) {
		t.Fatalf("same stack different goroutine id should share fingerprint: %q vs %q",
			FingerprintError(stackA), FingerprintError(stackB))
	}
}

func TestFingerprintError_SameFunctionDifferentLine(t *testing.T) {
	a := FingerprintError([]string{"main.handleError /app/service.go:123"})
	b := FingerprintError([]string{"main.handleError /app/service.go:124"})
	if a == b {
		t.Fatalf("line number must be preserved in fingerprint, got same %q", a)
	}
}

func TestFingerprintError_SystemFramesStripped(t *testing.T) {
	a := []string{
		"runtime.gc /usr/local/go/src/runtime/mgc.go:123",
		"main.handleError /app/service.go:123",
		"main.process /app/service.go:80",
	}
	b := []string{
		"runtime.gc /usr/local/go/src/runtime/mgc.go:999",
		"main.handleError /app/service.go:123",
		"main.process /app/service.go:80",
	}
	if FingerprintError(a) != FingerprintError(b) {
		t.Fatalf("system frames must be stripped before signing: %q vs %q",
			FingerprintError(a), FingerprintError(b))
	}
}

func TestFingerprintError_RecursionCollapsed(t *testing.T) {
	a := []string{
		"main.recurse /app/r.go:10",
		"main.recurse /app/r.go:10",
		"main.recurse /app/r.go:10",
		"main.base /app/r.go:5",
	}
	b := []string{
		"main.recurse /app/r.go:10",
		"main.base /app/r.go:5",
	}
	if FingerprintError(a) != FingerprintError(b) {
		t.Fatalf("adjacent duplicate frames must collapse: %q vs %q",
			FingerprintError(a), FingerprintError(b))
	}
}

func TestFingerprintError_NonAdjacentRecursionCollapsed(t *testing.T) {
	// 非相邻递归 A→B→A→B→A→B 与 A→B 应得到相同 fingerprint。
	a := []string{
		"main.recurseA /app/r.go:10",
		"main.recurseB /app/r.go:20",
		"main.recurseA /app/r.go:10",
		"main.recurseB /app/r.go:20",
		"main.recurseA /app/r.go:10",
		"main.recurseB /app/r.go:20",
	}
	b := []string{
		"main.recurseA /app/r.go:10",
		"main.recurseB /app/r.go:20",
	}
	if FingerprintError(a) != FingerprintError(b) {
		t.Fatalf("non-adjacent recursion must collapse to same fingerprint: %q vs %q",
			FingerprintError(a), FingerprintError(b))
	}
}

func TestFingerprintError_FallbackWhenNoAppFrame(t *testing.T) {
	onlySystem := []string{"runtime.gc /usr/local/go/src/runtime/mgc.go:123"}
	fp := FingerprintError(onlySystem)
	if fp == "" {
		t.Fatal("fingerprint must not be empty when only system frames present")
	}
	if fp != FingerprintError(onlySystem) {
		t.Fatal("deterministic fallback expected for identical system-only stacks")
	}
}

// --- DrainTemplate ---

func TestDrainTemplate_NumberNormalization(t *testing.T) {
	got := DrainTemplate("user 123 logged in")
	want := "user <*> logged in"
	if got != want {
		t.Fatalf("DrainTemplate number: got %q want %q", got, want)
	}
}

func TestDrainTemplate_DifferentIPSameTemplate(t *testing.T) {
	a := DrainTemplate("connected to 10.0.0.1")
	b := DrainTemplate("connected to 10.0.0.2")
	if a != b {
		t.Fatalf("different IPs must yield same template: %q vs %q", a, b)
	}
	if a != "connected to <*>" {
		t.Fatalf("unexpected template: %q", a)
	}
}

// --- Impl.Ingest ---

func TestIngest_Valid(t *testing.T) {
	store := NewMemoryStore()
	svc := New(nil, store)
	ack, err := svc.Ingest(context.Background(), rec(SourceLog, "asset-1", "fp-1"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !ack.OK {
		t.Fatal("expected OK ack")
	}
	if got := len(store.Records(context.Background())); got != 1 {
		t.Fatalf("expected 1 stored record, got %d", got)
	}
}

func TestIngest_DedupFingerprintAsset(t *testing.T) {
	store := NewMemoryStore()
	svc := New(nil, store)
	ctx := context.Background()
	if _, err := svc.Ingest(ctx, rec(SourceLog, "asset-1", "fp-1")); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Ingest(ctx, rec(SourceLog, "asset-1", "fp-1")); err != nil {
		t.Fatal(err)
	}
	if got := len(store.Records(ctx)); got != 1 {
		t.Fatalf("same (fingerprint, asset_id) must dedup to 1 record, got %d", got)
	}
}

func TestIngest_DedupAssetOnlyForNonObservedSource(t *testing.T) {
	store := NewMemoryStore()
	svc := New(nil, store)
	ctx := context.Background()
	if _, err := svc.Ingest(ctx, rec(SourceK8sPod, "asset-1", "fp-1")); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Ingest(ctx, rec(SourceK8sPod, "asset-1", "fp-2")); err != nil {
		t.Fatal(err)
	}
	if got := len(store.Records(ctx)); got != 1 {
		t.Fatalf("non-log/metric/trace source must dedup by asset_id only, got %d", got)
	}
}

func TestIngest_InvalidSourceType(t *testing.T) {
	store := NewMemoryStore()
	svc := New(nil, store)
	_, err := svc.Ingest(context.Background(), rec("bogus", "asset-1", "fp-1"))
	if !errors.Is(err, ErrInvalidSourceType) {
		t.Fatalf("expected ErrInvalidSourceType, got %v", err)
	}
}

func TestIngest_EmptyAssetID(t *testing.T) {
	store := NewMemoryStore()
	svc := New(nil, store)
	_, err := svc.Ingest(context.Background(), rec(SourceLog, "", "fp-1"))
	if !errors.Is(err, ErrEmptyAssetID) {
		t.Fatalf("expected ErrEmptyAssetID, got %v", err)
	}
}

func TestIngest_MaskerApplied(t *testing.T) {
	store := NewMemoryStore()
	fm := &fakeMasker{}
	svc := New(fm, store)
	if _, err := svc.Ingest(context.Background(), rec(SourceLog, "asset-1", "fp-1")); err != nil {
		t.Fatal(err)
	}
	if !fm.applied {
		t.Fatal("masker must be called")
	}
	got := store.Records(context.Background())
	if len(got) != 1 {
		t.Fatalf("expected 1 record, got %d", len(got))
	}
	if v, ok := got[0].Data["masked"]; !ok || v != true {
		t.Fatalf("stored data must be masked, got %v", got[0].Data)
	}
}

func TestIngest_MaskerNilSkipsMasking(t *testing.T) {
	store := NewMemoryStore()
	svc := New(nil, store)
	// 敏感数据（邮箱 + 手机号）在 nil masker 下应被默认脱敏器兜底掩码，
	// 绝不明文入库（N11 fail-safe）。
	r := rec(SourceLog, "asset-1", "fp-1")
	r.Data = map[string]any{"raw": "contact user@example.com phone 13812345678"}
	if _, err := svc.Ingest(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	got := store.Records(context.Background())
	if len(got) != 1 {
		t.Fatalf("expected 1 record, got %d", len(got))
	}
	data := got[0].Data
	if _, ok := data["masked"]; ok {
		t.Fatal("default masker must not emit a fake 'masked' key")
	}
	raw, ok := data["raw"].(string)
	if !ok {
		t.Fatalf("raw field missing, got %v", data)
	}
	if !strings.Contains(raw, "[MASKED]") {
		t.Fatalf("nil masker must fail-safe mask sensitive data, got %q", raw)
	}
	if strings.Contains(raw, "user@example.com") || strings.Contains(raw, "13812345678") {
		t.Fatalf("sensitive plaintext leaked into store: %q", raw)
	}
}

// --- Impl.UpdateFreshness ---

func TestUpdateFreshness_TakesMax(t *testing.T) {
	store := NewMemoryStore()
	svc := New(nil, store)
	ctx := context.Background()
	base := time.Now().Truncate(time.Second)

	if _, err := svc.UpdateFreshness(ctx, FreshnessReq{SourceType: SourceLog, LastSuccessfulCollect: base}); err != nil {
		t.Fatal(err)
	}
	later := base.Add(30 * time.Second)
	if _, err := svc.UpdateFreshness(ctx, FreshnessReq{SourceType: SourceLog, LastSuccessfulCollect: later}); err != nil {
		t.Fatal(err)
	}
	// 更早的时刻不应回退 freshness。
	if _, err := svc.UpdateFreshness(ctx, FreshnessReq{SourceType: SourceLog, LastSuccessfulCollect: base.Add(-5 * time.Second)}); err != nil {
		t.Fatal(err)
	}

	if got := store.Freshness(ctx, SourceLog); !got.Equal(later) {
		t.Fatalf("freshness must take max, got %v want %v", got, later)
	}
}
