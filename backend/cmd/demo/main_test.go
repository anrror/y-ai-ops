package main

import (
	"context"
	"testing"

	"aiops/internal/datasource"
	"aiops/internal/session"
)

// fakeSource 实现 datasource.Source：按需返回固定健康/失败状态，不接真实网络。
type fakeSource struct {
	name     string
	typ      datasource.Type
	pingErr  error
	describe map[string]any
	descErr  error
}

func (f *fakeSource) Name() string               { return f.name }
func (f *fakeSource) Type() datasource.Type      { return f.typ }
func (f *fakeSource) Ping(context.Context) error { return f.pingErr }
func (f *fakeSource) Describe(context.Context) (map[string]any, error) {
	return f.describe, f.descErr
}

// datasourcesOf 断言 Result 含 "datasources" 键，返回其元素切片。
func datasourcesOf(t *testing.T, result map[string]any) []map[string]any {
	t.Helper()
	raw, ok := result["datasources"]
	if !ok {
		t.Fatalf("Result 缺少 datasources 键: %+v", result)
	}
	list, ok := raw.([]any)
	if !ok {
		t.Fatalf("Result[datasources] = %T, want []any", raw)
	}
	out := make([]map[string]any, 0, len(list))
	for _, it := range list {
		m, ok := it.(map[string]any)
		if !ok {
			t.Fatalf("datasource 元素 = %T, want map[string]any", it)
		}
		out = append(out, m)
	}
	return out
}

// TestAssembleAndRunWithFakeSource 验证端到端装配：query_status 经 dsquery
// 执行后任务 done，Result 含 "datasources" 且单个健康源 healthy=true。
func TestAssembleAndRunWithFakeSource(t *testing.T) {
	src := &fakeSource{name: "mysql", typ: datasource.TypeMySQL, describe: map[string]any{"version": "8.0"}}
	adapter, _, _ := assemble(src)
	ctx := context.Background()

	res, err := run(ctx, adapter, "alice", session.IntentQueryStatus, map[string]any{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if res.Status != session.TaskDone {
		t.Fatalf("status = %q, want %q", res.Status, session.TaskDone)
	}
	items := datasourcesOf(t, res.Result)
	if len(items) != 1 {
		t.Fatalf("len(datasources) = %d, want 1", len(items))
	}
	if items[0]["healthy"] != true {
		t.Fatalf("items[0].healthy = %v, want true", items[0]["healthy"])
	}
}

// TestAssembleRunByName 验证 input["name"] 过滤到单个源。
func TestAssembleRunByName(t *testing.T) {
	mysql := &fakeSource{name: "mysql", typ: datasource.TypeMySQL, describe: map[string]any{}}
	redis := &fakeSource{name: "redis", typ: datasource.TypeRedis, describe: map[string]any{}}
	adapter, _, _ := assemble(mysql, redis)
	ctx := context.Background()

	res, err := run(ctx, adapter, "alice", session.IntentQueryStatus, map[string]any{"name": "mysql"})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if res.Status != session.TaskDone {
		t.Fatalf("status = %q, want %q", res.Status, session.TaskDone)
	}
	items := datasourcesOf(t, res.Result)
	if len(items) != 1 {
		t.Fatalf("len(datasources) = %d, want 1 (按 name 过滤)", len(items))
	}
	if items[0]["name"] != "mysql" {
		t.Fatalf("items[0].name = %v, want mysql", items[0]["name"])
	}
}

// TestAssembleRunNonStatusIntent 验证非 query_status 意图被拒答。
func TestAssembleRunNonStatusIntent(t *testing.T) {
	src := &fakeSource{name: "mysql", typ: datasource.TypeMySQL, describe: map[string]any{}}
	adapter, _, _ := assemble(src)
	ctx := context.Background()

	res, err := run(ctx, adapter, "alice", session.IntentQueryLog, map[string]any{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if res.Status != session.TaskRejected {
		t.Fatalf("status = %q, want %q", res.Status, session.TaskRejected)
	}
	if res.ErrorReason == "" {
		t.Fatal("ErrorReason 为空，want 非空拒答原因")
	}
}
