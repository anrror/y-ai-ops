package mockim

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"aiops/internal/session"
)

// fakeDoneExec 返回一个 ExecFunc：把任务推进到 done 并写入 Result。
func fakeDoneExec(store *session.MemoryStore, impl *session.Impl) ExecFunc {
	return func(ctx context.Context, taskID string) error {
		if err := impl.TransitionTask(ctx, taskID, session.TaskPending, session.TaskRunning); err != nil {
			return err
		}
		if err := impl.TransitionTask(ctx, taskID, session.TaskRunning, session.TaskDone); err != nil {
			return err
		}
		t, ok := store.GetTask(ctx, taskID)
		if !ok {
			return fmt.Errorf("task %s not found", taskID)
		}
		t.Result = map[string]any{"answer": "cpu 90%"}
		return store.SaveTask(ctx, t)
	}
}

func TestSend_Success(t *testing.T) {
	store := session.NewMemoryStore()
	impl := session.NewImpl(store)
	a := New(impl, impl, fakeDoneExec(store, impl))
	ctx := context.Background()

	res, err := a.Send(ctx, "user-1", session.IntentQueryMetric, map[string]any{"q": "P0 主机负载"})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if res.Status != session.TaskDone {
		t.Fatalf("status = %q, want %q", res.Status, session.TaskDone)
	}
	if got := res.Result["answer"]; got != "cpu 90%" {
		t.Fatalf("result[answer] = %v, want %q", got, "cpu 90%")
	}

	// Send 后 GetTask 能取到最终状态。
	final, err := impl.GetTask(ctx, session.GetTaskReq{TaskID: res.TaskID})
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if final.Status != session.TaskDone {
		t.Fatalf("GetTask status = %q, want %q", final.Status, session.TaskDone)
	}
}

func TestSend_ReusesSession(t *testing.T) {
	store := session.NewMemoryStore()
	impl := session.NewImpl(store)
	a := New(impl, impl, fakeDoneExec(store, impl))
	ctx := context.Background()

	r1, err := a.Send(ctx, "user-reuse", session.IntentQueryMetric, map[string]any{"q": "a"})
	if err != nil {
		t.Fatalf("Send #1: %v", err)
	}
	r2, err := a.Send(ctx, "user-reuse", session.IntentQueryMetric, map[string]any{"q": "b"})
	if err != nil {
		t.Fatalf("Send #2: %v", err)
	}

	t1, ok := store.GetTask(ctx, r1.TaskID)
	if !ok {
		t.Fatalf("task %s not found", r1.TaskID)
	}
	t2, ok := store.GetTask(ctx, r2.TaskID)
	if !ok {
		t.Fatalf("task %s not found", r2.TaskID)
	}
	if t1.SessionID != t2.SessionID {
		t.Fatalf("same userID must reuse session: %q vs %q", t1.SessionID, t2.SessionID)
	}
}

func TestSend_ExecError(t *testing.T) {
	store := session.NewMemoryStore()
	impl := session.NewImpl(store)
	wantErr := errors.New("exec boom")
	a := New(impl, impl, func(ctx context.Context, taskID string) error { return wantErr })
	ctx := context.Background()

	_, err := a.Send(ctx, "user-err", session.IntentQueryLog, map[string]any{"q": "x"})
	if err == nil {
		t.Fatal("expected error when exec fails")
	}
	if !errors.Is(err, wantErr) {
		t.Fatalf("error = %v, want wrapped %v", err, wantErr)
	}
}

func TestSend_NilExecStaysPending(t *testing.T) {
	store := session.NewMemoryStore()
	impl := session.NewImpl(store)
	a := New(impl, impl, nil)
	ctx := context.Background()

	res, err := a.Send(ctx, "user-nil", session.IntentQueryStatus, map[string]any{"q": "x"})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if res.Status != session.TaskPending {
		t.Fatalf("status = %q, want %q", res.Status, session.TaskPending)
	}
}

func TestSend_DifferentUsersCreateSessions(t *testing.T) {
	store := session.NewMemoryStore()
	impl := session.NewImpl(store)
	a := New(impl, impl, fakeDoneExec(store, impl))
	ctx := context.Background()

	r1, err := a.Send(ctx, "user-a", session.IntentQueryMetric, map[string]any{"q": "a"})
	if err != nil {
		t.Fatalf("Send #1: %v", err)
	}
	r2, err := a.Send(ctx, "user-b", session.IntentQueryMetric, map[string]any{"q": "b"})
	if err != nil {
		t.Fatalf("Send #2: %v", err)
	}

	t1, ok := store.GetTask(ctx, r1.TaskID)
	if !ok {
		t.Fatalf("task %s not found", r1.TaskID)
	}
	t2, ok := store.GetTask(ctx, r2.TaskID)
	if !ok {
		t.Fatalf("task %s not found", r2.TaskID)
	}
	if t1.SessionID == t2.SessionID {
		t.Fatalf("different userID must create different sessions, both %q", t1.SessionID)
	}
}
