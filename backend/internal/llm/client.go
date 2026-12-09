package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// defaultTimeout 是请求上下文中没有 deadline 时每个 provider 请求的兜底超时。
const defaultTimeout = 30 * time.Second

// Provider 描述一个 OpenAI 兼容的 LLM 供应商。
type Provider struct {
	Name     string
	Endpoint string // 基础地址，不含路径，如 https://api.openai.com/v1
	APIKey   string
	Model    string
}

// Client 按 providers 顺序（主→备）路由请求，逐个尝试直到成功。
type Client struct {
	providers []Provider
	http      *http.Client
}

// New 构造一个按传入顺序路由的 Client。
func New(providers ...Provider) *Client {
	return &Client{providers: providers, http: &http.Client{}}
}

type chatRequest struct {
	Model       string    `json:"model"`
	Messages    []message `json:"messages"`
	Temperature float64   `json:"temperature"`
}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatResponse struct {
	Choices []choice `json:"choices"`
}

type choice struct {
	Message struct {
		Content string `json:"content"`
	} `json:"message"`
}

// Complete 调用 OpenAI 兼容 /chat/completions 接口，按 providers 顺序降级。
// 任一 provider 成功即返回其内容；全部失败返回最后一个错误。
func (c *Client) Complete(ctx context.Context, prompt string) (string, error) {
	if len(c.providers) == 0 {
		return "", fmt.Errorf("llm: no providers configured")
	}
	var lastErr error
	for _, p := range c.providers {
		content, err := c.completeOne(ctx, p, prompt)
		if err == nil {
			return content, nil
		}
		lastErr = err
	}
	return "", lastErr
}

func (c *Client) completeOne(ctx context.Context, p Provider, prompt string) (string, error) {
	reqCtx := ctx
	var cancel context.CancelFunc
	if _, ok := ctx.Deadline(); !ok {
		reqCtx, cancel = context.WithTimeout(ctx, defaultTimeout)
		defer cancel()
	}

	payload, err := json.Marshal(chatRequest{
		Model:       p.Model,
		Messages:    []message{{Role: "user", Content: prompt}},
		Temperature: 0,
	})
	if err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, p.Endpoint+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.APIKey)

	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		frag, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", fmt.Errorf("llm: provider %q returned %d: %s", p.Name, resp.StatusCode, string(frag))
	}

	var parsed chatResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return "", fmt.Errorf("llm: provider %q decode response: %w", p.Name, err)
	}
	if len(parsed.Choices) == 0 {
		return "", fmt.Errorf("llm: provider %q returned empty choices", p.Name)
	}
	return parsed.Choices[0].Message.Content, nil
}
