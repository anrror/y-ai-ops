// Package vault 提供 HashiCorp Vault KV v2 的只读客户端。
// 所有读取采用 fail-closed 语义：任何非成功响应、结构不符或解析失败都返回错误，
// 绝不回退到静态值。
package vault

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// Client 是 Vault KV v2 只读客户端。
type Client struct {
	addr  string
	token string
	http  *http.Client
}

// New 返回指向 addr 的 Vault 客户端，使用 token 作为 X-Vault-Token。
func New(addr, token string) *Client {
	return &Client{
		addr:  addr,
		token: token,
		http:  &http.Client{},
	}
}

// secretResponse 对应 KV v2 读取接口的顶层响应：
//
//	{"data":{"data":{...},"metadata":{...}}}
//
// 内层 data.data 才是真正的密钥键值对。
type secretResponse struct {
	Data struct {
		Data map[string]any `json:"data"`
	} `json:"data"`
}

// ReadSecret 读取 addr/v1/secret/data/<path> 并返回内层 data.data 键值对。
// 失败时返回错误（fail-closed）。
func (c *Client) ReadSecret(ctx context.Context, path string) (map[string]any, error) {
	url := fmt.Sprintf("%s/v1/secret/data/%s", c.addr, path)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("vault: build request: %w", err)
	}
	req.Header.Set("X-Vault-Token", c.token)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("vault: request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("vault: read secret %q: unexpected status %d", path, resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("vault: read body: %w", err)
	}

	var sr secretResponse
	if err := json.Unmarshal(body, &sr); err != nil {
		return nil, fmt.Errorf("vault: decode response: %w", err)
	}

	if len(sr.Data.Data) == 0 {
		return nil, errors.New("vault: secret has no data (fail-closed)")
	}

	return sr.Data.Data, nil
}
