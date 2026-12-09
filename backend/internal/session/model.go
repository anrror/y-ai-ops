// Package session 定义 IM 异步任务模型契约（方案 8.2）。
package session

import "time"

// 会话渠道（方案 8.2.1 session.channel）。
const (
	ChannelWecomDM        = "wecom_dm"
	ChannelWecomGroup     = "wecom_group"
	ChannelDingtalkStream = "dingtalk_stream"
	ChannelQQ             = "qq"
)

// 会话状态（方案 8.2.1 session.status）。
const (
	SessionActive  = "active"
	SessionExpired = "expired"
)

// 任务意图（方案 8.2.1 task.intent）。
const (
	IntentQueryMetric = "query_metric"
	IntentQueryLog    = "query_log"
	IntentQueryEvent  = "query_event"
	IntentQueryStatus = "query_status"
	IntentDesignQA    = "design_qa"
)

// 任务状态（方案 8.2.1 task.status）。
const (
	TaskPending  = "pending"
	TaskRunning  = "running"
	TaskDone     = "done"
	TaskFailed   = "failed"
	TaskRejected = "rejected"
)

// Session 会话上下文（产品侧自建，IM 无状态）。
type Session struct {
	ID           string         `json:"id"`
	Channel      string         `json:"channel"`
	ChannelRef   string         `json:"channel_ref"` // chatid / userid / 群号
	IdentityID   string         `json:"identity_id"` // 经 7.3 解析的会话身份
	Status       string         `json:"status"`      // active | expired
	Context      map[string]any `json:"context"`
	CreatedAt    time.Time      `json:"created_at"`
	LastActiveAt time.Time      `json:"last_active_at"`
}

// Task 异步任务队列。
type Task struct {
	ID          string         `json:"id"`
	SessionID   string         `json:"session_id"`
	Intent      string         `json:"intent"`
	Status      string         `json:"status"`       // pending | running | done | failed | rejected
	Input       map[string]any `json:"input"`        // 用户原始问题（脱敏后）
	Result      map[string]any `json:"result"`       // 分析结果（P0-P3 分级）
	ErrorReason *string        `json:"error_reason"` // 拒答原因（附"为什么拒 + 下一步"）
	CreatedAt   time.Time      `json:"created_at"`
	StartedAt   *time.Time     `json:"started_at"`
	FinishedAt  *time.Time     `json:"finished_at"`
}
