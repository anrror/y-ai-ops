package imsender

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"aiops/internal/im"
)

// TestWecomSender_Send_Success 企微投递成功：断言 body 的 msgtype=markdown 与 content。
func TestWecomSender_Send_Success(t *testing.T) {
	var got struct {
		MsgType  string `json:"msgtype"`
		Markdown struct {
			Content string `json:"content"`
		} `json:"markdown"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	s := NewWecomSender(srv.URL)
	if err := s.Send(context.Background(), Message{Title: "T", Content: "hello wecom"}); err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	if got.MsgType != "markdown" {
		t.Errorf("msgtype = %q, want %q", got.MsgType, "markdown")
	}
	if got.Markdown.Content != "hello wecom" {
		t.Errorf("content = %q, want %q", got.Markdown.Content, "hello wecom")
	}
}

// TestWecomSender_Send_Non2xx 企微非 2xx 响应须返回 error。
func TestWecomSender_Send_Non2xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	s := NewWecomSender(srv.URL)
	if err := s.Send(context.Background(), Message{Content: "x"}); err == nil {
		t.Fatal("Send() error = nil, want error on non-2xx")
	}
}

// TestDingtalkSender_Send_Success 钉钉投递成功：URL 含 timestamp/sign 且 sign 与
// im.Sign 独立计算一致，body 为 markdown + title/text。
func TestDingtalkSender_Send_Success(t *testing.T) {
	const secret = "SEC1234567890abcdef"
	var gotTS, gotSign string
	var gotBody struct {
		MsgType  string `json:"msgtype"`
		Markdown struct {
			Title string `json:"title"`
			Text  string `json:"text"`
		} `json:"markdown"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTS = r.URL.Query().Get("timestamp")
		gotSign = r.URL.Query().Get("sign")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	s := NewDingtalkSender(srv.URL, secret)
	if err := s.Send(context.Background(), Message{Title: "告警", Content: "磁盘 90%"}); err != nil {
		t.Fatalf("Send() error = %v", err)
	}

	if gotTS == "" || gotSign == "" {
		t.Fatalf("timestamp/sign missing: ts=%q sign=%q", gotTS, gotSign)
	}
	ts, err := strconv.ParseInt(gotTS, 10, 64)
	if err != nil {
		t.Fatalf("parse timestamp %q: %v", gotTS, err)
	}
	wantRaw, err := url.QueryUnescape(im.Sign(ts, secret))
	if err != nil {
		t.Fatalf("QueryUnescape(im.Sign): %v", err)
	}
	if gotSign != wantRaw {
		t.Errorf("sign = %q, want %q", gotSign, wantRaw)
	}
	if gotBody.MsgType != "markdown" {
		t.Errorf("msgtype = %q, want markdown", gotBody.MsgType)
	}
	if gotBody.Markdown.Title != "告警" || gotBody.Markdown.Text != "磁盘 90%" {
		t.Errorf("markdown = %+v", gotBody.Markdown)
	}
}

// TestDingtalkSender_Send_Non2xx 钉钉非 2xx 响应须返回 error。
func TestDingtalkSender_Send_Non2xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()

	s := NewDingtalkSender(srv.URL, "SEC")
	if err := s.Send(context.Background(), Message{Content: "x"}); err == nil {
		t.Fatal("Send() error = nil, want error on non-2xx")
	}
}

// TestQQSender_Send_Success QQ 投递成功：签名头存在且可被 im.VerifyEd25519 验签通过。
func TestQQSender_Send_Success(t *testing.T) {
	seedBytes := []byte("01234567890123456789012345678901") // 32 字节
	seedB64 := base64.StdEncoding.EncodeToString(seedBytes)

	var gotSigHeader, gotTSHeader string
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSigHeader = r.Header.Get("X-Signature-Ed25519")
		gotTSHeader = r.Header.Get("X-Signature-Timestamp")
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	s := NewQQSender(srv.URL, seedB64)
	if err := s.Send(context.Background(), Message{Content: "hello qq"}); err != nil {
		t.Fatalf("Send() error = %v", err)
	}

	if gotSigHeader == "" || gotTSHeader == "" {
		t.Fatalf("signature headers missing: sig=%q ts=%q", gotSigHeader, gotTSHeader)
	}
	sig, err := base64.StdEncoding.DecodeString(gotSigHeader)
	if err != nil {
		t.Fatalf("decode signature: %v", err)
	}
	if !im.VerifyEd25519(seedBytes, append([]byte(gotTSHeader), gotBody...), sig) {
		t.Fatal("im.VerifyEd25519 = false, want true")
	}
}

// TestQQSender_Send_Non2xx QQ 非 2xx 响应须返回 error。
func TestQQSender_Send_Non2xx(t *testing.T) {
	seedB64 := base64.StdEncoding.EncodeToString([]byte("01234567890123456789012345678901"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()

	s := NewQQSender(srv.URL, seedB64)
	if err := s.Send(context.Background(), Message{Content: "x"}); err == nil {
		t.Fatal("Send() error = nil, want error on non-2xx")
	}
}

// TestQQSender_Send_InvalidSeed 非法 base64 seed 须在发起请求前返回 error。
func TestQQSender_Send_InvalidSeed(t *testing.T) {
	s := NewQQSender("http://127.0.0.1:0", "!!!not-base64!!!")
	if err := s.Send(context.Background(), Message{Content: "x"}); err == nil {
		t.Fatal("Send() error = nil, want error on invalid seed")
	}
}

// TestQQSender_Send_SeedWrongLength 合法 base64 但长度非 32 字节的 seed 须返回 error。
func TestQQSender_Send_SeedWrongLength(t *testing.T) {
	s := NewQQSender("http://127.0.0.1:0", base64.StdEncoding.EncodeToString([]byte("short")))
	if err := s.Send(context.Background(), Message{Content: "x"}); err == nil {
		t.Fatal("Send() error = nil, want error on wrong seed length")
	}
}
