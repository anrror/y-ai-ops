package session

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestOpenSession_New(t *testing.T) {
	svc := New(NewMemoryStore())
	ctx := context.Background()

	s, err := svc.OpenSession(ctx, OpenReq{Channel: ChannelWecomDM, ChannelRef: "user-1", IdentityID: "ident-1"})
	if err != nil {
		t.Fatalf("OpenSession: %v", err)
	}
	if s.ID == "" {
		t.Fatal("expected non-empty session ID")
	}
	if s.Status != SessionActive {
		t.Fatalf("status = %q, want %q", s.Status, SessionActive)
	}
	if s.Channel != ChannelWecomDM || s.ChannelRef != "user-1" || s.IdentityID != "ident-1" {
		t.Fatalf("unexpected session fields: %+v", s)
	}
	if s.CreatedAt.IsZero() || s.LastActiveAt.IsZero() {
		t.Fatalf("timestamps should be set: created=%v last=%v", s.CreatedAt, s.LastActiveAt)
	}
}

func TestOpenSession_RecoverRefreshesLastActive(t *testing.T) {
	store := NewMemoryStore()
	svc := New(store)
	ctx := context.Background()

	first, err := svc.OpenSession(ctx, OpenReq{Channel: ChannelWecomGroup, ChannelRef: "room-9"})
	if err != nil {
		t.Fatalf("OpenSession: %v", err)
	}

	// 人为把 LastActiveAt 拨回 5 分钟（TTL 内），验证恢复时会刷新。
	first.LastActiveAt = time.Now().Add(-5 * time.Minute)
	if err := store.SaveSession(ctx, first); err != nil {
		t.Fatalf("SaveSession: %v", err)
	}

	second, err := svc.OpenSession(ctx, OpenReq{Channel: ChannelWecomGroup, ChannelRef: "room-9"})
	if err != nil {
		t.Fatalf("OpenSession (recover): %v", err)
	}
	if second.ID != first.ID {
		t.Fatalf("recover returned different session: %q vs %q", second.ID, first.ID)
	}
	if second.Status != SessionActive {
		t.Fatalf("status = %q, want active", second.Status)
	}
	if !second.LastActiveAt.After(first.LastActiveAt) {
		t.Fatalf("LastActiveAt not refreshed: %v <= %v", second.LastActiveAt, first.LastActiveAt)
	}
}

func TestOpenSession_InvalidChannel(t *testing.T) {
	svc := New(NewMemoryStore())
	_, err := svc.OpenSession(context.Background(), OpenReq{Channel: "nope", ChannelRef: "x"})
	if err == nil {
		t.Fatal("expected error for invalid channel")
	}
	if !errors.Is(err, ErrInvalidChannel) {
		t.Fatalf("error = %v, want ErrInvalidChannel", err)
	}
}

// TestOpenSession_TTLExpiredCreatesNew 超 TTL 的会话恢复时新建而非恢复，
// 且旧会话置 expired。
func TestOpenSession_TTLExpiredCreatesNew(t *testing.T) {
	store := NewMemoryStore()
	svc := NewWithTTL(store, 10*time.Minute)
	ctx := context.Background()

	first, err := svc.OpenSession(ctx, OpenReq{Channel: ChannelWecomGroup, ChannelRef: "room-ttl"})
	if err != nil {
		t.Fatalf("OpenSession: %v", err)
	}
	first.LastActiveAt = time.Now().Add(-time.Hour)
	if err := store.SaveSession(ctx, first); err != nil {
		t.Fatalf("SaveSession: %v", err)
	}

	second, err := svc.OpenSession(ctx, OpenReq{Channel: ChannelWecomGroup, ChannelRef: "room-ttl"})
	if err != nil {
		t.Fatalf("OpenSession (reopen): %v", err)
	}
	if second.ID == first.ID {
		t.Fatalf("expired session must create new, got same ID %q", second.ID)
	}
	if second.Status != SessionActive {
		t.Fatalf("new session status = %q, want active", second.Status)
	}
	old, ok := store.GetSession(ctx, first.ID)
	if !ok {
		t.Fatal("old session should still exist after expiry")
	}
	if old.Status != SessionExpired {
		t.Fatalf("old session status = %q, want %q", old.Status, SessionExpired)
	}
}

func TestCloseSession_Expires(t *testing.T) {
	store := NewMemoryStore()
	svc := New(store)
	ctx := context.Background()

	s, err := svc.OpenSession(ctx, OpenReq{Channel: ChannelQQ, ChannelRef: "qq-1"})
	if err != nil {
		t.Fatalf("OpenSession: %v", err)
	}
	ack, err := svc.CloseSession(ctx, CloseReq{SessionID: s.ID})
	if err != nil {
		t.Fatalf("CloseSession: %v", err)
	}
	if !ack.OK {
		t.Fatal("ack.OK = false, want true")
	}
	got, ok := store.GetSession(ctx, s.ID)
	if !ok {
		t.Fatal("session should still exist after close")
	}
	if got.Status != SessionExpired {
		t.Fatalf("status = %q, want %q", got.Status, SessionExpired)
	}
}

func TestCloseSession_NotFound(t *testing.T) {
	svc := New(NewMemoryStore())
	_, err := svc.CloseSession(context.Background(), CloseReq{SessionID: "missing"})
	if !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("error = %v, want ErrSessionNotFound", err)
	}
}

func TestSubmitTask_CreatesPendingAndRefreshes(t *testing.T) {
	store := NewMemoryStore()
	svc := New(store)
	ctx := context.Background()

	s, _ := svc.OpenSession(ctx, OpenReq{Channel: ChannelWecomDM, ChannelRef: "user-2"})
	s.LastActiveAt = time.Now().Add(-time.Hour)
	if err := store.SaveSession(ctx, s); err != nil {
		t.Fatalf("SaveSession: %v", err)
	}

	input := map[string]any{"q": "P0 主机负载"}
	task, err := svc.SubmitTask(ctx, SubmitReq{SessionID: s.ID, Intent: IntentQueryMetric, Input: input})
	if err != nil {
		t.Fatalf("SubmitTask: %v", err)
	}
	if task.ID == "" {
		t.Fatal("expected task ID")
	}
	if task.Status != TaskPending {
		t.Fatalf("status = %q, want %q", task.Status, TaskPending)
	}
	if task.SessionID != s.ID || task.Intent != IntentQueryMetric {
		t.Fatalf("unexpected task fields: %+v", task)
	}
	if task.CreatedAt.IsZero() {
		t.Fatal("CreatedAt should be set")
	}

	updated, _ := store.GetSession(ctx, s.ID)
	if !updated.LastActiveAt.After(s.LastActiveAt) {
		t.Fatalf("session LastActiveAt not refreshed by SubmitTask")
	}
}

func TestSubmitTask_SessionNotFound(t *testing.T) {
	svc := New(NewMemoryStore())
	_, err := svc.SubmitTask(context.Background(), SubmitReq{SessionID: "missing", Intent: IntentQueryLog})
	if !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("error = %v, want ErrSessionNotFound", err)
	}
}

func TestSubmitTask_SessionExpired(t *testing.T) {
	svc := New(NewMemoryStore())
	ctx := context.Background()
	s, _ := svc.OpenSession(ctx, OpenReq{Channel: ChannelQQ, ChannelRef: "qq-2"})
	_, _ = svc.CloseSession(ctx, CloseReq{SessionID: s.ID})
	_, err := svc.SubmitTask(ctx, SubmitReq{SessionID: s.ID, Intent: IntentQueryLog})
	if !errors.Is(err, ErrSessionInactive) {
		t.Fatalf("error = %v, want ErrSessionInactive", err)
	}
}

func TestSubmitTask_InvalidIntent(t *testing.T) {
	svc := New(NewMemoryStore())
	ctx := context.Background()
	s, _ := svc.OpenSession(ctx, OpenReq{Channel: ChannelWecomDM, ChannelRef: "user-3"})
	_, err := svc.SubmitTask(ctx, SubmitReq{SessionID: s.ID, Intent: "hack"})
	if !errors.Is(err, ErrInvalidIntent) {
		t.Fatalf("error = %v, want ErrInvalidIntent", err)
	}
}

func TestGetTask_Hit(t *testing.T) {
	svc := New(NewMemoryStore())
	ctx := context.Background()
	s, _ := svc.OpenSession(ctx, OpenReq{Channel: ChannelWecomDM, ChannelRef: "user-4"})
	task, _ := svc.SubmitTask(ctx, SubmitReq{SessionID: s.ID, Intent: IntentQueryStatus})

	res, err := svc.GetTask(ctx, GetTaskReq{TaskID: task.ID})
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if res.TaskID != task.ID || res.Status != TaskPending {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestGetTask_NotFound(t *testing.T) {
	svc := New(NewMemoryStore())
	_, err := svc.GetTask(context.Background(), GetTaskReq{TaskID: "missing"})
	if !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("error = %v, want ErrTaskNotFound", err)
	}
}

func TestRejectTask_SetsReason(t *testing.T) {
	svc := New(NewMemoryStore())
	ctx := context.Background()
	s, _ := svc.OpenSession(ctx, OpenReq{Channel: ChannelWecomDM, ChannelRef: "user-5"})
	task, _ := svc.SubmitTask(ctx, SubmitReq{SessionID: s.ID, Intent: IntentQueryMetric})

	ack, err := svc.RejectTask(ctx, RejectReq{TaskID: task.ID, Reason: "无权限：请到 X 系统申请"})
	if err != nil {
		t.Fatalf("RejectTask: %v", err)
	}
	if !ack.OK {
		t.Fatal("ack.OK = false, want true")
	}
	res, _ := svc.GetTask(ctx, GetTaskReq{TaskID: task.ID})
	if res.Status != TaskRejected {
		t.Fatalf("status = %q, want %q", res.Status, TaskRejected)
	}
	if res.ErrorReason != "无权限：请到 X 系统申请" {
		t.Fatalf("ErrorReason = %q", res.ErrorReason)
	}
}

func TestRejectTask_EmptyReason(t *testing.T) {
	svc := New(NewMemoryStore())
	ctx := context.Background()
	s, _ := svc.OpenSession(ctx, OpenReq{Channel: ChannelWecomDM, ChannelRef: "user-6"})
	task, _ := svc.SubmitTask(ctx, SubmitReq{SessionID: s.ID, Intent: IntentQueryMetric})

	_, err := svc.RejectTask(ctx, RejectReq{TaskID: task.ID})
	if !errors.Is(err, ErrReasonRequired) {
		t.Fatalf("error = %v, want ErrReasonRequired", err)
	}
}

func TestRejectTask_NotFound(t *testing.T) {
	svc := New(NewMemoryStore())
	_, err := svc.RejectTask(context.Background(), RejectReq{TaskID: "missing", Reason: "x"})
	if !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("error = %v, want ErrTaskNotFound", err)
	}
}

// TestRejectTask_NotRejectable 仅 pending/running 可拒绝；done 返回 ErrTaskNotRejectable。
func TestRejectTask_NotRejectable(t *testing.T) {
	svc := New(NewMemoryStore())
	impl := svc.(*Impl)
	ctx := context.Background()
	s, _ := svc.OpenSession(ctx, OpenReq{Channel: ChannelWecomDM, ChannelRef: "user-rej"})
	task, _ := svc.SubmitTask(ctx, SubmitReq{SessionID: s.ID, Intent: IntentQueryLog})

	if err := impl.TransitionTask(ctx, task.ID, TaskPending, TaskRunning); err != nil {
		t.Fatalf("pending->running: %v", err)
	}
	if err := impl.TransitionTask(ctx, task.ID, TaskRunning, TaskDone); err != nil {
		t.Fatalf("running->done: %v", err)
	}

	_, err := svc.RejectTask(ctx, RejectReq{TaskID: task.ID, Reason: "too late"})
	if !errors.Is(err, ErrTaskNotRejectable) {
		t.Fatalf("error = %v, want ErrTaskNotRejectable", err)
	}
	res, _ := svc.GetTask(ctx, GetTaskReq{TaskID: task.ID})
	if res.Status != TaskDone {
		t.Fatalf("done task status must not change on rejected reject, got %q", res.Status)
	}
}

func TestTransitionTask_LegalPath(t *testing.T) {
	svc := New(NewMemoryStore())
	impl, ok := svc.(*Impl)
	if !ok {
		t.Fatalf("New returned %T, want *Impl", svc)
	}
	ctx := context.Background()
	s, _ := svc.OpenSession(ctx, OpenReq{Channel: ChannelWecomDM, ChannelRef: "user-7"})
	task, _ := svc.SubmitTask(ctx, SubmitReq{SessionID: s.ID, Intent: IntentQueryLog})

	if err := impl.TransitionTask(ctx, task.ID, TaskPending, TaskRunning); err != nil {
		t.Fatalf("pending->running: %v", err)
	}
	if err := impl.TransitionTask(ctx, task.ID, TaskRunning, TaskDone); err != nil {
		t.Fatalf("running->done: %v", err)
	}
	res, _ := svc.GetTask(ctx, GetTaskReq{TaskID: task.ID})
	if res.Status != TaskDone {
		t.Fatalf("status = %q, want %q", res.Status, TaskDone)
	}
}

func TestTransitionTask_IllegalTransition(t *testing.T) {
	svc := New(NewMemoryStore())
	impl := svc.(*Impl)
	ctx := context.Background()
	s, _ := svc.OpenSession(ctx, OpenReq{Channel: ChannelWecomDM, ChannelRef: "user-8"})
	task, _ := svc.SubmitTask(ctx, SubmitReq{SessionID: s.ID, Intent: IntentQueryEvent})
	if err := impl.TransitionTask(ctx, task.ID, TaskPending, TaskRunning); err != nil {
		t.Fatalf("pending->running: %v", err)
	}
	if err := impl.TransitionTask(ctx, task.ID, TaskRunning, TaskDone); err != nil {
		t.Fatalf("running->done: %v", err)
	}
	err := impl.TransitionTask(ctx, task.ID, TaskDone, TaskRunning)
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("error = %v, want ErrInvalidTransition", err)
	}
}

func TestTransitionTask_WrongFrom(t *testing.T) {
	svc := New(NewMemoryStore())
	impl := svc.(*Impl)
	ctx := context.Background()
	s, _ := svc.OpenSession(ctx, OpenReq{Channel: ChannelWecomDM, ChannelRef: "user-9"})
	task, _ := svc.SubmitTask(ctx, SubmitReq{SessionID: s.ID, Intent: IntentQueryLog})
	// 当前是 pending，却声称 from=running。
	err := impl.TransitionTask(ctx, task.ID, TaskRunning, TaskDone)
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("error = %v, want ErrInvalidTransition", err)
	}
}
