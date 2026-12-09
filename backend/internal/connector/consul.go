package connector

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Consul 是 Consul KV 的只读连接器。
type Consul struct {
	baseURL string
	token   string
	prefix  string
	http    *http.Client
}

// NewConsul 返回指向 baseURL（Consul）的只读连接器，token 作为 X-Consul-Token 头。
func NewConsul(baseURL, token string, opts ...Option) *Consul {
	return &Consul{
		baseURL: strings.TrimRight(baseURL, "/"),
		token:   token,
		http:    resolveHTTPClient(opts),
	}
}

// SetPrefix 设置 Discover 枚举的 key 前缀（默认空 = 根）。
func (c *Consul) SetPrefix(p string) *Consul {
	c.prefix = strings.Trim(p, "/")
	return c
}

func (c *Consul) authHeaders() map[string]string {
	h := map[string]string{}
	if c.token != "" {
		h["X-Consul-Token"] = c.token
	}
	return h
}

// Discover 枚举 key 清单（GET /v1/kv/{prefix}?keys）。
func (c *Consul) Discover(ctx context.Context) ([]Asset, error) {
	u := c.baseURL + "/v1/kv/" + c.prefix + "?keys"
	body, err := doGet(ctx, c.http, u, c.authHeaders())
	if err != nil {
		return nil, err
	}

	var keys []string
	if err := json.Unmarshal(body, &keys); err != nil {
		return nil, fmt.Errorf("consul: decode keys: %w", err)
	}

	assets := make([]Asset, 0, len(keys))
	for _, k := range keys {
		assets = append(assets, Asset{
			ID:   k,
			Type: SourceConsulKV,
			Name: k,
		})
	}
	return assets, nil
}

// Fetch 读取单个 key 的值（GET /v1/kv/{key}，解析 base64 Value）。
func (c *Consul) Fetch(ctx context.Context, assetID string) (Record, error) {
	key := strings.Trim(assetID, "/")
	u := c.baseURL + "/v1/kv/" + key
	body, err := doGet(ctx, c.http, u, c.authHeaders())
	if err != nil {
		return Record{}, err
	}

	var entries []struct {
		Key   string `json:"Key"`
		Value string `json:"Value"`
	}
	if err := json.Unmarshal(body, &entries); err != nil {
		return Record{}, fmt.Errorf("consul: decode kv: %w", err)
	}
	if len(entries) == 0 {
		return Record{}, fmt.Errorf("consul: key %q not found (empty response)", assetID)
	}

	raw, err := base64.StdEncoding.DecodeString(entries[0].Value)
	if err != nil {
		return Record{}, fmt.Errorf("consul: decode base64 value: %w", err)
	}

	return Record{
		SourceType:  SourceConsulKV,
		AssetID:     assetID,
		Data:        map[string]any{"value": string(raw)},
		CollectedAt: time.Now(),
	}, nil
}
