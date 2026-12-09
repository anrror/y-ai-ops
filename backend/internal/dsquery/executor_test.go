package dsquery

import (
	"context"
	"errors"
	"testing"

	"aiops/internal/datasource"
	"aiops/internal/session"
)

// fakeSource 是 dsquery 测试用的 datasource.Source 实现。
type fakeSource struct {
	name        string
	typ         datasource.Type
	pingErr     error
	describe    map[string]any
	describeErr error
}

func (f *fakeSource) Name() string                   { return f.name }
func (f *fakeSource) Type() datasource.Type          { return f.typ }
func (f *fakeSource) Ping(ctx context.Context) error { return f.pingErr }
func (f *fakeSource) Describe(ctx context.Context) (map[string]any, error) {
	return f.describe, f.describeErr
}

// newExecutor 构造测试执行器：共享一个 MemoryStore 作 store + *Impl 作 sm。
func newExecutor(t *testing.T, reg *datasource.Registry) (*Executor, *session.MemoryStore) {
	t.Helper()
	store := session.NewMemoryStore()
	impl := session.NewImpl(store)
	return New(store, reg, impl), store
}

func seedTask(t *testing.T, store *session.MemoryStore, task session.Task) {
	t.Helper()
	if err := store.SaveTask(context.Background(), task); err != nil {
		t.Fatalf("SaveTask: %v", err)
	}
}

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

// TestExecuteQueryStatusAllSources 全量查询：3 源（2 健康 1 失败），
// Execute 后任务 done，Result 含 3 个元素，失败源 healthy=false 且 error 非空。
func TestExecuteQueryStatusAllSources(t *testing.T) {
	reg := datasource.NewRegistry(
		&fakeSource{name: "mysql", typ: datasource.TypeMySQL, describe: map[string]any{"version": "8.0"}},
		&fakeSource{name: "redis", typ: datasource.TypeRedis, pingErr: errors.New("connection refused")},
		&fakeSource{name: "k8s", typ: datasource.TypeK8s, describe: map[string]any{"nodes": 3}},
	)
	ex, store := newExecutor(t, reg)
	seedTask(t, store, session.Task{
		ID: "t1", Intent: session.IntentQueryStatus, Status: session.TaskPending, Input: map[string]any{},
	})

	if err := ex.Execute(context.Background(), "t1"); err != nil {
		t.Fatalf("Execute: %v", err)
	}

	task, ok := store.GetTask(context.Background(), "t1")
	if !ok {
		t.Fatal("task 不存在")
	}
	if task.Status != session.TaskDone {
		t.Fatalf("status = %q, want %q", task.Status, session.TaskDone)
	}
	items := datasourcesOf(t, task.Result)
	if len(items) != 3 {
		t.Fatalf("len(datasources) = %d, want 3", len(items))
	}
	// 失败源（redis）应 healthy=false + error 非空。
	if items[1]["name"] != "redis" {
		t.Fatalf("items[1].name = %v, want redis", items[1]["name"])
	}
	if items[1]["healthy"] != false {
		t.Fatalf("items[1].healthy = %v, want false", items[1]["healthy"])
	}
	if items[1]["error"] == "" {
		t.Fatal("items[1].error 为空，want 非空")
	}
	// 健康源 type 转为 string。
	if items[0]["type"] != "mysql" || items[2]["type"] != "k8s" {
		t.Fatalf("types = %v/%v, want mysql/k8s", items[0]["type"], items[2]["type"])
	}
	if items[0]["healthy"] != true {
		t.Fatalf("items[0].healthy = %v, want true", items[0]["healthy"])
	}
}

// TestExecuteQueryStatusFilterByName 按 input["name"] 过滤：只返回匹配的 1 个源。
func TestExecuteQueryStatusFilterByName(t *testing.T) {
	reg := datasource.NewRegistry(
		&fakeSource{name: "mysql", typ: datasource.TypeMySQL, describe: map[string]any{}},
		&fakeSource{name: "redis", typ: datasource.TypeRedis, describe: map[string]any{}},
	)
	ex, store := newExecutor(t, reg)
	seedTask(t, store, session.Task{
		ID: "t2", Intent: session.IntentQueryStatus, Status: session.TaskPending,
		Input: map[string]any{"name": "mysql"},
	})

	if err := ex.Execute(context.Background(), "t2"); err != nil {
		t.Fatalf("Execute: %v", err)
	}

	task, _ := store.GetTask(context.Background(), "t2")
	items := datasourcesOf(t, task.Result)
	if len(items) != 1 {
		t.Fatalf("len(datasources) = %d, want 1", len(items))
	}
	if items[0]["name"] != "mysql" {
		t.Fatalf("items[0].name = %v, want mysql", items[0]["name"])
	}
}

// TestExecuteNonQueryStatusRejected 非 query_status intent → rejected + reason 非空，返回 nil。
func TestExecuteNonQueryStatusRejected(t *testing.T) {
	reg := datasource.NewRegistry()
	ex, store := newExecutor(t, reg)
	seedTask(t, store, session.Task{
		ID: "t3", Intent: session.IntentQueryLog, Status: session.TaskPending, Input: map[string]any{},
	})

	if err := ex.Execute(context.Background(), "t3"); err != nil {
		t.Fatalf("Execute = %v, want nil (reject 不是 error)", err)
	}

	task, _ := store.GetTask(context.Background(), "t3")
	if task.Status != session.TaskRejected {
		t.Fatalf("status = %q, want %q", task.Status, session.TaskRejected)
	}
	if task.ErrorReason == nil || *task.ErrorReason == "" {
		t.Fatal("ErrorReason 为空，want 非空拒答原因")
	}
}

// TestExecuteTaskNotFound 任务不存在 → ErrTaskNotFound。
func TestExecuteTaskNotFound(t *testing.T) {
	ex, _ := newExecutor(t, datasource.NewRegistry())
	err := ex.Execute(context.Background(), "missing")
	if !errors.Is(err, session.ErrTaskNotFound) {
		t.Fatalf("Execute = %v, want ErrTaskNotFound", err)
	}
}

// TestExecuteInvalidStatus 已完成任务再执行 → error。
func TestExecuteInvalidStatus(t *testing.T) {
	ex, store := newExecutor(t, datasource.NewRegistry())
	seedTask(t, store, session.Task{
		ID: "t4", Intent: session.IntentQueryStatus, Status: session.TaskDone, Input: map[string]any{},
	})

	if err := ex.Execute(context.Background(), "t4"); err == nil {
		t.Fatal("Execute = nil, want error for non-executable status")
	}
}
