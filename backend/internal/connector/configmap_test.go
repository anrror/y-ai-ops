package connector

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestConfigMapDiscover_List 验证 Discover 返回 namespace 下的 configmap 清单，方法为 GET。
func TestConfigMapDiscover_List(t *testing.T) {
	var gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		if r.URL.Path != "/api/v1/namespaces/default/configmaps" {
			t.Errorf("path = %q, want /api/v1/namespaces/default/configmaps", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"kind":"ConfigMapList",
			"items":[
				{"metadata":{"name":"app-config","namespace":"default"},"data":{"a":"1"}},
				{"metadata":{"name":"db-config","namespace":"default"},"data":{"b":"2"}}
			]}`))
	}))
	defer srv.Close()

	c := NewConfigMap(srv.URL, "tok", "default")
	assets, err := c.Discover(context.Background())
	if err != nil {
		t.Fatalf("Discover() error = %v, want nil", err)
	}
	if gotMethod != http.MethodGet {
		t.Errorf("method = %q, want GET (只读)", gotMethod)
	}
	if len(assets) != 2 {
		t.Fatalf("len(assets) = %d, want 2", len(assets))
	}
	if assets[0].ID != "app-config" || assets[0].Type != SourceConfigMap {
		t.Errorf("assets[0] = %+v, want ID=app-config Type=configmap", assets[0])
	}
	if assets[1].ID != "db-config" {
		t.Errorf("assets[1].ID = %q, want db-config", assets[1].ID)
	}
}

// TestConfigMapFetch_Data 验证 Fetch 返回单个 configmap 的 data，断言 Bearer 头与 GET 方法。
func TestConfigMapFetch_Data(t *testing.T) {
	var gotAuth, gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"metadata":{"name":"app-config","namespace":"default"},"data":{"log_level":"debug","timeout":"30s"}}`))
	}))
	defer srv.Close()

	c := NewConfigMap(srv.URL, "s.cm-token", "default")
	rec, err := c.Fetch(context.Background(), "app-config")
	if err != nil {
		t.Fatalf("Fetch() error = %v, want nil", err)
	}
	if gotMethod != http.MethodGet {
		t.Errorf("method = %q, want GET (只读)", gotMethod)
	}
	if gotAuth != "Bearer s.cm-token" {
		t.Errorf("Authorization = %q, want Bearer s.cm-token", gotAuth)
	}
	if rec.SourceType != SourceConfigMap || rec.AssetID != "app-config" {
		t.Errorf("rec = %+v, want SourceType=configmap AssetID=app-config", rec)
	}
	if rec.Data["log_level"] != "debug" || rec.Data["timeout"] != "30s" {
		t.Errorf("Data = %v, want log_level=debug timeout=30s", rec.Data)
	}
}

// TestConfigMapFetch_NotFound 验证 404 返回 error（fail-closed）。
func TestConfigMapFetch_NotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer srv.Close()

	c := NewConfigMap(srv.URL, "", "default")
	if _, err := c.Fetch(context.Background(), "missing"); err == nil {
		t.Fatal("Fetch() on 404 = nil error, want error")
	}
}
