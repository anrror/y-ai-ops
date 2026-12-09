// Package mockim 提供模拟 IM 平台接入的适配器，串起「用户消息 → 开会话 →
// 提交任务 → 异步执行 → 回推结果」的完整链路，让上层像接入真实 IM 一样工作。
// 真实 IM 接入时，Adapter.Send 被真实 webhook 回调替换，session/task/exec 链路不变。
package mockim

import (
	"context"
	"fmt"

	"aiops/internal/session"
)

// ExecFunc 执行一个任务（由装配层注入 queryexec/dsquery 的执行函数）。
type ExecFunc func(ctx context.Context, taskID string) error

// Adapter 模拟 IM 平台接入：接收用户消息 → 开会话 → 提交任务 → 异步执行 → 回推结果。
type Adapter struct {
	sessions session.SessionService
	tasks    session.TaskService
	exec     ExecFunc
}

// New 构造 Adapter。s 与 t 通常为同一 session 实例。
func New(s session.SessionService, t session.TaskService, exec ExecFunc) *Adapter {
	return &Adapter{sessions: s, tasks: t, exec: exec}
}

// Send 模拟一条用户 IM 消息（同步返回最终任务结果，内部走完整异步链路）：
//  1. OpenSession（channel 固定 wecom_dm，channelRef=userID，恢复或新建）
//  2. SubmitTask（intent + input）→ 得到 pending task（对应 IM 的 5s ack 语义）
//  3. 调 exec(taskID) 异步执行（模拟 worker 消费）
//  4. GetTask(taskID) 取最终结果（done/failed/rejected）
//  5. 返回 TaskResult（对应 IM 主动回推）
//
// 任何一步出错（会话不存在/提交失败/执行失败）都返回 error。
func (a *Adapter) Send(ctx context.Context, userID, intent string, input map[string]any) (session.TaskResult, error) {
	// 1. OpenSession：固定 wecom_dm 渠道；会话已存在则恢复，MVP 忽略恢复的会话 ID。
	sess, err := a.sessions.OpenSession(ctx, session.OpenReq{
		Channel:    session.ChannelWecomDM,
		ChannelRef: userID,
		IdentityID: userID,
	})
	if err != nil {
		return session.TaskResult{}, fmt.Errorf("mockim: open session: %w", err)
	}

	// 2. SubmitTask：得到 pending 任务。
	task, err := a.tasks.SubmitTask(ctx, session.SubmitReq{
		SessionID: sess.ID,
		Intent:    intent,
		Input:     input,
	})
	if err != nil {
		return session.TaskResult{}, fmt.Errorf("mockim: submit task: %w", err)
	}

	// 执行器可能同步拒绝/失败：直接回读最终结果。
	if task.Status == session.TaskRejected || task.Status == session.TaskFailed {
		return a.getTask(ctx, task.ID)
	}

	// 3. 异步执行（模拟 worker 消费）；exec 为 nil 时任务停在 pending（已受理待处理）。
	if a.exec != nil {
		if err := a.exec(ctx, task.ID); err != nil {
			return session.TaskResult{}, fmt.Errorf("mockim: exec task %s: %w", task.ID, err)
		}
	}

	// 4. GetTask 取最终结果；返回前不额外轮询（exec 同步执行，执行完再 GetTask）。
	return a.getTask(ctx, task.ID)
}

// getTask 回读任务最终结果。
func (a *Adapter) getTask(ctx context.Context, taskID string) (session.TaskResult, error) {
	res, err := a.tasks.GetTask(ctx, session.GetTaskReq{TaskID: taskID})
	if err != nil {
		return session.TaskResult{}, fmt.Errorf("mockim: get task: %w", err)
	}
	return res, nil
}
