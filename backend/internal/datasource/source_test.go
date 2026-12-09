package datasource

import (
	"context"
	"errors"
	"testing"
)

// fakeSource 是 Registry 测试用的 Source 实现：按需返回 Ping/Describe 结果。
type fakeSource struct {
	name        string
	typ         Type
	pingErr     error
	describe    map[string]any
	describeErr error
}

func (f *fakeSource) Name() string                   { return f.name }
func (f *fakeSource) Type() Type                     { return f.typ }
func (f *fakeSource) Ping(ctx context.Context) error { return f.pingErr }
func (f *fakeSource) Describe(ctx context.Context) (map[string]any, error) {
	return f.describe, f.describeErr
}

// TestRegistryStatusAllHealthy 验证全部源健康时：Status 按注册顺序返回，
// 每个快照 Healthy=true 且携带 Describe 元数据。
func TestRegistryStatusAllHealthy(t *testing.T) {
	r := NewRegistry(
		&fakeSource{name: "a", typ: TypeMySQL, describe: map[string]any{"x": 1}},
		&fakeSource{name: "b", typ: TypeRedis, describe: map[string]any{"y": 2}},
	)

	sts := r.Status(context.Background())
	if len(sts) != 2 {
		t.Fatalf("len(Status) = %d, want 2", len(sts))
	}
	if !sts[0].Healthy || !sts[1].Healthy {
		t.Fatalf("Healthy = %v/%v, want true/true", sts[0].Healthy, sts[1].Healthy)
	}
	if sts[0].Name != "a" || sts[0].Type != TypeMySQL {
		t.Fatalf("sts[0] = %+v, want name=a type=mysql", sts[0])
	}
	if sts[0].Describe["x"] != 1 {
		t.Fatalf("sts[0].Describe[x] = %v, want 1", sts[0].Describe["x"])
	}
	if sts[1].Name != "b" || sts[1].Type != TypeRedis {
		t.Fatalf("sts[1] = %+v, want name=b type=redis", sts[1])
	}
	if sts[0].Error != "" || sts[1].Error != "" {
		t.Fatalf("Error = %q/%q, want empty for healthy sources", sts[0].Error, sts[1].Error)
	}
}

// TestRegistryStatusOneFailsOthersSucceed 验证单源 Ping 失败不影响其余源：
// 失败源 Healthy=false 且记录 Error，其余源仍 Healthy=true。
func TestRegistryStatusOneFailsOthersSucceed(t *testing.T) {
	r := NewRegistry(
		&fakeSource{name: "ok", typ: TypeMySQL, describe: map[string]any{}},
		&fakeSource{name: "bad", typ: TypeRedis, pingErr: errors.New("down")},
		&fakeSource{name: "ok2", typ: TypeK8s, describe: map[string]any{}},
	)

	sts := r.Status(context.Background())
	if len(sts) != 3 {
		t.Fatalf("len(Status) = %d, want 3", len(sts))
	}
	if !sts[0].Healthy {
		t.Fatalf("sts[0].Healthy = false, want true")
	}
	if sts[1].Healthy {
		t.Fatal("sts[1].Healthy = true, want false")
	}
	if sts[1].Error != "down" {
		t.Fatalf("sts[1].Error = %q, want %q", sts[1].Error, "down")
	}
	if sts[1].Describe != nil {
		t.Fatalf("sts[1].Describe = %v, want nil (failed source skips describe)", sts[1].Describe)
	}
	if !sts[2].Healthy {
		t.Fatalf("sts[2].Healthy = false, want true")
	}
}

// TestRegistryStatusDescribeError 验证 Ping 成功但 Describe 失败时，
// 源仍判为不健康并记录 Describe 的错误。
func TestRegistryStatusDescribeError(t *testing.T) {
	r := NewRegistry(
		&fakeSource{name: "d", typ: TypeMySQL, describeErr: errors.New("describe failed")},
	)

	sts := r.Status(context.Background())
	if len(sts) != 1 {
		t.Fatalf("len(Status) = %d, want 1", len(sts))
	}
	if sts[0].Healthy {
		t.Fatal("Healthy = true, want false on describe error")
	}
	if sts[0].Error != "describe failed" {
		t.Fatalf("Error = %q, want %q", sts[0].Error, "describe failed")
	}
}

// TestRegistryStatusEmpty 验证空注册表返回非 nil 空切片。
func TestRegistryStatusEmpty(t *testing.T) {
	r := NewRegistry()
	sts := r.Status(context.Background())
	if sts == nil {
		t.Fatal("Status() = nil, want non-nil empty slice")
	}
	if len(sts) != 0 {
		t.Fatalf("len(Status) = %d, want 0", len(sts))
	}
}
