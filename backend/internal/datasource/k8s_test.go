package datasource

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// writeTestKubeconfig 写一个最小 kubeconfig：server 指向 httptest 地址，
// 无用户/CA（供 NewK8sClientWithHTTPClient 走注入 http.Client 路径）。
func writeTestKubeconfig(t *testing.T, serverURL string) string {
	t.Helper()
	content := "clusters:\n" +
		"  - name: test\n" +
		"    cluster:\n" +
		"      server: " + serverURL + "\n" +
		"contexts:\n" +
		"  - name: test\n" +
		"    context:\n" +
		"      cluster: test\n" +
		"      namespace: default\n" +
		"current-context: test\n"
	path := filepath.Join(t.TempDir(), "kubeconfig.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write kubeconfig: %v", err)
	}
	return path
}

// newTestK8sSource 起 fake apiserver（/version + /namespaces）并返回 K8sSource。
func newTestK8sSource(t *testing.T) (Source, *string) {
	t.Helper()
	var gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/version":
			_, _ = w.Write([]byte(`{"major":"1","minor":"29","gitVersion":"v1.29.2"}`))
		case "/api/v1/namespaces":
			_, _ = w.Write([]byte(`{"items":[{"metadata":{"name":"default"}},{"metadata":{"name":"kube-system"}}]}`))
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	c, err := NewK8sClientWithHTTPClient(writeTestKubeconfig(t, srv.URL), srv.Client())
	if err != nil {
		t.Fatalf("NewK8sClientWithHTTPClient() error = %v", err)
	}
	return NewK8sSource("k8s-main", c), &gotMethod
}

// TestK8sSourceTypeAndName 验证 Type()/Name()。
func TestK8sSourceTypeAndName(t *testing.T) {
	s, _ := newTestK8sSource(t)
	if s.Name() != "k8s-main" {
		t.Fatalf("Name() = %q, want %q", s.Name(), "k8s-main")
	}
	if s.Type() != TypeK8s {
		t.Fatalf("Type() = %q, want %q", s.Type(), TypeK8s)
	}
}

// TestK8sSourcePing 验证 Ping GET /version 成功且为 GET 方法（只读）。
func TestK8sSourcePing(t *testing.T) {
	s, gotMethod := newTestK8sSource(t)
	if err := s.Ping(context.Background()); err != nil {
		t.Fatalf("Ping() error = %v, want nil", err)
	}
	if *gotMethod != http.MethodGet {
		t.Fatalf("method = %q, want GET (只读)", *gotMethod)
	}
}

// TestK8sSourceDescribe 验证 Describe 映射为
// {"git_version": "...", "namespaces": [...], "namespace_count": N}。
func TestK8sSourceDescribe(t *testing.T) {
	s, _ := newTestK8sSource(t)

	d, err := s.Describe(context.Background())
	if err != nil {
		t.Fatalf("Describe() error = %v, want nil", err)
	}
	if d["git_version"] != "v1.29.2" {
		t.Fatalf("git_version = %v, want %q", d["git_version"], "v1.29.2")
	}
	ns, ok := d["namespaces"].([]string)
	if !ok {
		t.Fatalf("namespaces = %v (%T), want []string", d["namespaces"], d["namespaces"])
	}
	if len(ns) != 2 || ns[0] != "default" || ns[1] != "kube-system" {
		t.Fatalf("namespaces = %v, want [default kube-system]", ns)
	}
	if d["namespace_count"] != 2 {
		t.Fatalf("namespace_count = %v, want 2", d["namespace_count"])
	}
}

// TestK8sSourcePingNotFound 验证 /version 非 200 时 Ping 报错（fail-closed）。
func TestK8sSourcePingNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer srv.Close()

	c, err := NewK8sClientWithHTTPClient(writeTestKubeconfig(t, srv.URL), srv.Client())
	if err != nil {
		t.Fatalf("NewK8sClientWithHTTPClient() error = %v", err)
	}
	s := NewK8sSource("k8s-main", c)
	if err := s.Ping(context.Background()); err == nil {
		t.Fatal("Ping() error = nil, want non-nil on 404")
	}
}

// TestNewK8sClientWithHTTPClientBadKubeconfig 验证非法 kubeconfig 报错。
func TestNewK8sClientWithHTTPClientBadKubeconfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.yaml")
	if err := os.WriteFile(path, []byte("clusters:\n"), 0o600); err != nil {
		t.Fatalf("write kubeconfig: %v", err)
	}
	if _, err := NewK8sClientWithHTTPClient(path, &http.Client{}); err == nil {
		t.Fatal("NewK8sClientWithHTTPClient() error = nil, want non-nil")
	}
}

// TestNewK8sClientMissingFile 验证 kubeconfig 文件不存在时 NewK8sClient 报错。
func TestNewK8sClientMissingFile(t *testing.T) {
	if _, err := NewK8sClient(filepath.Join(t.TempDir(), "nope.yaml")); err == nil {
		t.Fatal("NewK8sClient() error = nil, want non-nil on missing file")
	}
}
