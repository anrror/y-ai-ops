package connector

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// K8s 是 kube-apiserver 的只读连接器（仅发 GET）。
type K8s struct {
	baseURL   string
	namespace string
	token     string
	http      *http.Client
}

// NewK8s 返回指向 baseURL（kube-apiserver）的只读连接器。
// token 作为 Bearer 鉴权头；namespace 为空时默认 "default"。
func NewK8s(baseURL, token, namespace string, opts ...Option) *K8s {
	if namespace == "" {
		namespace = "default"
	}
	return &K8s{
		baseURL:   strings.TrimRight(baseURL, "/"),
		namespace: namespace,
		token:     token,
		http:      resolveHTTPClient(opts),
	}
}

func (k *K8s) authHeaders() map[string]string {
	h := map[string]string{}
	if k.token != "" {
		h["Authorization"] = "Bearer " + k.token
	}
	return h
}

// deploymentList 对应 GET /apis/apps/v1/namespaces/{ns}/deployments 的响应。
type deploymentList struct {
	Items []deploymentItem `json:"items"`
}

type deploymentItem struct {
	Metadata struct {
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
		UID       string `json:"uid"`
	} `json:"metadata"`
}

// Discover 枚举 namespace 下的 Deployment 资产（GET /apis/apps/v1/namespaces/{ns}/deployments）。
func (k *K8s) Discover(ctx context.Context) ([]Asset, error) {
	u := fmt.Sprintf("%s/apis/apps/v1/namespaces/%s/deployments", k.baseURL, url.PathEscape(k.namespace))
	body, err := doGet(ctx, k.http, u, k.authHeaders())
	if err != nil {
		return nil, err
	}

	var list deploymentList
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, fmt.Errorf("k8s: decode deployment list: %w", err)
	}

	assets := make([]Asset, 0, len(list.Items))
	for _, it := range list.Items {
		assets = append(assets, Asset{
			ID:   it.Metadata.Name,
			Type: SourceK8sDeployment,
			Name: it.Metadata.Name,
			Meta: map[string]any{
				"namespace": it.Metadata.Namespace,
				"uid":       it.Metadata.UID,
			},
		})
	}
	return assets, nil
}

// Fetch 读取单个 ConfigMap 的 data（GET /api/v1/namespaces/{ns}/configmaps/{name}）。
// 复用 configmap 的读取逻辑。
func (k *K8s) Fetch(ctx context.Context, assetID string) (Record, error) {
	return fetchConfigMap(ctx, k.http, k.baseURL, k.namespace, assetID, k.authHeaders())
}
