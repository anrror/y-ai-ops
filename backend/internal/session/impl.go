package session

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"
)

// 哨兵错误。
var (
	ErrSessionNotFound   = errors.New("session: session not found")
	ErrSessionInactive   = errors.New("session: session not active")
	ErrTaskNotFound      = errors.New("session: task not found")
	ErrTaskNotRejectable = errors.New("session: task not rejectable")
	ErrInvalidChannel    = errors.New("session: invalid channel")
	ErrInvalidIntent     = errors.New("session: invalid intent")
	ErrInvalidTransition = errors.New("session: invalid task transition")
	ErrReasonRequired    = errors.New("session: reject reason required")
)

// Service 同时满足 SessionService 与 TaskService。
type Service interface {
	SessionService
	TaskService
}

// defaultSessionTTL 会话无交互过期阈值（方案 8.2.3：30 分钟）。
const defaultSessionTTL = 30 * time.Minute

// Impl 是 Service 的真实实现。
type Impl struct {
	store      Store
	ttl        time.Duration
	sessionSeq atomic.Uint64
	taskSeq    atomic.Uint64
}

// New 构造 Service 实现（TTL 默认 30 分钟）。
func New(store Store) Service {
	return NewImpl(store)
}

// NewImpl 返回具体 *Impl，供装配层访问 Service 接口之外的 TransitionTask。
func NewImpl(store Store) *Impl {
	return &Impl{store: store, ttl: defaultSessionTTL}
}

// NewWithTTL 构造 Service 实现并注入会话 TTL。
func NewWithTTL(store Store, ttl time.Duration) Service {
	return NewImplWithTTL(store, ttl)
}

// NewImplWithTTL 返回具体 *Impl 并注入会话 TTL。
func NewImplWithTTL(store Store, ttl time.Duration) *Impl {
	if ttl <= 0 {
		ttl = defaultSessionTTL
	}
	return &Impl{store: store, ttl: ttl}
}

var (
	_ SessionService = (*Impl)(nil)
	_ TaskService    = (*Impl)(nil)
	_ Service        = (*Impl)(nil)
)

var validChannels = map[string]struct{}{
	ChannelWecomDM:        {},
	ChannelWecomGroup:     {},
	ChannelDingtalkStream: {},
	ChannelQQ:             {},
}

var validIntents = map[string]struct{}{
	IntentQueryMetric: {},
	IntentQueryLog:    {},
	IntentQueryEvent:  {},
	IntentQueryStatus: {},
	IntentDesignQA:    {},
}

// allowedTransitions 合法状态迁移表。
var allowedTransitions = map[[2]string]bool{
	{TaskPending, TaskRunning}: true,
	{TaskRunning, TaskDone}:    true,
	{TaskRunning, TaskFailed}:  true,
}

func (s *Impl) OpenSession(ctx context.Context, req OpenReq) (Session, error) {
	if _, ok := validChannels[req.Channel]; !ok {
		return Session{}, fmt.Errorf("%w: %q", ErrInvalidChannel, req.Channel)
	}
	now := time.Now()
	if existing, ok := s.store.FindActiveSession(ctx, req.Channel, req.ChannelRef); ok {
		if now.Sub(existing.LastActiveAt) <= s.ttl {
			existing.LastActiveAt = now
			if err := s.store.SaveSession(ctx, existing); err != nil {
				return Session{}, err
			}
			return existing, nil
		}
		// TTL 过期：旧会话置 expired，下面新建会话。
		existing.Status = SessionExpired
		if err := s.store.SaveSession(ctx, existing); err != nil {
			return Session{}, err
		}
	}
	sess := Session{
		ID:           fmt.Sprintf("session-%d", s.sessionSeq.Add(1)),
		Channel:      req.Channel,
		ChannelRef:   req.ChannelRef,
		IdentityID:   req.IdentityID,
		Status:       SessionActive,
		Context:      map[string]any{},
		CreatedAt:    now,
		LastActiveAt: now,
	}
	if err := s.store.SaveSession(ctx, sess); err != nil {
		return Session{}, err
	}
	return sess, nil
}

func (s *Impl) CloseSession(ctx context.Context, req CloseReq) (Ack, error) {
	sess, ok := s.store.GetSession(ctx, req.SessionID)
	if !ok {
		return Ack{}, ErrSessionNotFound
	}
	sess.Status = SessionExpired
	if err := s.store.SaveSession(ctx, sess); err != nil {
		return Ack{}, err
	}
	return Ack{OK: true}, nil
}

func (s *Impl) SubmitTask(ctx context.Context, req SubmitReq) (Task, error) {
	sess, ok := s.store.GetSession(ctx, req.SessionID)
	if !ok {
		return Task{}, ErrSessionNotFound
	}
	if sess.Status != SessionActive {
		return Task{}, ErrSessionInactive
	}
	if _, ok := validIntents[req.Intent]; !ok {
		return Task{}, fmt.Errorf("%w: %q", ErrInvalidIntent, req.Intent)
	}

	now := time.Now()
	task := Task{
		ID:        fmt.Sprintf("task-%d", s.taskSeq.Add(1)),
		SessionID: req.SessionID,
		Intent:    req.Intent,
		Status:    TaskPending,
		Input:     req.Input,
		CreatedAt: now,
	}
	if err := s.store.SaveTask(ctx, task); err != nil {
		return Task{}, err
	}

	// 提交任务同时刷新会话活跃时间。
	sess.LastActiveAt = now
	if err := s.store.SaveSession(ctx, sess); err != nil {
		return Task{}, err
	}

	return task, nil
}

func (s *Impl) GetTask(ctx context.Context, req GetTaskReq) (TaskResult, error) {
	t, ok := s.store.GetTask(ctx, req.TaskID)
	if !ok {
		return TaskResult{}, ErrTaskNotFound
	}
	res := TaskResult{
		TaskID: t.ID,
		Status: t.Status,
		Result: t.Result,
	}
	if t.ErrorReason != nil {
		res.ErrorReason = *t.ErrorReason
	}
	return res, nil
}

func (s *Impl) RejectTask(ctx context.Context, req RejectReq) (Ack, error) {
	if req.Reason == "" {
		return Ack{}, ErrReasonRequired
	}
	t, ok := s.store.GetTask(ctx, req.TaskID)
	if !ok {
		return Ack{}, ErrTaskNotFound
	}
	if t.Status != TaskPending && t.Status != TaskRunning {
		return Ack{}, ErrTaskNotRejectable
	}
	reason := req.Reason
	t.Status = TaskRejected
	t.ErrorReason = &reason
	if err := s.store.SaveTask(ctx, t); err != nil {
		return Ack{}, err
	}
	return Ack{OK: true}, nil
}

// TransitionTask 校验并执行 from→to 状态迁移，供 worker 消费侧推进状态机。
func (s *Impl) TransitionTask(ctx context.Context, taskID, from, to string) error {
	t, ok := s.store.GetTask(ctx, taskID)
	if !ok {
		return ErrTaskNotFound
	}
	if t.Status != from {
		return fmt.Errorf("%w: expected status %q, got %q", ErrInvalidTransition, from, t.Status)
	}
	if !allowedTransitions[[2]string{from, to}] {
		return fmt.Errorf("%w: %q -> %q", ErrInvalidTransition, from, to)
	}

	now := time.Now()
	t.Status = to
	if to == TaskRunning {
		t.StartedAt = &now
	}
	if to == TaskDone || to == TaskFailed {
		t.FinishedAt = &now
	}
	if err := s.store.SaveTask(ctx, t); err != nil {
		return err
	}
	return nil
}
