package httphandler_test

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"aiops/internal/alert"
	"aiops/internal/httphandler"
	"aiops/internal/im"
)

// fakeIngest 计数 IngestAlert / ResolveAlert 调用，并记录入参。
type fakeIngest struct {
	mu           sync.Mutex
	ingestCount  int
	resolveCount int
	lastWebhook  alert.AlertmanagerWebhook
	lastResolve  alert.ResolveReq
	ingestErr    error
}

func (f *fakeIngest) IngestAlert(ctx context.Context, req alert.AlertmanagerWebhook) (alert.Ack, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ingestCount++
	f.lastWebhook = req
	if f.ingestErr != nil {
		return alert.Ack{}, f.ingestErr
	}
	return alert.Ack{OK: true}, nil
}

func (f *fakeIngest) ResolveAlert(ctx context.Context, req alert.ResolveReq) (alert.Ack, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resolveCount++
	f.lastResolve = req
	return alert.Ack{OK: true}, nil
}

// fakePinger 可控返回 error 的 DB 探针。
type fakePinger struct{ err error }

func (p *fakePinger) PingContext(ctx context.Context) error { return p.err }

func newServer(ingest *fakeIngest, pinger httphandler.Pinger, wecomToken, dingtalkSecret string) http.Handler {
	return httphandler.New(ingest, nil, nil, nil, pinger, wecomToken, dingtalkSecret, nil).Handler()
}

func doJSON(t *testing.T, h http.Handler, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, rd)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHealthz(t *testing.T) {
	h := newServer(&fakeIngest{}, nil, "", "")
	rec := doJSON(t, h, http.MethodGet, "/healthz", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("healthz code = %d, want 200", rec.Code)
	}
	var got map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("healthz body unmarshal = %v", err)
	}
	if got["status"] != "ok" {
		t.Fatalf("healthz status = %q, want ok", got["status"])
	}
}

func TestReadyz_NoPinger(t *testing.T) {
	h := newServer(&fakeIngest{}, nil, "", "")
	rec := doJSON(t, h, http.MethodGet, "/readyz", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("readyz code = %d, want 200", rec.Code)
	}
	var got map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("readyz body unmarshal = %v", err)
	}
	if got["status"] != "no-db" {
		t.Fatalf("readyz status = %q, want no-db", got["status"])
	}
}

func TestReadyz_PingFail(t *testing.T) {
	h := newServer(&fakeIngest{}, &fakePinger{err: errors.New("down")}, "", "")
	rec := doJSON(t, h, http.MethodGet, "/readyz", "")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("readyz code = %d, want 503", rec.Code)
	}
	var got map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("readyz body unmarshal = %v", err)
	}
	if got["status"] != "not-ready" {
		t.Fatalf("readyz status = %q, want not-ready", got["status"])
	}
}

func TestReadyz_PingOK(t *testing.T) {
	h := newServer(&fakeIngest{}, &fakePinger{}, "", "")
	rec := doJSON(t, h, http.MethodGet, "/readyz", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("readyz code = %d, want 200", rec.Code)
	}
	var got map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("readyz body unmarshal = %v", err)
	}
	if got["status"] != "ready" {
		t.Fatalf("readyz status = %q, want ready", got["status"])
	}
}

func TestAlertmanager_Firing(t *testing.T) {
	ingest := &fakeIngest{}
	h := newServer(ingest, nil, "", "")

	body := `{"version":"4","status":"firing","alerts":[{"status":"firing","labels":{"alertname":"HighErrorRate","severity":"critical","fingerprint":"fp-123"},"annotations":{"summary":"boom"}}]}`
	rec := doJSON(t, h, http.MethodPost, "/v1/alertmanager", body)

	if rec.Code != http.StatusOK {
		t.Fatalf("alertmanager code = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	ingest.mu.Lock()
	defer ingest.mu.Unlock()
	if ingest.ingestCount != 1 {
		t.Fatalf("IngestAlert calls = %d, want 1", ingest.ingestCount)
	}
	if ingest.resolveCount != 0 {
		t.Fatalf("ResolveAlert calls = %d, want 0", ingest.resolveCount)
	}
	if ingest.lastWebhook.SourceFingerprint != "fp-123" {
		t.Fatalf("SourceFingerprint = %q, want fp-123", ingest.lastWebhook.SourceFingerprint)
	}
	if ingest.lastWebhook.SourceSystem != "alertmanager" {
		t.Fatalf("SourceSystem = %q, want alertmanager", ingest.lastWebhook.SourceSystem)
	}
	if ingest.lastWebhook.Severity != "critical" {
		t.Fatalf("Severity = %q, want critical", ingest.lastWebhook.Severity)
	}
}

func TestAlertmanager_Resolved(t *testing.T) {
	ingest := &fakeIngest{}
	h := newServer(ingest, nil, "", "")

	body := `{"version":"4","status":"resolved","alerts":[{"status":"resolved","labels":{"fingerprint":"fp-456"}}]}`
	rec := doJSON(t, h, http.MethodPost, "/v1/alertmanager", body)

	if rec.Code != http.StatusOK {
		t.Fatalf("alertmanager code = %d, want 200", rec.Code)
	}
	ingest.mu.Lock()
	defer ingest.mu.Unlock()
	if ingest.resolveCount != 1 {
		t.Fatalf("ResolveAlert calls = %d, want 1", ingest.resolveCount)
	}
	if ingest.ingestCount != 0 {
		t.Fatalf("IngestAlert calls = %d, want 0", ingest.ingestCount)
	}
	if ingest.lastResolve.SourceFingerprint != "fp-456" {
		t.Fatalf("Resolve SourceFingerprint = %q, want fp-456", ingest.lastResolve.SourceFingerprint)
	}
}

func TestAlertmanager_FingerprintFallbackToHash(t *testing.T) {
	ingest := &fakeIngest{}
	h := newServer(ingest, nil, "", "")

	// 无 fingerprint 字段、labels 无 fingerprint 键：应回退 labels JSON hash。
	body := `{"version":"4","alerts":[{"status":"firing","labels":{"alertname":"NoFP"}}]}`
	rec := doJSON(t, h, http.MethodPost, "/v1/alertmanager", body)

	if rec.Code != http.StatusOK {
		t.Fatalf("alertmanager code = %d, want 200", rec.Code)
	}
	ingest.mu.Lock()
	defer ingest.mu.Unlock()
	if ingest.lastWebhook.SourceFingerprint == "" {
		t.Fatal("SourceFingerprint 为空，want labels JSON hash")
	}
}

// wecom 官方验证 URL 向量（与 internal/im/wecom_test.go 一致）。
const (
	wecomToken     = "QDG6eK"
	wecomTimestamp = "1409659589"
	wecomNonce     = "263014780"
	wecomEchostr   = "P9nAzCzyDtyTWESHep1vC5X9xho/qYX3Zpb4yKa9SKld1DsH3Iyt3tP3zNdtp+4RPcs8TgAE7OaBO+FZXvnaqQ=="
	wecomSig       = "5c45ff5e21c57e6ad56bac8758b79b1d9ac89fd3"
)

func TestWecom_GET_Echostr_OK(t *testing.T) {
	h := newServer(&fakeIngest{}, nil, wecomToken, "")

	ts := strconv.FormatInt(time.Now().Unix(), 10)
	msgSig := im.SignForWecom(wecomToken, ts, wecomNonce, wecomEchostr)

	q := url.Values{}
	q.Set("msg_signature", msgSig)
	q.Set("timestamp", ts)
	q.Set("nonce", wecomNonce)
	q.Set("echostr", wecomEchostr)

	rec := doJSON(t, h, http.MethodGet, "/v1/im/wecom?"+q.Encode(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("wecom GET code = %d, want 200", rec.Code)
	}
	if got := rec.Body.String(); got != wecomEchostr {
		t.Fatalf("wecom GET body = %q, want echostr 原文 %q", got, wecomEchostr)
	}
}

func TestWecom_GET_NoToken_Forbidden(t *testing.T) {
	h := newServer(&fakeIngest{}, nil, "", "")

	q := url.Values{}
	q.Set("msg_signature", "x")
	q.Set("timestamp", strconv.FormatInt(time.Now().Unix(), 10))
	q.Set("nonce", wecomNonce)
	q.Set("echostr", wecomEchostr)

	rec := doJSON(t, h, http.MethodGet, "/v1/im/wecom?"+q.Encode(), "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("wecom GET no-token code = %d, want 403 (fail-closed)", rec.Code)
	}
}

func TestWecom_GET_StaleTimestamp(t *testing.T) {
	h := newServer(&fakeIngest{}, nil, wecomToken, "")

	q := url.Values{}
	q.Set("msg_signature", wecomSig)
	q.Set("timestamp", "1409659589") // 2014 年，远超 1 小时
	q.Set("nonce", wecomNonce)
	q.Set("echostr", wecomEchostr)

	rec := doJSON(t, h, http.MethodGet, "/v1/im/wecom?"+q.Encode(), "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("wecom GET stale code = %d, want 403", rec.Code)
	}
}

func TestWecom_GET_BadSignature(t *testing.T) {
	h := newServer(&fakeIngest{}, nil, wecomToken, "")

	ts := strconv.FormatInt(time.Now().Unix(), 10)
	q := url.Values{}
	q.Set("msg_signature", strings.Repeat("0", 40))
	q.Set("timestamp", ts)
	q.Set("nonce", wecomNonce)
	q.Set("echostr", wecomEchostr)

	rec := doJSON(t, h, http.MethodGet, "/v1/im/wecom?"+q.Encode(), "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("wecom GET code = %d, want 403", rec.Code)
	}
}

func TestDingtalk_OK(t *testing.T) {
	const secret = "SEC1234567890abcdef"
	ts := time.Now().UnixMilli()

	h := newServer(&fakeIngest{}, nil, "", secret)
	q := url.Values{}
	q.Set("timestamp", strconv.FormatInt(ts, 10))
	q.Set("sign", im.Sign(ts, secret))

	rec := doJSON(t, h, http.MethodPost, "/v1/im/dingtalk?"+q.Encode(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("dingtalk code = %d, want 200", rec.Code)
	}
}

func TestDingtalk_NoSecret_Forbidden(t *testing.T) {
	h := newServer(&fakeIngest{}, nil, "", "")
	q := url.Values{}
	q.Set("timestamp", strconv.FormatInt(time.Now().UnixMilli(), 10))
	q.Set("sign", "x")

	rec := doJSON(t, h, http.MethodPost, "/v1/im/dingtalk?"+q.Encode(), "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("dingtalk no-secret code = %d, want 403 (fail-closed)", rec.Code)
	}
}

func TestDingtalk_BadSignature(t *testing.T) {
	const secret = "SEC1234567890abcdef"

	h := newServer(&fakeIngest{}, nil, "", secret)
	q := url.Values{}
	q.Set("timestamp", strconv.FormatInt(time.Now().UnixMilli(), 10))
	q.Set("sign", "WRONG")

	rec := doJSON(t, h, http.MethodPost, "/v1/im/dingtalk?"+q.Encode(), "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("dingtalk code = %d, want 403", rec.Code)
	}
}

func TestQQ_OK(t *testing.T) {
	_, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("GenerateKey = %v", err)
	}
	seedB64 := base64.StdEncoding.EncodeToString(priv.Seed())
	msg := "hello qq bot"
	sigB64 := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(msg)))

	h := newServer(&fakeIngest{}, nil, "", "")
	body, _ := json.Marshal(map[string]string{
		"seed":      seedB64,
		"signature": sigB64,
		"message":   msg,
	})

	rec := doJSON(t, h, http.MethodPost, "/v1/im/qq", string(body))
	if rec.Code != http.StatusOK {
		t.Fatalf("qq code = %d, want 200", rec.Code)
	}
}

func TestQQ_BadSignature(t *testing.T) {
	_, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("GenerateKey = %v", err)
	}
	seedB64 := base64.StdEncoding.EncodeToString(priv.Seed())
	msg := "hello qq bot"
	sig := ed25519.Sign(priv, []byte(msg))
	sig[0] ^= 0xff // 篡改签名
	sigB64 := base64.StdEncoding.EncodeToString(sig)

	h := newServer(&fakeIngest{}, nil, "", "")
	body, _ := json.Marshal(map[string]string{
		"seed":      seedB64,
		"signature": sigB64,
		"message":   msg,
	})

	rec := doJSON(t, h, http.MethodPost, "/v1/im/qq", string(body))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("qq code = %d, want 403", rec.Code)
	}
}
