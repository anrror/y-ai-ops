package alert

import "context"

// LLMClient 是真实 LLM 的接入点，MVP 仅留接口。
type LLMClient interface {
	Complete(ctx context.Context, prompt string) (string, error)
}
