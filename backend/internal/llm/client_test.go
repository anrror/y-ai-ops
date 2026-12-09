package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// okChatResponse 是 OpenAI 兼容 /chat/completions 的成功响应。
const okChatResponse = `{"choices":[{"message":{"role":"assistant","content":"hello from llm"}}]}`

// TestCompleteSingleProviderSuccess 单 provider 成功：断言 content 正确、
// 请求头含 Authorization、body 含 model 与 prompt。
func TestCompleteSingleProviderSuccess(t *testing.T) {
	var gotAuth, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, okChatResponse)
	}))
	defer srv.Close()

	c := New(Provider{Name: "primary", Endpoint: srv.URL, APIKey: "sk-test", Model: "gpt-4o"})
	got, err := c.Complete(context.Background(), "summarize these logs")
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if got != "hello from llm" {
		t.Fatalf("Complete = %q, want %q", got, "hello from llm")
	}
	if gotAuth != "Bearer sk-test" {
		t.Fatalf("Authorization = %q, want %q", gotAuth, "Bearer sk-test")
	}
	var body struct {
		Model       string `json:"model"`
		Temperature *int   `json:"temperature"`
		Messages    []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal([]byte(gotBody), &body); err != nil {
		t.Fatalf("request body not JSON: %v", err)
	}
	if body.Model != "gpt-4o" {
		t.Fatalf("body.model = %q, want %q", body.Model, "gpt-4o")
	}
	if len(body.Messages) != 1 || body.Messages[0].Role != "user" || body.Messages[0].Content != "summarize these logs" {
		t.Fatalf("body.messages = %+v, want single user message with prompt", body.Messages)
	}
	if body.Temperature == nil || *body.Temperature != 0 {
		t.Fatalf("body.temperature = %v, want 0", body.Temperature)
	}
}

// TestCompleteFallback 第一个 provider 500，第二个 200：断言取第二个 content。
func TestCompleteFallback(t *testing.T) {
	var primaryHits, backupHits int
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		primaryHits++
		http.Error(w, "primary down", http.StatusInternalServerError)
	}))
	defer primary.Close()
	backup := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		backupHits++
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"backup answer"}}]}`)
	}))
	defer backup.Close()

	c := New(
		Provider{Name: "primary", Endpoint: primary.URL, APIKey: "k1", Model: "m1"},
		Provider{Name: "backup", Endpoint: backup.URL, APIKey: "k2", Model: "m2"},
	)
	got, err := c.Complete(context.Background(), "hello")
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if got != "backup answer" {
		t.Fatalf("Complete = %q, want %q", got, "backup answer")
	}
	if primaryHits != 1 {
		t.Fatalf("primary hits = %d, want 1", primaryHits)
	}
	if backupHits != 1 {
		t.Fatalf("backup hits = %d, want 1", backupHits)
	}
}

// TestCompleteAllFail 两个 provider 都 500：断言返回 error。
func TestCompleteAllFail(t *testing.T) {
	fail := func(name string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, name+" failed", http.StatusInternalServerError)
		}))
	}
	p1 := fail("primary")
	defer p1.Close()
	p2 := fail("backup")
	defer p2.Close()

	c := New(
		Provider{Name: "primary", Endpoint: p1.URL, APIKey: "k1", Model: "m1"},
		Provider{Name: "backup", Endpoint: p2.URL, APIKey: "k2", Model: "m2"},
	)
	_, err := c.Complete(context.Background(), "hello")
	if err == nil {
		t.Fatal("Complete = nil error, want error when all providers fail")
	}
}

// TestCompleteInvalidJSON 响应 JSON 不合法：返回 error，不 panic。
func TestCompleteInvalidJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "not-json{{")
	}))
	defer srv.Close()

	c := New(Provider{Name: "p", Endpoint: srv.URL, APIKey: "k", Model: "m"})
	_, err := c.Complete(context.Background(), "hello")
	if err == nil {
		t.Fatal("Complete = nil error, want decode error")
	}
}

// TestCompleteEmptyChoices choices 为空：返回 error，不 panic。
func TestCompleteEmptyChoices(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"choices":[]}`)
	}))
	defer srv.Close()

	c := New(Provider{Name: "p", Endpoint: srv.URL, APIKey: "k", Model: "m"})
	_, err := c.Complete(context.Background(), "hello")
	if err == nil {
		t.Fatal("Complete = nil error, want empty-choices error")
	}
}

// TestCompleteEmptyProviders New() 无 provider：Complete 返回 error，不 panic。
func TestCompleteEmptyProviders(t *testing.T) {
	c := New()
	_, err := c.Complete(context.Background(), "hello")
	if err == nil {
		t.Fatal("Complete = nil error, want error with no providers")
	}
}

// TestCompletePostsToChatCompletionsPath 请求路径为 {Endpoint}/chat/completions。
func TestCompletePostsToChatCompletionsPath(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = io.WriteString(w, okChatResponse)
	}))
	defer srv.Close()

	c := New(Provider{Name: "p", Endpoint: strings.TrimRight(srv.URL, "/"), APIKey: "k", Model: "m"})
	if _, err := c.Complete(context.Background(), "hi"); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if gotPath != "/chat/completions" {
		t.Fatalf("path = %q, want %q", gotPath, "/chat/completions")
	}
}
