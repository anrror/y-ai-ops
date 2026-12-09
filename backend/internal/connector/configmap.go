package connector

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ConfigMap 是 K8s ConfigMap 的只读连接器（复用 kube-apiserver 的 configmap 接口）。
type ConfigMap struct {
	baseURL   string
	namespace string
	token     string
	http      *http.Client
}

// NewConfigMap 返回指向 baseURL（kube-apiserver）的只读 ConfigMap 连接器。
// token 作为 Bearer 鉴权头；namespace 为空时默认 "default"。
func NewConfigMap(baseURL, token, namespace string, opts ...Option) *ConfigMap {
	if namespace == "" {
		namespace = "default"
	}
	return &ConfigMap{
		baseURL:   strings.TrimRight(baseURL, "/"),
		namespace: namespace,
		token:     token,
		http:      resolveHTTPClient(opts),
	}
}

func (c *ConfigMap) authHeaders() map[string]string {
	h := map[string]string{}
	if c.token != "" {
		h["Authorization"] = "Bearer " + c.token
	}
	return h
}

// configMapResponse 对应 GET /api/v1/namespaces/{ns}/configmaps/{name} 的响应。
type configMapResponse struct {
	Metadata struct {
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
	} `json:"metadata"`
	Data map[string]string `json:"data"`
}

// configMapList 对应 GET /api/v1/namespaces/{ns}/configmaps 的响应。
type configMapList struct {
	Items []configMapResponse `json:"items"`
}

// fetchConfigMap 读取单个 configmap 的 data，供 K8s 与 ConfigMap 连接器复用。
func fetchConfigMap(ctx context.Context, c *http.Client, baseURL, namespace, name string, headers map[string]string) (Record, error) {
	u := fmt.Sprintf("%s/api/v1/namespaces/%s/configmaps/%s",
		baseURL, url.PathEscape(namespace), url.PathEscape(name))
	body, err := doGet(ctx, c, u, headers)
	if err != nil {
		return Record{}, err
	}

	var cm configMapResponse
	if err := json.Unmarshal(body, &cm); err != nil {
		return Record{}, fmt.Errorf("configmap: decode response: %w", err)
	}
	if cm.Metadata.Name == "" {
		return Record{}, fmt.Errorf("configmap: response missing metadata.name")
	}

	data := make(map[string]any, len(cm.Data))
	for k, v := range cm.Data {
		data[k] = v
	}
	return Record{
		SourceType:  SourceConfigMap,
		AssetID:     cm.Metadata.Name,
		Data:        data,
		CollectedAt: time.Now(),
	}, nil
}

// Discover 枚举 namespace 下的 ConfigMap 清单（GET /api/v1/namespaces/{ns}/configmaps）。
func (c *ConfigMap) Discover(ctx context.Context) ([]Asset, error) {
	u := fmt.Sprintf("%s/api/v1/namespaces/%s/configmaps", c.baseURL, url.PathEscape(c.namespace))
	body, err := doGet(ctx, c.http, u, c.authHeaders())
	if err != nil {
		return nil, err
	}

	var list configMapList
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, fmt.Errorf("configmap: decode list: %w", err)
	}

	assets := make([]Asset, 0, len(list.Items))
	for _, it := range list.Items {
		assets = append(assets, Asset{
			ID:   it.Metadata.Name,
			Type: SourceConfigMap,
			Name: it.Metadata.Name,
			Meta: map[string]any{"namespace": it.Metadata.Namespace},
		})
	}
	return assets, nil
}

// Fetch 读取单个 ConfigMap 的 data。
func (c *ConfigMap) Fetch(ctx context.Context, assetID string) (Record, error) {
	return fetchConfigMap(ctx, c.http, c.baseURL, c.namespace, assetID, c.authHeaders())
}
