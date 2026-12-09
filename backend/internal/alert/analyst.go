package alert

import "context"

// AnalysisInput 是分析器的输入：告警 labels + severity + 对齐后的 service_id。
type AnalysisInput struct {
	Labels    map[string]any
	Severity  string
	ServiceID string
}

// Conclusion 是一次分析结论（规则或 LLM 产出）。
type Conclusion struct {
	RootCause  string
	Confidence float64
	Evidence   map[string]any
	Provenance map[string]any
}

// Analyst 是分析抽象；MVP 用规则引擎，真实 LLM 由 llm 分支接入。
type Analyst interface {
	Analyze(ctx context.Context, in AnalysisInput) (Conclusion, error)
}
