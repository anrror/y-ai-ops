// Package audit 定义审计契约（方案 7.3.2 审计决策点）。
package audit

import "time"

// AuditEvent 审计最小字段：who/when/what/target/source/result/exposed_to。
type AuditEvent struct {
	Who       string    `json:"who"`        // 操作者（identity / anonymous@group:{chatid}）
	When      time.Time `json:"when"`       // 发生时刻
	What      string    `json:"what"`       // 动作
	Target    string    `json:"target"`     // 目标资产/对象
	Source    string    `json:"source"`     // 触发来源（IM / tool / api）
	Result    string    `json:"result"`     // 结果（allowed / denied / error）
	ExposedTo []string  `json:"exposed_to"` // 实际可见成员集合
}
