package queryexec

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"

	"aiops/internal/session"
)

// fakeQueryer 记录收到的 sql 与 args，返回预设结果。
type fakeQueryer struct {
	mu     sync.Mutex
	sql    string
	args   []any
	rows   []map[string]any
	err    error
	called int
}

func (f *fakeQueryer) Query(_ context.Context, sql string, args ...any) ([]map[string]any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.called++
	f.sql = sql
	f.args = append([]any(nil), args...)
	return f.rows, f.err
}

func (f *fakeQueryer) snapshot() (string, []any, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sql, append([]any(nil), f.args...), f.called
}

// newExecutor 构造执行器与共享 store/fake queryer（sm 用真实 *session.Impl）。
func newExecutor() (*Executor, *session.MemoryStore, *fakeQueryer) {
	store := session.NewMemoryStore()
	svc := session.New(store)
	q := &fakeQueryer{}
	return New(store, q, svc.(*session.Impl)), store, q
}

// seedTask 写入一个 pending 任务。
func seedTask(t *testing.T, store *session.MemoryStore, id, intent string, input map[string]any) {
	t.Helper()
	if err := store.SaveTask(context.Background(), session.Task{
		ID: id, Intent: intent, Status: session.TaskPending, Input: input,
	}); err != nil {
		t.Fatalf("seed task: %v", err)
	}
}

func TestExecuteQueryMetricDone(t *testing.T) {
	ex, store, q := newExecutor()
	q.rows = []map[string]any{{"name": "cpu", "value": 0.8, "ts": "2026-12-09T00:00:00Z"}}
	seedTask(t, store, "t1", session.IntentQueryMetric, map[string]any{"name": "cpu", "limit": 10})

	if err := ex.Execute(context.Background(), "t1"); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	got, ok := store.GetTask(context.Background(), "t1")
	if !ok {
		t.Fatal("task missing after Execute")
	}
	if got.Status != session.TaskDone {
		t.Fatalf("status = %q, want %q", got.Status, session.TaskDone)
	}
	rows, ok := got.Result["rows"].([]map[string]any)
	if !ok || len(rows) != 1 {
		t.Fatalf("Result rows = %#v", got.Result)
	}
	if rows[0]["name"] != "cpu" {
		t.Fatalf("row name = %v, want cpu", rows[0]["name"])
	}
	if got.ErrorReason != nil {
		t.Fatalf("ErrorReason = %v, want nil", *got.ErrorReason)
	}
}

func TestExecuteQueryLogDone(t *testing.T) {
	ex, store, q := newExecutor()
	q.rows = []map[string]any{{"ts": "t", "level": "ERROR", "message": "boom"}}
	seedTask(t, store, "t2", session.IntentQueryLog, map[string]any{"service": "order", "limit": 20})

	if err := ex.Execute(context.Background(), "t2"); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	got, _ := store.GetTask(context.Background(), "t2")
	if got.Status != session.TaskDone {
		t.Fatalf("status = %q, want %q", got.Status, session.TaskDone)
	}
	if _, ok := got.Result["rows"]; !ok {
		t.Fatalf("Result missing rows: %#v", got.Result)
	}
}

func TestExecuteQueryEventDone(t *testing.T) {
	ex, store, q := newExecutor()
	q.rows = []map[string]any{{"ts": "t", "type": "Warning", "reason": "OOMKilled"}}
	seedTask(t, store, "t-ev", session.IntentQueryEvent, map[string]any{"namespace": "prod", "limit": 5})

	if err := ex.Execute(context.Background(), "t-ev"); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	got, _ := store.GetTask(context.Background(), "t-ev")
	if got.Status != session.TaskDone {
		t.Fatalf("status = %q, want done", got.Status)
	}
	sql, args, _ := q.snapshot()
	if sql != defaultTemplates()[session.IntentQueryEvent] {
		t.Fatalf("sql = %q", sql)
	}
	if !reflect.DeepEqual(args, []any{"prod", 5}) {
		t.Fatalf("args = %#v, want [prod 5]", args)
	}
}

func TestExecuteQueryStatusDone(t *testing.T) {
	ex, store, q := newExecutor()
	q.rows = []map[string]any{{"name": "pay", "status": "up"}}
	seedTask(t, store, "t-st", session.IntentQueryStatus, map[string]any{"service": "pay"})

	if err := ex.Execute(context.Background(), "t-st"); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	got, _ := store.GetTask(context.Background(), "t-st")
	if got.Status != session.TaskDone {
		t.Fatalf("status = %q, want done", got.Status)
	}
	_, args, _ := q.snapshot()
	if !reflect.DeepEqual(args, []any{"pay"}) {
		t.Fatalf("args = %#v, want [pay]", args)
	}
}

func TestExecuteDesignQARejected(t *testing.T) {
	ex, store, q := newExecutor()
	seedTask(t, store, "t-qa", session.IntentDesignQA, map[string]any{})

	if err := ex.Execute(context.Background(), "t-qa"); err != nil {
		t.Fatalf("Execute should reject without error, got %v", err)
	}
	got, _ := store.GetTask(context.Background(), "t-qa")
	if got.Status != session.TaskRejected {
		t.Fatalf("status = %q, want %q", got.Status, session.TaskRejected)
	}
	if got.ErrorReason == nil || *got.ErrorReason == "" {
		t.Fatalf("ErrorReason empty, want non-empty reject reason")
	}
	if _, _, called := q.snapshot(); called != 0 {
		t.Fatalf("queryer called %d times, want 0", called)
	}
}

func TestExecuteUnknownIntentRejected(t *testing.T) {
	ex, store, q := newExecutor()
	seedTask(t, store, "t-unk", "hack_intent", map[string]any{})

	if err := ex.Execute(context.Background(), "t-unk"); err != nil {
		t.Fatalf("Execute should reject without error, got %v", err)
	}
	got, _ := store.GetTask(context.Background(), "t-unk")
	if got.Status != session.TaskRejected {
		t.Fatalf("status = %q, want %q", got.Status, session.TaskRejected)
	}
	if got.ErrorReason == nil || *got.ErrorReason == "" {
		t.Fatal("ErrorReason empty")
	}
	if _, _, called := q.snapshot(); called != 0 {
		t.Fatalf("queryer called %d times, want 0", called)
	}
}

func TestExecuteParameterizedNoInjection(t *testing.T) {
	ex, store, q := newExecutor()
	payload := "'; DROP TABLE x;--"
	seedTask(t, store, "t-inj", session.IntentQueryMetric, map[string]any{"name": payload, "limit": 10})

	if err := ex.Execute(context.Background(), "t-inj"); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	sql, args, _ := q.snapshot()
	wantSQL := defaultTemplates()[session.IntentQueryMetric]
	if sql != wantSQL {
		t.Fatalf("queryer sql = %q, want blessed template unchanged %q", sql, wantSQL)
	}
	if len(args) != 2 {
		t.Fatalf("args = %#v, want 2 params", args)
	}
	if args[0] != payload {
		t.Fatalf("arg0 = %#v, want payload as separate param %q", args[0], payload)
	}
	if args[1] != 10 {
		t.Fatalf("arg1 = %#v, want 10", args[1])
	}
}

func TestExecuteLimitCapped(t *testing.T) {
	ex, store, q := newExecutor()
	seedTask(t, store, "t-cap", session.IntentQueryLog, map[string]any{"service": "order", "limit": 10000})

	if err := ex.Execute(context.Background(), "t-cap"); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	_, args, _ := q.snapshot()
	if len(args) != 2 || args[1] != 100 {
		t.Fatalf("limit arg = %#v, want truncated to 100", args)
	}
}

func TestExecuteQueryErrorFailed(t *testing.T) {
	ex, store, q := newExecutor()
	q.err = errors.New("db down")
	seedTask(t, store, "t-fail", session.IntentQueryStatus, map[string]any{"service": "pay"})

	err := ex.Execute(context.Background(), "t-fail")
	if err == nil {
		t.Fatal("Execute should return query error")
	}
	got, _ := store.GetTask(context.Background(), "t-fail")
	if got.Status != session.TaskFailed {
		t.Fatalf("status = %q, want %q", got.Status, session.TaskFailed)
	}
	if got.ErrorReason == nil || *got.ErrorReason == "" {
		t.Fatal("ErrorReason empty")
	}
}

func TestExecuteTaskNotFound(t *testing.T) {
	ex, _, _ := newExecutor()
	err := ex.Execute(context.Background(), "nope")
	if !errors.Is(err, session.ErrTaskNotFound) {
		t.Fatalf("error = %v, want ErrTaskNotFound", err)
	}
}

func TestExecuteWrongStatusError(t *testing.T) {
	ex, store, _ := newExecutor()
	if err := store.SaveTask(context.Background(), session.Task{
		ID: "t-done", Intent: session.IntentQueryMetric, Status: session.TaskDone,
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := ex.Execute(context.Background(), "t-done"); err == nil {
		t.Fatal("Execute should error on non-pending/running task")
	}
}
