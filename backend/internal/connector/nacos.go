package connector

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Nacos 是 Nacos 配置中心的只读连接器。
type Nacos struct {
	baseURL     string
	username    string
	password    string
	accessToken string
	group       string
	http        *http.Client
}

// NewNacos 返回指向 baseURL（Nacos server）的只读连接器。
// username/password 作为查询参数（Nacos Open API 鉴权）；空值表示不鉴权。
func NewNacos(baseURL, username, password string, opts ...Option) *Nacos {
	return &Nacos{
		baseURL:  strings.TrimRight(baseURL, "/"),
		username: username,
		password: password,
		group:    "DEFAULT_GROUP",
		http:     resolveHTTPClient(opts),
	}
}

// NewNacosWithToken 使用 accessToken 鉴权（作为 accessToken 请求头发送）。
func NewNacosWithToken(baseURL, accessToken string, opts ...Option) *Nacos {
	n := NewNacos(baseURL, "", "", opts...)
	n.accessToken = accessToken
	return n
}

// SetGroup 覆盖 dataId 所属的 group（默认 DEFAULT_GROUP）。
func (n *Nacos) SetGroup(g string) *Nacos {
	if g != "" {
		n.group = g
	}
	return n
}

// Discover 本期返回空清单（Nacos 无通用清单接口，MVP 以 Fetch 为主）。
func (n *Nacos) Discover(ctx context.Context) ([]Asset, error) {
	return []Asset{}, nil
}

// Fetch 读取单个配置文本（GET /nacos/v1/cs/configs?dataId={id}&group={group}）。
func (n *Nacos) Fetch(ctx context.Context, assetID string) (Record, error) {
	q := url.Values{}
	q.Set("dataId", assetID)
	q.Set("group", n.group)

	headers := map[string]string{}
	if n.accessToken != "" {
		headers["accessToken"] = n.accessToken
	}
	if n.username != "" {
		q.Set("username", n.username)
		q.Set("password", n.password)
	}

	u := n.baseURL + "/nacos/v1/cs/configs?" + q.Encode()
	body, err := doGet(ctx, n.http, u, headers)
	if err != nil {
		return Record{}, err
	}

	return Record{
		SourceType: SourceNacosConfig,
		AssetID:    assetID,
		Data: map[string]any{
			"content": string(body),
			"dataId":  assetID,
			"group":   n.group,
		},
		CollectedAt: time.Now(),
	}, nil
}
