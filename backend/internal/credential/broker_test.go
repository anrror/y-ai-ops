package credential

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"aiops/internal/vault"
)

// fakeResolver 是 Resolver 的测试替身：返回固定值或固定错误，并记录调用次数。
type fakeResolver struct {
	mu    sync.Mutex
	value string
	err   error
	calls int
}

func (f *fakeResolver) Resolve(_ context.Context, ref string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return "", f.err
	}
	return f.value, nil
}

func (f *fakeResolver) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

// TestBroker_ResolveVaultRef_OK 验证 vault:// 引用成功解析时返回 resolver 的固定值。
func TestBroker_ResolveVaultRef_OK(t *testing.T) {
	r := &fakeResolver{value: "s3cr3t"}
	b := New(r)

	got, err := b.Resolve(context.Background(), "vault://secret/myapp/db#password")
	if err != nil {
		t.Fatalf("Resolve() error = %v, want nil", err)
	}
	if got != "s3cr3t" {
		t.Errorf("Resolve() = %q, want %q", got, "s3cr3t")
	}
}

// TestBroker_ResolveVaultRef_ResolverError 验证 fail-closed：resolver 返回错误时
// Broker 必须返回错误，不得回退到空串或静态值。
func TestBroker_ResolveVaultRef_ResolverError(t *testing.T) {
	r := &fakeResolver{err: errors.New("vault: boom")}
	b := New(r)

	got, err := b.Resolve(context.Background(), "vault://secret/myapp/db#password")
	if err == nil {
		t.Fatalf("Resolve() = (%q, nil), want error (fail-closed)", got)
	}
	if got != "" {
		t.Errorf("Resolve() value = %q, want empty on error", got)
	}
}

// TestBroker_ResolveDirectValue 验证直接值（非 vault://）原样返回，且不调用 resolver。
func TestBroker_ResolveDirectValue(t *testing.T) {
	r := &fakeResolver{value: "should-not-be-used"}
	b := New(r)

	got, err := b.Resolve(context.Background(), "plaintext-from-env")
	if err != nil {
		t.Fatalf("Resolve() error = %v, want nil", err)
	}
	if got != "plaintext-from-env" {
		t.Errorf("Resolve() = %q, want %q", got, "plaintext-from-env")
	}
	if n := r.callCount(); n != 0 {
		t.Errorf("resolver called %d times, want 0 for direct value", n)
	}
}

// TestBroker_ResolveVaultRef_Cached 验证缓存：同一引用第二次解析不再调用 resolver。
func TestBroker_ResolveVaultRef_Cached(t *testing.T) {
	r := &fakeResolver{value: "cached-value"}
	b := New(r)
	ref := "vault://secret/myapp/db#password"

	first, err := b.Resolve(context.Background(), ref)
	if err != nil {
		t.Fatalf("first Resolve() error = %v, want nil", err)
	}
	second, err := b.Resolve(context.Background(), ref)
	if err != nil {
		t.Fatalf("second Resolve() error = %v, want nil", err)
	}
	if first != "cached-value" || second != "cached-value" {
		t.Errorf("Resolve() = (%q, %q), want both %q", first, second, "cached-value")
	}
	if n := r.callCount(); n != 1 {
		t.Errorf("resolver called %d times, want 1 (second hit cache)", n)
	}
}

// TestBroker_ResolveVaultRef_Malformed 验证畸形 vault:// 引用 fail-closed：
// 缺少 #field 时必须返回错误，不调用 resolver。
func TestBroker_ResolveVaultRef_Malformed(t *testing.T) {
	r := &fakeResolver{value: "x"}
	b := New(r)

	got, err := b.Resolve(context.Background(), "vault://secret/myapp/db")
	if err == nil {
		t.Fatalf("Resolve() with malformed ref = (%q, nil), want error", got)
	}
	if n := r.callCount(); n != 0 {
		t.Errorf("resolver called %d times, want 0 for malformed ref", n)
	}
}

// TestVaultResolver_Resolve_OK 验证 VaultResolver 接真实 internal/vault：
// 假 Vault 返回双层 data，解析出指定字段值。
func TestVaultResolver_Resolve_OK(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/secret/data/myapp/db" {
			t.Errorf("path = %q, want /v1/secret/data/myapp/db", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"data":{"username":"admin","password":"hunter2"},"metadata":{"version":1}}}`))
	}))
	defer srv.Close()

	r := NewVaultResolver(vault.New(srv.URL, "s.test-token"))
	got, err := r.Resolve(context.Background(), "vault://myapp/db#password")
	if err != nil {
		t.Fatalf("Resolve() error = %v, want nil", err)
	}
	if got != "hunter2" {
		t.Errorf("Resolve() = %q, want %q", got, "hunter2")
	}
}

// TestVaultResolver_Resolve_MissingField 验证字段缺失时 fail-closed：返回错误。
func TestVaultResolver_Resolve_MissingField(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"data":{"username":"admin"},"metadata":{"version":1}}}`))
	}))
	defer srv.Close()

	r := NewVaultResolver(vault.New(srv.URL, "s.test-token"))
	got, err := r.Resolve(context.Background(), "vault://myapp/db#password")
	if err == nil {
		t.Fatalf("Resolve() = (%q, nil), want error for missing field", got)
	}
}

// TestVaultResolver_Resolve_NonStringField 验证字段值非 string 时返回错误（不强制转 string）。
func TestVaultResolver_Resolve_NonStringField(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"data":{"port":5432},"metadata":{"version":1}}}`))
	}))
	defer srv.Close()

	r := NewVaultResolver(vault.New(srv.URL, "s.test-token"))
	got, err := r.Resolve(context.Background(), "vault://myapp/db#port")
	if err == nil {
		t.Fatalf("Resolve() = (%q, nil), want error for non-string field", got)
	}
}

// TestVaultResolver_Resolve_Malformed 验证 VaultResolver 对畸形引用的 fail-closed。
func TestVaultResolver_Resolve_Malformed(t *testing.T) {
	r := NewVaultResolver(vault.New("http://127.0.0.1:1", "t"))
	for _, ref := range []string{"vault://nofield", "vault://#onlyfield", "vault://"} {
		if _, err := r.Resolve(context.Background(), ref); err == nil {
			t.Errorf("Resolve(%q) = nil error, want error", ref)
		}
	}
}

// TestParseRef 覆盖引用解析的边界：正常、缺字段、空路径。
func TestParseRef(t *testing.T) {
	cases := []struct {
		ref       string
		path      string
		field     string
		wantError bool
	}{
		{"vault://secret/myapp/db#password", "secret/myapp/db", "password", false},
		{"vault://a/b/c#x", "a/b/c", "x", false},
		{"vault://no-hash", "", "", true},
		{"vault://path#", "", "", true},
		{"vault://#field", "", "", true},
		{"vault://", "", "", true},
	}
	for _, c := range cases {
		path, field, err := parseRef(c.ref)
		if c.wantError {
			if err == nil {
				t.Errorf("parseRef(%q) = nil error, want error", c.ref)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseRef(%q) error = %v, want nil", c.ref, err)
			continue
		}
		if path != c.path || field != c.field {
			t.Errorf("parseRef(%q) = (%q, %q), want (%q, %q)", c.ref, path, field, c.path, c.field)
		}
	}
}
