package health

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"
)

// Impl 同时实现 Service 与 DegradationService（内存态降级状态机，方案 8.3）。
type Impl struct {
	mu        sync.RWMutex
	deps      map[string]DependencyState
	fails     map[string]int // 连续失败计数（N8 迟滞）
	threshold int            // 连续失败降级阈值，默认 3
}

var (
	_ Service            = (*Impl)(nil)
	_ DegradationService = (*Impl)(nil)
)

// defaultThreshold 连续失败降级阈值（方案 8.3.2）。
const defaultThreshold = 3

// New 构造降级状态机，可注入初始依赖表，缺省为空。
func New(deps ...map[string]DependencyState) *Impl {
	impl := &Impl{
		deps:      make(map[string]DependencyState),
		fails:     make(map[string]int),
		threshold: defaultThreshold,
	}
	if len(deps) > 0 {
		for k, v := range deps[0] {
			impl.deps[k] = v
		}
	}
	return impl
}

// NewWithThreshold 构造降级状态机并注入连续失败降级阈值 N。
func NewWithThreshold(threshold int, deps ...map[string]DependencyState) *Impl {
	impl := New(deps...)
	if threshold > 0 {
		impl.threshold = threshold
	}
	return impl
}

// ReportHealth 校验并更新单依赖健康态（经 Transition 迟滞驱动，方案 8.3.2）：
//
//   - healthy：重置连续失败计数，立即恢复；
//   - degraded/down（探测失败）：连续失败计数++，仅当达到阈值 N 才经
//     Transition(current, false) 降级一级；未达阈值保持当前态。
//
// healthy 时刷新 last_successful_collect。
func (s *Impl) ReportHealth(ctx context.Context, req HealthReq) (Ack, error) {
	if !validHealthState(req.HealthState) {
		return Ack{}, fmt.Errorf("health: invalid health_state %q", req.HealthState)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.deps[req.Dependency]
	st.Dependency = req.Dependency
	current := st.HealthState
	if current == "" {
		current = StateHealthy // 新依赖以 healthy 为基线。
	}

	switch req.HealthState {
	case StateHealthy:
		s.fails[req.Dependency] = 0
		st.HealthState = Transition(current, true)
		st.LastSuccessfulCollect = time.Now()
	default: // degraded | down 均视为探测失败。
		s.fails[req.Dependency]++
		if s.fails[req.Dependency] >= s.threshold {
			st.HealthState = Transition(current, false)
			s.fails[req.Dependency] = 0
		} else {
			st.HealthState = current
		}
	}
	s.deps[req.Dependency] = st
	return Ack{OK: true}, nil
}

// GetPlatformState 聚合 degraded_level（方案 8.3.1）。
func (s *Impl) GetPlatformState(ctx context.Context, req GetStateReq) (PlatformState, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return PlatformState{
		DegradedLevel: s.aggregateLocked(),
		Dependencies:  s.sortedDepsLocked(),
	}, nil
}

// GetDependencyStates 返回全部依赖状态（字典序）。
func (s *Impl) GetDependencyStates(ctx context.Context, req GetDepsReq) ([]DependencyState, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.sortedDepsLocked(), nil
}

// GetDegradationContext 回答渲染时注入的降级标注（方案 8.3.4）。
func (s *Impl) GetDegradationContext(ctx context.Context, req GetReq) (DegradationContext, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	level := s.aggregateLocked()
	out := DegradationContext{
		DegradedLevel:      level,
		ForceLowConfidence: level == DegradedSevere,
	}
	if level != DegradedNormal {
		out.Banner = "平台降级态，仅供参考"
	}

	// freshness = now - 最早(最旧)的 Critical 依赖 last_successful_collect。
	now := time.Now()
	var oldest time.Time
	for _, d := range CriticalDependencies {
		st, ok := s.deps[d]
		if !ok || st.LastSuccessfulCollect.IsZero() {
			continue
		}
		if oldest.IsZero() || st.LastSuccessfulCollect.Before(oldest) {
			oldest = st.LastSuccessfulCollect
		}
	}
	if !oldest.IsZero() {
		out.Freshness = now.Sub(oldest)
	}
	return out, nil
}

// aggregateLocked 按方案 8.3.1 聚合 degraded_level；调用方须持读锁。
func (s *Impl) aggregateLocked() string {
	for _, d := range CriticalDependencies {
		if st, ok := s.deps[d]; ok && st.HealthState == StateDown {
			return DegradedSevere
		}
	}
	for _, d := range CriticalDependencies {
		if st, ok := s.deps[d]; ok && st.HealthState == StateDegraded {
			return DegradedPartial
		}
	}
	for _, d := range NonCriticalDependencies {
		if st, ok := s.deps[d]; ok && (st.HealthState == StateDown || st.HealthState == StateDegraded) {
			return DegradedPartial
		}
	}
	return DegradedNormal
}

// sortedDepsLocked 返回按依赖名字典序排序的依赖状态快照；调用方须持读锁。
func (s *Impl) sortedDepsLocked() []DependencyState {
	out := make([]DependencyState, 0, len(s.deps))
	for _, st := range s.deps {
		out = append(out, st)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Dependency < out[j].Dependency })
	return out
}

// validHealthState 校验 health_state 枚举。
func validHealthState(s string) bool {
	switch s {
	case StateHealthy, StateDegraded, StateDown:
		return true
	}
	return false
}
