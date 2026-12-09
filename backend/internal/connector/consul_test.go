package connector

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestConsulDiscover_Keys 验证 Discover 返回 key 清单，方法为 GET。
func TestConsulDiscover_Keys(t *testing.T) {
	var gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		if r.URL.Path != "/v1/kv/app" || r.URL.RawQuery != "keys" {
			t.Errorf("path/query = %q?%s, want /v1/kv/app?keys", r.URL.Path, r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`["app/config","app/secret"]`))
	}))
	defer srv.Close()

	c := NewConsul(srv.URL, "tok").SetPrefix("app")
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
	if assets[0].ID != "app/config" || assets[0].Type != SourceConsulKV {
		t.Errorf("assets[0] = %+v, want ID=app/config Type=consul_kv", assets[0])
	}
	if assets[1].ID != "app/secret" {
		t.Errorf("assets[1].ID = %q, want app/secret", assets[1].ID)
	}
}

// TestConsulFetch_Base64Value 验证 Fetch 解析 base64 Value，断言 X-Consul-Token 头与 GET 方法。
func TestConsulFetch_Base64Value(t *testing.T) {
	var gotToken, gotMethod string
	val := base64.StdEncoding.EncodeToString([]byte("hello consul"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotToken = r.Header.Get("X-Consul-Token")
		if r.URL.Path != "/v1/kv/app/config" {
			t.Errorf("path = %q, want /v1/kv/app/config", r.URL.Path)
		}
		_, _ = w.Write([]byte(`[{"Key":"app/config","Value":"` + val + `"}]`))
	}))
	defer srv.Close()

	c := NewConsul(srv.URL, "s.consul-token")
	rec, err := c.Fetch(context.Background(), "app/config")
	if err != nil {
		t.Fatalf("Fetch() error = %v, want nil", err)
	}
	if gotMethod != http.MethodGet {
		t.Errorf("method = %q, want GET (只读)", gotMethod)
	}
	if gotToken != "s.consul-token" {
		t.Errorf("X-Consul-Token = %q, want s.consul-token", gotToken)
	}
	if rec.SourceType != SourceConsulKV || rec.AssetID != "app/config" {
		t.Errorf("rec = %+v, want SourceType=consul_kv AssetID=app/config", rec)
	}
	if rec.Data["value"] != "hello consul" {
		t.Errorf("Data[value] = %q, want hello consul", rec.Data["value"])
	}
}

// TestConsulFetch_EmptyList 验证空响应（key 不存在）返回 error。
func TestConsulFetch_EmptyList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()

	c := NewConsul(srv.URL, "")
	if _, err := c.Fetch(context.Background(), "missing"); err == nil {
		t.Fatal("Fetch() with empty response = nil error, want error")
	}
}

// TestConsulFetch_NotFound 验证 404 返回 error（fail-closed）。
func TestConsulFetch_NotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer srv.Close()

	c := NewConsul(srv.URL, "")
	if _, err := c.Fetch(context.Background(), "missing"); err == nil {
		t.Fatal("Fetch() on 404 = nil error, want error")
	}
}
