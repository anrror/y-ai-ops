package connector

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestNacosFetch_ConfigText 验证 Fetch 返回配置文本（解析为 Record.Data["content"]），方法为 GET。
func TestNacosFetch_ConfigText(t *testing.T) {
	var gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		if r.URL.Query().Get("dataId") != "app.yaml" {
			t.Errorf("dataId = %q, want app.yaml", r.URL.Query().Get("dataId"))
		}
		if r.URL.Query().Get("group") != "DEFAULT_GROUP" {
			t.Errorf("group = %q, want DEFAULT_GROUP", r.URL.Query().Get("group"))
		}
		_, _ = w.Write([]byte("server:\n  port: 8080\n"))
	}))
	defer srv.Close()

	n := NewNacos(srv.URL, "", "")
	rec, err := n.Fetch(context.Background(), "app.yaml")
	if err != nil {
		t.Fatalf("Fetch() error = %v, want nil", err)
	}
	if gotMethod != http.MethodGet {
		t.Errorf("method = %q, want GET (只读)", gotMethod)
	}
	if rec.SourceType != SourceNacosConfig || rec.AssetID != "app.yaml" {
		t.Errorf("rec = %+v, want SourceType=nacos_config AssetID=app.yaml", rec)
	}
	if rec.Data["content"] != "server:\n  port: 8080\n" {
		t.Errorf("Data[content] = %q, want raw config text", rec.Data["content"])
	}
}

// TestNacosFetch_AccessTokenHeader 验证 accessToken 作为请求头发出（鉴权头正确）。
func TestNacosFetch_AccessTokenHeader(t *testing.T) {
	var gotToken string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotToken = r.Header.Get("accessToken")
		_, _ = w.Write([]byte("k=v"))
	}))
	defer srv.Close()

	n := NewNacosWithToken(srv.URL, "s.nacos-token")
	if _, err := n.Fetch(context.Background(), "cfg"); err != nil {
		t.Fatalf("Fetch() error = %v, want nil", err)
	}
	if gotToken != "s.nacos-token" {
		t.Errorf("accessToken header = %q, want s.nacos-token", gotToken)
	}
}

// TestNacosFetch_CredentialsQuery 验证 username/password 作为查询参数发出。
func TestNacosFetch_CredentialsQuery(t *testing.T) {
	var gotUser, gotPass string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUser = r.URL.Query().Get("username")
		gotPass = r.URL.Query().Get("password")
		_, _ = w.Write([]byte("k=v"))
	}))
	defer srv.Close()

	n := NewNacos(srv.URL, "nacos", "secret")
	if _, err := n.Fetch(context.Background(), "cfg"); err != nil {
		t.Fatalf("Fetch() error = %v, want nil", err)
	}
	if gotUser != "nacos" || gotPass != "secret" {
		t.Errorf("username/password = %q/%q, want nacos/secret", gotUser, gotPass)
	}
}

// TestNacosDiscover_Empty 验证 Discover 本期返回空清单且无错误。
func TestNacosDiscover_Empty(t *testing.T) {
	n := NewNacos("http://unused", "", "")
	assets, err := n.Discover(context.Background())
	if err != nil {
		t.Fatalf("Discover() error = %v, want nil", err)
	}
	if len(assets) != 0 {
		t.Errorf("len(assets) = %d, want 0", len(assets))
	}
}

// TestNacosFetch_NotFound 验证 404 返回 error（fail-closed）。
func TestNacosFetch_NotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "config not found", http.StatusNotFound)
	}))
	defer srv.Close()

	n := NewNacos(srv.URL, "", "")
	if _, err := n.Fetch(context.Background(), "missing"); err == nil {
		t.Fatal("Fetch() on 404 = nil error, want error")
	}
}
