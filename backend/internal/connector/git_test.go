package connector

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestGitDiscover_BlobsOnly 验证 Discover 只返回 blob 条目（tree 被过滤），方法为 GET。
func TestGitDiscover_BlobsOnly(t *testing.T) {
	var gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		if r.URL.Path != "/api/v4/projects/group/repo/repository/tree" {
			t.Errorf("path = %q, want /api/v4/projects/group/repo/repository/tree", r.URL.Path)
		}
		if r.URL.Query().Get("recursive") != "true" || r.URL.Query().Get("per_page") != "100" {
			t.Errorf("query = %q, want recursive=true&per_page=100", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`[
			{"name":"main.go","path":"cmd/main.go","type":"blob"},
			{"name":"config","path":"config","type":"tree"},
			{"name":"go.mod","path":"go.mod","type":"blob"}
		]`))
	}))
	defer srv.Close()

	g := NewGit(srv.URL, "tok").SetProject("group/repo")
	assets, err := g.Discover(context.Background())
	if err != nil {
		t.Fatalf("Discover() error = %v, want nil", err)
	}
	if gotMethod != http.MethodGet {
		t.Errorf("method = %q, want GET (只读)", gotMethod)
	}
	if len(assets) != 2 {
		t.Fatalf("len(assets) = %d, want 2 (blob only)", len(assets))
	}
	if assets[0].ID != "cmd/main.go" || assets[0].Type != AssetTypeGitFile || assets[0].Name != "cmd/main.go" {
		t.Errorf("assets[0] = %+v, want ID=Name=cmd/main.go Type=git_file", assets[0])
	}
	if assets[1].ID != "go.mod" {
		t.Errorf("assets[1].ID = %q, want go.mod", assets[1].ID)
	}
}

// TestGitFetch_Content 验证 Fetch 返回文件原文，路径 URL 编码，方法为 GET。
func TestGitFetch_Content(t *testing.T) {
	var gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		if r.URL.EscapedPath() != "/api/v4/projects/group%2Frepo/repository/files/cmd%2Fmain.go/raw" {
			t.Errorf("escaped path = %q, want ...files/cmd%%2Fmain.go/raw", r.URL.EscapedPath())
		}
		if r.URL.Query().Get("ref") != "main" {
			t.Errorf("ref = %q, want main", r.URL.Query().Get("ref"))
		}
		_, _ = w.Write([]byte("package main\n"))
	}))
	defer srv.Close()

	g := NewGit(srv.URL, "tok").SetProject("group/repo")
	rec, err := g.Fetch(context.Background(), "cmd/main.go")
	if err != nil {
		t.Fatalf("Fetch() error = %v, want nil", err)
	}
	if gotMethod != http.MethodGet {
		t.Errorf("method = %q, want GET (只读)", gotMethod)
	}
	if rec.SourceType != SourceGitRepo || rec.AssetID != "cmd/main.go" {
		t.Errorf("rec = %+v, want SourceType=git_repo AssetID=cmd/main.go", rec)
	}
	if rec.Data["content"] != "package main\n" {
		t.Errorf("Data[content] = %q, want package main\\n", rec.Data["content"])
	}
}

// TestGitFetch_AuthHeader 验证 PRIVATE-TOKEN 头作为鉴权头发出。
func TestGitFetch_AuthHeader(t *testing.T) {
	var gotToken string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotToken = r.Header.Get("PRIVATE-TOKEN")
		_, _ = w.Write([]byte("k=v"))
	}))
	defer srv.Close()

	g := NewGit(srv.URL, "glpat-readonly").SetProject("repo")
	if _, err := g.Fetch(context.Background(), "a.txt"); err != nil {
		t.Fatalf("Fetch() error = %v, want nil", err)
	}
	if gotToken != "glpat-readonly" {
		t.Errorf("PRIVATE-TOKEN = %q, want glpat-readonly", gotToken)
	}
}

// TestGitFetch_NotFound 验证 404 返回 error（fail-closed）。
func TestGitFetch_NotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "404 Not Found", http.StatusNotFound)
	}))
	defer srv.Close()

	g := NewGit(srv.URL, "").SetProject("repo")
	if _, err := g.Fetch(context.Background(), "missing.go"); err == nil {
		t.Fatal("Fetch() on 404 = nil error, want error")
	}
}

// TestGitDiscover_NotFound 验证 Discover 404 返回 error（fail-closed）。
func TestGitDiscover_NotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "project not found", http.StatusNotFound)
	}))
	defer srv.Close()

	g := NewGit(srv.URL, "").SetProject("missing")
	if _, err := g.Discover(context.Background()); err == nil {
		t.Fatal("Discover() on 404 = nil error, want error")
	}
}
