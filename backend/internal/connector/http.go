package connector

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Option 是所有连接器共享的可选配置。
type Option func(*connOptions)

type connOptions struct {
	httpClient *http.Client
}

// WithHTTPClient 注入自定义 *http.Client（测试中可指向 httptest server 的 client）。
func WithHTTPClient(c *http.Client) Option {
	return func(o *connOptions) {
		if c != nil {
			o.httpClient = c
		}
	}
}

// resolveHTTPClient 应用可选配置，返回实际使用的 http.Client。
func resolveHTTPClient(opts []Option) *http.Client {
	co := &connOptions{httpClient: &http.Client{}}
	for _, o := range opts {
		if o != nil {
			o(co)
		}
	}
	return co.httpClient
}

// doGet 执行一次只读 GET 请求并返回响应体。
// 所有连接器仅发 GET（只读）；网络错误、非 2xx 状态码、读取失败一律返回错误（fail-closed）。
func doGet(ctx context.Context, c *http.Client, rawURL string, headers map[string]string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("connector: build GET request: %w", err)
	}
	for k, v := range headers {
		if v != "" {
			req.Header.Set(k, v)
		}
	}

	resp, err := c.Do(req)
	if err != nil {
		return nil, fmt.Errorf("connector: GET %s: %w", rawURL, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("connector: read response body: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("connector: GET %s: unexpected status %d: %s",
			rawURL, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return body, nil
}
