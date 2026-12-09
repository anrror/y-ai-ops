package session

import "context"

// SessionService 会话生命周期（方案 8.2.4）。
type SessionService interface {
	// OpenSession 会话开启/恢复。
	OpenSession(ctx context.Context, req OpenReq) (Session, error)
	// CloseSession TTL 过期/主动关闭。
	CloseSession(ctx context.Context, req CloseReq) (Ack, error)
}

// TaskService 异步任务（方案 8.2.4）。
type TaskService interface {
	// SubmitTask IM 回调进来 → 5s 内 Ack。
	SubmitTask(ctx context.Context, req SubmitReq) (Task, error)
	// GetTask 查询任务结果。
	GetTask(ctx context.Context, req GetTaskReq) (TaskResult, error)
	// RejectTask 拒答（附原因+下一步）。
	RejectTask(ctx context.Context, req RejectReq) (Ack, error)
}

type OpenReq struct {
	Channel    string
	ChannelRef string
	IdentityID string
}

type CloseReq struct {
	SessionID string
}

type SubmitReq struct {
	SessionID string
	Intent    string
	Input     map[string]any
}

type GetTaskReq struct {
	TaskID string
}

type TaskResult struct {
	TaskID      string
	Status      string
	Result      map[string]any
	ErrorReason string
}

type RejectReq struct {
	TaskID string
	Reason string
}

type Ack struct {
	OK bool
}
