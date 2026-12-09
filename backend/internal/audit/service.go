package audit

import "context"

// Service 定义审计契约：记录 who / target / 改写后访问范围 / exposed_to。
type Service interface {
	// Record 写入一条审计事件。
	Record(ctx context.Context, ev AuditEvent) error
}
