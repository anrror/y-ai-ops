package vault

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestReadSecret_OK 验证 KV v2 双层 data 结构的正常读取：
// 返回内层 data.data map，且请求携带正确的 X-Vault-Token 头。
func TestReadSecret_OK(t *testing.T) {
	var gotToken string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotToken = r.Header.Get("X-Vault-Token")
		if r.URL.Path != "/v1/secret/data/myapp/db" {
			t.Errorf("path = %q, want /v1/secret/data/myapp/db", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"data":{"username":"admin","password":"hunter2","port":5432},"metadata":{"version":1}}}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "s.test-token")
	got, err := c.ReadSecret(context.Background(), "myapp/db")
	if err != nil {
		t.Fatalf("ReadSecret() error = %v, want nil", err)
	}

	if got["username"] != "admin" {
		t.Errorf("username = %v, want admin", got["username"])
	}
	if got["password"] != "hunter2" {
		t.Errorf("password = %v, want hunter2", got["password"])
	}
	if got["port"] != float64(5432) {
		t.Errorf("port = %v (%T), want 5432", got["port"], got["port"])
	}
	if gotToken != "s.test-token" {
		t.Errorf("X-Vault-Token = %q, want s.test-token", gotToken)
	}
}

// TestReadSecret_MissingInnerData 验证 fail-closed：响应只有 metadata、无内层 data.data
// 时必须返回错误，不得返回空 map 或 nil 结果。
func TestReadSecret_MissingInnerData(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"metadata":{"version":1}}}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "s.test-token")
	got, err := c.ReadSecret(context.Background(), "myapp/db")
	if err == nil {
		t.Fatalf("ReadSecret() with missing inner data = nil error, want error (got=%v)", got)
	}
}

// TestReadSecret_EmptyInnerData 验证 fail-closed：内层 data.data 存在但为空对象同样报错。
func TestReadSecret_EmptyInnerData(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"data":{},"metadata":{"version":1}}}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "s.test-token")
	_, err := c.ReadSecret(context.Background(), "myapp/db")
	if err == nil {
		t.Fatal("ReadSecret() with empty inner data = nil error, want error")
	}
}

// TestReadSecret_NotFound 验证 fail-closed：404 必须返回错误，不得 fallback 静态值。
func TestReadSecret_NotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"errors":[]}`, http.StatusNotFound)
	}))
	defer srv.Close()

	c := New(srv.URL, "s.test-token")
	_, err := c.ReadSecret(context.Background(), "missing/path")
	if err == nil {
		t.Fatal("ReadSecret() on 404 = nil error, want error")
	}
}

// TestReadSecret_Forbidden 验证 fail-closed：403 必须返回错误。
func TestReadSecret_Forbidden(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"errors":["permission denied"]}`, http.StatusForbidden)
	}))
	defer srv.Close()

	c := New(srv.URL, "s.test-token")
	_, err := c.ReadSecret(context.Background(), "myapp/db")
	if err == nil {
		t.Fatal("ReadSecret() on 403 = nil error, want error")
	}
}

// TestReadSecret_InvalidJSON 验证解析失败返回错误且不 panic。
func TestReadSecret_InvalidJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`not-json`))
	}))
	defer srv.Close()

	c := New(srv.URL, "s.test-token")
	_, err := c.ReadSecret(context.Background(), "myapp/db")
	if err == nil {
		t.Fatal("ReadSecret() with invalid JSON = nil error, want error")
	}
}

// TestReadSecret_ValidJSONWrongShape 验证 JSON 合法但结构不符（顶层 data 非对象）也报错。
func TestReadSecret_ValidJSONWrongShape(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "s.test-token")
	_, err := c.ReadSecret(context.Background(), "myapp/db")
	if err == nil {
		t.Fatal("ReadSecret() with wrong shape = nil error, want error")
	}
}
