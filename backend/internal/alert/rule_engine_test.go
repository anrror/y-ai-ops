package alert

import (
	"context"
	"errors"
	"testing"
)

func TestRuleEngineMatch(t *testing.T) {
	re := NewRuleEngine()
	re.RegisterRule("oom", func(l map[string]any) bool { return l["reason"] == "OOMKilled" },
		Conclusion{RootCause: "内存溢出", Confidence: 0.8})

	c, err := re.Analyze(context.Background(), AnalysisInput{Labels: map[string]any{"reason": "OOMKilled"}})
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	if c.RootCause != "内存溢出" || c.Confidence != 0.8 {
		t.Fatalf("unexpected conclusion: %+v", c)
	}
}

func TestRuleEngineNoMatch(t *testing.T) {
	re := NewRuleEngine()
	re.RegisterRule("oom", func(l map[string]any) bool { return false }, Conclusion{})

	_, err := re.Analyze(context.Background(), AnalysisInput{Labels: map[string]any{}})
	if !errors.Is(err, ErrNoRuleMatch) {
		t.Fatalf("expected ErrNoRuleMatch, got %v", err)
	}
}
