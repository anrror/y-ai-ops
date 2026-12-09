package alert

import (
	"context"
	"errors"
	"sync"
)

// ErrNoRuleMatch 表示没有任何规则命中，需进入 LLM / 降级分支。
var ErrNoRuleMatch = errors.New("alert: no rule matched")

type rule struct {
	name       string
	matcher    func(labels map[string]any) bool
	conclusion Conclusion
}

// RuleEngine 是规则前置引擎：已知模式直接出结论，不经 LLM。
type RuleEngine struct {
	mu    sync.RWMutex
	rules []rule
}

func NewRuleEngine() *RuleEngine { return &RuleEngine{} }

func (re *RuleEngine) RegisterRule(name string, matcher func(labels map[string]any) bool, conclusion Conclusion) {
	re.mu.Lock()
	defer re.mu.Unlock()
	re.rules = append(re.rules, rule{name: name, matcher: matcher, conclusion: conclusion})
}

func (re *RuleEngine) Analyze(_ context.Context, in AnalysisInput) (Conclusion, error) {
	re.mu.RLock()
	defer re.mu.RUnlock()
	for _, r := range re.rules {
		if r.matcher(in.Labels) {
			return r.conclusion, nil
		}
	}
	return Conclusion{}, ErrNoRuleMatch
}
