package audit

import (
	"context"
	"errors"
)

var (
	// ErrWhoRequired 标记审计事件缺少操作者字段（fail-closed）。
	ErrWhoRequired = errors.New("audit: event Who is required")
	// ErrWhatRequired 标记审计事件缺少动作字段（fail-closed）。
	ErrWhatRequired = errors.New("audit: event What is required")
)

// Impl 是 Service 的真实实现，将审计事件写入 Store。
type Impl struct {
	store Store
}

var _ Service = (*Impl)(nil)

// New 构造一个基于给定 Store 的审计 Service。
func New(store Store) Service {
	return &Impl{store: store}
}

// Record 落一条审计事件。审计是安全横切：Who / What 缺失时 fail-closed，
// 返回 error 且不落库；否则追加到 Store 并向上传播其结果。
func (i *Impl) Record(ctx context.Context, ev AuditEvent) error {
	if ev.Who == "" {
		return ErrWhoRequired
	}
	if ev.What == "" {
		return ErrWhatRequired
	}
	return i.store.Append(ctx, ev)
}
