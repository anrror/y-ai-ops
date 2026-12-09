package main

import (
	"context"
	"errors"
	"testing"

	"aiops/internal/health"
)

// failingHealth 是一个 GetPlatformState 恒报错的 health.Service，用于验证
// alertHealth 在探针出错时 fail-safe（返回 severe，强制低置信度）。
type failingHealth struct{}

func (failingHealth) ReportHealth(_ context.Context, _ health.HealthReq) (health.Ack, error) {
	return health.Ack{}, nil
}
func (failingHealth) GetPlatformState(_ context.Context, _ health.GetStateReq) (health.PlatformState, error) {
	return health.PlatformState{}, errors.New("probe failed")
}
func (failingHealth) GetDependencyStates(_ context.Context, _ health.GetDepsReq) ([]health.DependencyState, error) {
	return nil, nil
}

// TestAlertHealthFailSafeOnError 验证 health 探针出错时 DegradedLevel 返回
// severe 而非 normal（fail-safe，不关闭 severe 置信度封顶）。
func TestAlertHealthFailSafeOnError(t *testing.T) {
	h := alertHealth{svc: failingHealth{}}
	if got := h.DegradedLevel(context.Background()); got != health.DegradedSevere {
		t.Fatalf("DegradedLevel on probe error = %q, want %q (fail-safe)", got, health.DegradedSevere)
	}
}

// TestAlertHealthNormal 验证健康态正常时返回 normal。
func TestAlertHealthNormal(t *testing.T) {
	h := alertHealth{svc: health.New()}
	if got := h.DegradedLevel(context.Background()); got != health.DegradedNormal {
		t.Fatalf("DegradedLevel empty state = %q, want %q", got, health.DegradedNormal)
	}
}
