package health

import "context"

// Service 定义降级状态机健康上报/查询契约（方案 8.3.4 HealthService）。
type Service interface {
	// ReportHealth 各源/组件上报健康。
	ReportHealth(ctx context.Context, req HealthReq) (Ack, error)
	// GetPlatformState 查询平台 degraded_level。
	GetPlatformState(ctx context.Context, req GetStateReq) (PlatformState, error)
	// GetDependencyStates 各依赖健康态。
	GetDependencyStates(ctx context.Context, req GetDepsReq) ([]DependencyState, error)
}

// DegradationService 回答渲染时注入降级标注（方案 8.3.4）。
type DegradationService interface {
	// GetDegradationContext 返回 severe + 各源 freshness。
	GetDegradationContext(ctx context.Context, req GetReq) (DegradationContext, error)
}

type HealthReq struct {
	Dependency  string
	HealthState string // healthy | degraded | down
}

type GetStateReq struct{}
type GetDepsReq struct{}
type GetReq struct{}

type Ack struct {
	OK bool
}
