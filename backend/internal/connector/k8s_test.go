package connector

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestK8sDiscover_Deployments 验证 Discover 解析 deployment 清单：
// 返回的 Asset 数量与字段正确，且请求方法为 GET（只读）。
func TestK8sDiscover_Deployments(t *testing.T) {
	var gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		if r.URL.Path != "/apis/apps/v1/namespaces/default/deployments" {
			t.Errorf("path = %q, want /apis/apps/v1/namespaces/default/deployments", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"kind":"DeploymentList",
			"items":[
				{"metadata":{"name":"web","namespace":"default","uid":"u1"}},
				{"metadata":{"name":"api","namespace":"default","uid":"u2"}}
			]}`))
	}))
	defer srv.Close()

	k := NewK8s(srv.URL, "tok", "default")
	assets, err := k.Discover(context.Background())
	if err != nil {
		t.Fatalf("Discover() error = %v, want nil", err)
	}
	if gotMethod != http.MethodGet {
		t.Errorf("method = %q, want GET (只读)", gotMethod)
	}
	if len(assets) != 2 {
		t.Fatalf("len(assets) = %d, want 2", len(assets))
	}
	if assets[0].ID != "web" || assets[0].Type != SourceK8sDeployment || assets[0].Name != "web" {
		t.Errorf("assets[0] = %+v, want ID/Type/Name = web/k8s_deployment/web", assets[0])
	}
	if assets[1].ID != "api" {
		t.Errorf("assets[1].ID = %q, want api", assets[1].ID)
	}
}

// TestK8sFetch_ConfigMap 验证 Fetch 读取 configmap data，
// 并断言 Bearer 鉴权头与 GET 方法。
func TestK8sFetch_ConfigMap(t *testing.T) {
	var gotAuth, gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotAuth = r.Header.Get("Authorization")
		if r.URL.Path != "/api/v1/namespaces/default/configmaps/myapp" {
			t.Errorf("path = %q, want /api/v1/namespaces/default/configmaps/myapp", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"metadata":{"name":"myapp","namespace":"default"},"data":{"host":"db.local","port":"5432"}}`))
	}))
	defer srv.Close()

	k := NewK8s(srv.URL, "s.k8s-token", "default")
	rec, err := k.Fetch(context.Background(), "myapp")
	if err != nil {
		t.Fatalf("Fetch() error = %v, want nil", err)
	}
	if gotMethod != http.MethodGet {
		t.Errorf("method = %q, want GET (只读)", gotMethod)
	}
	if gotAuth != "Bearer s.k8s-token" {
		t.Errorf("Authorization = %q, want Bearer s.k8s-token", gotAuth)
	}
	if rec.SourceType != SourceConfigMap || rec.AssetID != "myapp" {
		t.Errorf("rec = %+v, want SourceType=configmap AssetID=myapp", rec)
	}
	if rec.Data["host"] != "db.local" {
		t.Errorf("Data[host] = %v, want db.local", rec.Data["host"])
	}
	if rec.CollectedAt.IsZero() {
		t.Error("CollectedAt is zero, want set")
	}
}

// TestK8sDiscover_NotFound 验证 404 返回 error（fail-closed）。
func TestK8sDiscover_NotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer srv.Close()

	k := NewK8s(srv.URL, "", "default")
	if _, err := k.Discover(context.Background()); err == nil {
		t.Fatal("Discover() on 404 = nil error, want error")
	}
}
