package alert

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// Sender 模拟 IM 投递；真实 IM 适配器二期接入。
type Sender interface {
	Send(ctx context.Context, d Dispatch) error
}

// DispatchSummary 是一次批量投递的汇总结果。
type DispatchSummary struct {
	Sent       int
	Failed     int
	Suppressed int
	Message    string
}

// rateLimiter 令牌桶：容量 30，每秒补 0.5（30/min）。
type rateLimiter struct {
	mu           sync.Mutex
	tokens       float64
	capacity     float64
	refillPerSec float64
	lastRefill   time.Time
	now          func() time.Time
}

func newRateLimiter(capacity int, refillPerSec float64, now func() time.Time) *rateLimiter {
	return &rateLimiter{
		tokens:       float64(capacity),
		capacity:     float64(capacity),
		refillPerSec: refillPerSec,
		lastRefill:   now(),
		now:          now,
	}
}

func (rl *rateLimiter) Allow() bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	now := rl.now()
	elapsed := now.Sub(rl.lastRefill).Seconds()
	if elapsed > 0 {
		rl.tokens += elapsed * rl.refillPerSec
		if rl.tokens > rl.capacity {
			rl.tokens = rl.capacity
		}
		rl.lastRefill = now
	}
	if rl.tokens >= 1 {
		rl.tokens--
		return true
	}
	return false
}

// Dispatch 投递单条 dispatch（走令牌桶）。
func (impl *Impl) Dispatch(ctx context.Context, req DispatchReq) (DispatchResult, error) {
	d, ok := impl.store.GetDispatch(ctx, req.DispatchID)
	if !ok {
		return DispatchResult{}, ErrNotFound
	}
	if d.Status != DispatchPending {
		return DispatchResult{Status: d.Status, RetryCount: d.RetryCount}, nil
	}
	if !impl.limiter().Allow() {
		return DispatchResult{Status: DispatchPending, RetryCount: d.RetryCount}, nil
	}
	_ = impl.deliver(ctx, d)
	d2, _ := impl.store.GetDispatch(ctx, req.DispatchID)
	return DispatchResult{Status: d2.Status, RetryCount: d2.RetryCount}, nil
}

// DispatchPending 消费 outbox：取 pending（severity 降序），经令牌桶逐个投递；
// 积压超阈值时把多余 pending 标记 suppressed 并返回合并摘要。
func (impl *Impl) DispatchPending(ctx context.Context) (DispatchSummary, error) {
	pending, err := impl.store.ListPendingDispatch(ctx)
	if err != nil {
		return DispatchSummary{}, err
	}
	limit := impl.backlogLimit
	if limit <= 0 {
		limit = defaultBacklogLimit
	}
	summary := DispatchSummary{}
	for i, d := range pending {
		if i >= limit {
			d.Status = DispatchSuppressed
			_ = impl.store.UpdateDispatch(ctx, d)
			summary.Suppressed++
			continue
		}
		if !impl.limiter().Allow() {
			continue // 被限流，保持 pending 待下一轮。
		}
		if err := impl.deliver(ctx, d); err != nil {
			summary.Failed++
			continue
		}
		summary.Sent++
	}
	if summary.Suppressed > 0 {
		summary.Message = fmt.Sprintf("积压超阈值，合并摘要：已投递 %d 条，%d 条降级为摘要", summary.Sent, summary.Suppressed)
	}
	return summary, nil
}

// deliver 投递单条；失败按指数退避重入队（delay = 2^retry_count 秒，方案 7.2.2），
// 超过上限置 failed；成功投递清零重试计数。
func (impl *Impl) deliver(ctx context.Context, d Dispatch) error {
	// MVP：未注入 IM 适配器时直接出队标记 sent。
	if impl.sender != nil {
		if err := impl.sender.Send(ctx, d); err != nil {
			// retry_count 从 0 起：首次失败退避 2^0=1s，再失败 2s、4s...
			delay := time.Duration(1<<uint(d.RetryCount)) * time.Second
			d.RetryCount++
			if d.RetryCount > defaultMaxRetries {
				d.Status = DispatchFailed
			} else {
				d.Status = DispatchPending
				if err := impl.store.ScheduleRetry(ctx, d.ID, impl.now().Add(delay)); err != nil {
					return err
				}
			}
			if err := impl.store.UpdateDispatch(ctx, d); err != nil {
				return err
			}
			return err
		}
	}
	now := impl.now()
	d.Status = DispatchSent
	d.DeliveredAt = &now
	d.RetryCount = 0
	_ = impl.store.UpdateDispatch(ctx, d)
	return nil
}
