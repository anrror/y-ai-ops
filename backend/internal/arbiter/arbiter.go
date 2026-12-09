package arbiter

import (
	"context"
	"math"
	"sync"
	"time"
)

// Arbiter 对三源（nacos/consul/configmap）配置做裁决，产出 (service,key) 唯一的
// 运行态生效值。单写者：Ingest 内部加锁串行化；version 走 CAS 乐观并发控制。
type Arbiter struct {
	store    Store
	priority map[string]int
	mu       sync.Mutex
}

// New 构造裁决器。priorities 为「源 -> 优先级」映射，值越小越优先；缺省
// nacos=0, consul=1, configmap=2（nacos 运行期动态优先，configmap 启动引导兜底）。
// 传入的自定义映射会覆盖缺省项。
func New(store Store, priorities map[string]int) *Arbiter {
	merged := defaultPriorities()
	for k, v := range priorities {
		merged[k] = v
	}
	return &Arbiter{store: store, priority: merged}
}

func defaultPriorities() map[string]int {
	return map[string]int{
		SourceNacos:     0,
		SourceConsul:    1,
		SourceConfigMap: 2,
	}
}

// Ingest 追加一条源端 entry 并重新裁决该 (service,key) 的生效值。
// 单写者：加锁串行化。裁决规则：对同一 (service,key)，取优先级最高（值最小）
// 的 source 的最新 entry（version 最大）作为生效值；SourceValue 原样成为运行态值。
// CAS：若当前 effective.version 已 >= 候选 version（并发/乱序更新），不覆盖并返回现值。
func (a *Arbiter) Ingest(ctx context.Context, e ConfigEntry) (EffectiveConfig, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if err := a.store.AppendEntry(ctx, e); err != nil {
		return EffectiveConfig{}, err
	}
	entries, err := a.store.ListEntries(ctx, e.Service, e.Key)
	if err != nil {
		return EffectiveConfig{}, err
	}

	var (
		best    ConfigEntry
		bestPri = int(math.MaxInt32)
		found   bool
	)
	for _, en := range entries {
		p := a.priority[en.Source]
		if !found || p < bestPri || (p == bestPri && en.Version > best.Version) {
			best, bestPri, found = en, p, true
		}
	}

	candidate := EffectiveConfig{
		Service:   best.Service,
		Key:       best.Key,
		Value:     best.SourceValue,
		Source:    best.Source,
		Version:   best.Version,
		UpdatedAt: time.Now(),
	}
	if cur, ok := a.store.GetEffective(ctx, candidate.Service, candidate.Key); ok && cur.Version >= candidate.Version {
		return cur, nil
	}
	if err := a.store.PutEffective(ctx, candidate); err != nil {
		return EffectiveConfig{}, err
	}
	return candidate, nil
}
