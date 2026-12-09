package adminapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"aiops/internal/alert"
	"aiops/internal/align"
	"aiops/internal/audit"
	"aiops/internal/datasource"
	"aiops/internal/session"
)

// fakeSource 实现 datasource.Source，Ping 恒成功、Describe 返回注入值。
type fakeSource struct {
	name     string
	typ      datasource.Type
	describe map[string]any
}

func (f *fakeSource) Name() string                                     { return f.name }
func (f *fakeSource) Type() datasource.Type                            { return f.typ }
func (f *fakeSource) Ping(context.Context) error                       { return nil }
func (f *fakeSource) Describe(context.Context) (map[string]any, error) { return f.describe, nil }

// fakeAlign 实现 align.Service，返回注入值。
type fakeAlign struct {
	page       align.AlignmentPage
	listErr    error
	confirmed  align.Alignment
	confirmErr error
}

func (f *fakeAlign) UpsertAlias(context.Context, align.UpsertAliasReq) (align.ServiceAlias, error) {
	return align.ServiceAlias{}, nil
}
func (f *fakeAlign) ResolveService(context.Context, align.ResolveReq) (align.ServiceRef, error) {
	return align.ServiceRef{}, nil
}
func (f *fakeAlign) ListAlignment(context.Context, align.ListAlignmentReq) (align.AlignmentPage, error) {
	return f.page, f.listErr
}
func (f *fakeAlign) ConfirmAlignment(context.Context, align.ConfirmAlignmentReq) (align.Alignment, error) {
	return f.confirmed, f.confirmErr
}
func (f *fakeAlign) Reconcile(context.Context, align.ReconcileReq) (align.ReconcileReport, error) {
	return align.ReconcileReport{}, nil
}

type testEnv struct {
	srv     *Server
	mgr     *datasource.Manager
	audit   *audit.MemoryStore
	alert   *alert.MemoryStore
	session *session.MemoryStore
	align   *fakeAlign
}

func newEnv() *testEnv {
	mgr := datasource.NewManager()
	a := audit.NewMemoryStore()
	al := alert.NewMemoryStore()
	ss := session.NewMemoryStore()
	fa := &fakeAlign{}
	return &testEnv{
		srv:     New(mgr, a, fa, al, ss, nil),
		mgr:     mgr,
		audit:   a,
		alert:   al,
		session: ss,
		align:   fa,
	}
}

func doJSON(t *testing.T, h http.Handler, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var rdr *bytes.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("json.Marshal(body) error = %v", err)
		}
		rdr = bytes.NewReader(b)
	} else {
		rdr = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, rdr)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response body: %v (body=%q)", err, rec.Body.String())
	}
	return rec.Code, got
}

func TestDatasourcesGETEmpty(t *testing.T) {
	env := newEnv()
	code, body := doJSON(t, env.srv.Handler(), http.MethodGet, "/api/v1/datasources", nil)
	if code != http.StatusOK {
		t.Fatalf("code = %d, want 200 (body=%v)", code, body)
	}
	if body["ok"] != true {
		t.Fatalf("ok = %v, want true", body["ok"])
	}
	data, ok := body["data"].([]any)
	if !ok {
		t.Fatalf("data type = %T, want []any", body["data"])
	}
	if len(data) != 0 {
		t.Fatalf("len(data) = %d, want 0", len(data))
	}
}

func TestDatasourcesGETWithSources(t *testing.T) {
	env := newEnv()
	env.mgr.Add(&fakeSource{name: "mysql-a", typ: datasource.TypeMySQL, describe: map[string]any{"count": 3}})
	env.mgr.Add(&fakeSource{name: "redis-b", typ: datasource.TypeRedis, describe: map[string]any{"dbsize": 42}})

	code, body := doJSON(t, env.srv.Handler(), http.MethodGet, "/api/v1/datasources", nil)
	if code != http.StatusOK {
		t.Fatalf("code = %d, want 200 (body=%v)", code, body)
	}
	data, _ := body["data"].([]any)
	if len(data) != 2 {
		t.Fatalf("len(data) = %d, want 2", len(data))
	}
	first := data[0].(map[string]any)
	if first["name"] != "mysql-a" || first["type"] != "mysql" || first["healthy"] != true {
		t.Fatalf("first = %v", first)
	}
	if first["error"] != "" {
		t.Fatalf("first.error = %v, want empty", first["error"])
	}
	desc, _ := first["describe"].(map[string]any)
	if desc["count"] != float64(3) {
		t.Fatalf("first.describe.count = %v, want 3", desc["count"])
	}
	if data[1].(map[string]any)["name"] != "redis-b" {
		t.Fatalf("second = %v", data[1])
	}
}

func TestDatasourcesPOSTValidation(t *testing.T) {
	env := newEnv()

	t.Run("missing-dsn", func(t *testing.T) {
		code, body := doJSON(t, env.srv.Handler(), http.MethodPost, "/api/v1/datasources",
			map[string]any{"name": "m1", "type": "mysql"})
		if code != http.StatusBadRequest {
			t.Fatalf("code = %d, want 400 (body=%v)", code, body)
		}
		if body["ok"] != false {
			t.Fatalf("ok = %v, want false", body["ok"])
		}
		if body["error"] == nil || body["error"] == "" {
			t.Fatalf("error = %v, want non-empty", body["error"])
		}
	})

	t.Run("missing-name", func(t *testing.T) {
		code, body := doJSON(t, env.srv.Handler(), http.MethodPost, "/api/v1/datasources",
			map[string]any{"type": "mysql", "dsn": "u:p@tcp(h)/d"})
		if code != http.StatusBadRequest {
			t.Fatalf("code = %d, want 400 (body=%v)", code, body)
		}
		if body["ok"] != false {
			t.Fatalf("ok = %v, want false", body["ok"])
		}
	})

	t.Run("invalid-json", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/datasources", bytes.NewReader([]byte("not-json")))
		rec := httptest.NewRecorder()
		env.srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("code = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}

func TestDatasourcesDELETE(t *testing.T) {
	env := newEnv()
	env.mgr.Add(&fakeSource{name: "a", typ: datasource.TypeMySQL})

	code, body := doJSON(t, env.srv.Handler(), http.MethodDelete, "/api/v1/datasources/a", nil)
	if code != http.StatusOK {
		t.Fatalf("code = %d, want 200 (body=%v)", code, body)
	}
	if body["ok"] != true {
		t.Fatalf("ok = %v, want true", body["ok"])
	}

	// 已删除：列表为空。
	_, list := doJSON(t, env.srv.Handler(), http.MethodGet, "/api/v1/datasources", nil)
	if got := list["data"].([]any); len(got) != 0 {
		t.Fatalf("after delete len(data) = %d, want 0", len(got))
	}

	// 删除不存在的源：404。
	code, body = doJSON(t, env.srv.Handler(), http.MethodDelete, "/api/v1/datasources/missing", nil)
	if code != http.StatusNotFound {
		t.Fatalf("code = %d, want 404 (body=%v)", code, body)
	}
	if body["ok"] != false {
		t.Fatalf("ok = %v, want false", body["ok"])
	}
}

func TestBuildSourceValidation(t *testing.T) {
	cases := []struct {
		name string
		cfg  datasource.Config
	}{
		{"mysql-empty-dsn", datasource.Config{Type: datasource.TypeMySQL}},
		{"postgres-empty-dsn", datasource.Config{Type: datasource.TypePostgres}},
		{"redis-empty-addr", datasource.Config{Type: datasource.TypeRedis}},
		{"k8s-empty-kubeconfig", datasource.Config{Type: datasource.TypeK8s}},
		{"unknown-type", datasource.Config{Type: datasource.Type("nosuch")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := datasource.BuildSource(tc.cfg); err == nil {
				t.Fatalf("BuildSource(%+v) error = nil, want non-nil", tc.cfg)
			}
		})
	}
}

// TestConfigJSONKubeconfigPath 回归 B1：前端提交 camelCase "kubeconfigPath"，
// 后端 Config 必须能正确反序列化到 KubeconfigPath（否则 k8s 录入 100% 失败）。
func TestConfigJSONKubeconfigPath(t *testing.T) {
	body := `{"name":"k8s-dev","type":"k8s","kubeconfigPath":"config/kubeconfig.yaml","namespace":"ela"}`
	var cfg datasource.Config
	if err := json.Unmarshal([]byte(body), &cfg); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}
	if cfg.KubeconfigPath != "config/kubeconfig.yaml" {
		t.Fatalf("KubeconfigPath = %q, want %q (B1: camelCase 字段名未映射)", cfg.KubeconfigPath, "config/kubeconfig.yaml")
	}
	if cfg.Namespace != "ela" {
		t.Fatalf("Namespace = %q, want %q", cfg.Namespace, "ela")
	}
}

func TestAuditGET(t *testing.T) {
	env := newEnv()
	when := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := env.audit.Append(context.Background(), audit.AuditEvent{
		Who: "u1", When: when, What: "query", Target: "svc-a", Source: "api",
		Result: "allowed", ExposedTo: []string{"g1", "g2"},
	}); err != nil {
		t.Fatalf("Append() error = %v", err)
	}

	code, body := doJSON(t, env.srv.Handler(), http.MethodGet, "/api/v1/audit", nil)
	if code != http.StatusOK {
		t.Fatalf("code = %d, want 200 (body=%v)", code, body)
	}
	data, _ := body["data"].([]any)
	if len(data) != 1 {
		t.Fatalf("len(data) = %d, want 1", len(data))
	}
	ev := data[0].(map[string]any)
	if ev["who"] != "u1" || ev["what"] != "query" || ev["target"] != "svc-a" ||
		ev["source"] != "api" || ev["result"] != "allowed" {
		t.Fatalf("event = %v", ev)
	}
	if ev["when"] != "2026-01-01T00:00:00Z" {
		t.Fatalf("when = %v, want RFC3339", ev["when"])
	}
	exposed, _ := ev["exposed_to"].([]any)
	if len(exposed) != 2 || exposed[0] != "g1" || exposed[1] != "g2" {
		t.Fatalf("exposed_to = %v", ev["exposed_to"])
	}
}

func TestAlignmentsGET(t *testing.T) {
	env := newEnv()
	env.align.page = align.AlignmentPage{
		Items: []align.Alignment{{ID: "a1", ServiceID: "svc-1", Confidence: 0.9}},
		Total: 1,
	}

	code, body := doJSON(t, env.srv.Handler(), http.MethodGet, "/api/v1/alignments?status=pending", nil)
	if code != http.StatusOK {
		t.Fatalf("code = %d, want 200 (body=%v)", code, body)
	}
	data, _ := body["data"].(map[string]any)
	if data["total"] != float64(1) {
		t.Fatalf("total = %v, want 1", data["total"])
	}
	items, _ := data["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("len(items) = %d, want 1", len(items))
	}
	if items[0].(map[string]any)["id"] != "a1" {
		t.Fatalf("items[0] = %v", items[0])
	}
}

func TestConfirmAlignment(t *testing.T) {
	env := newEnv()
	env.align.confirmed = align.Alignment{ID: "a1", ServiceID: "svc-1", Confidence: 0.95, MatchRule: align.RuleExplicit}

	code, body := doJSON(t, env.srv.Handler(), http.MethodPost, "/api/v1/alignments/confirm",
		map[string]any{"alignment_id": "a1", "confirmed_by": "admin"})
	if code != http.StatusOK {
		t.Fatalf("code = %d, want 200 (body=%v)", code, body)
	}
	data, _ := body["data"].(map[string]any)
	if data["id"] != "a1" || data["service_id"] != "svc-1" || data["confidence"] != 0.95 {
		t.Fatalf("data = %v", data)
	}

	// 缺 alignment_id：400。
	code, body = doJSON(t, env.srv.Handler(), http.MethodPost, "/api/v1/alignments/confirm",
		map[string]any{"confirmed_by": "admin"})
	if code != http.StatusBadRequest {
		t.Fatalf("code = %d, want 400 (body=%v)", code, body)
	}
}

func TestEnrichmentsGET(t *testing.T) {
	env := newEnv()
	created := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	if err := env.alert.PutEnrichment(context.Background(), alert.Enrichment{
		ID: "e1", SourceFingerprint: "fp-1",
		Conclusion:    map[string]any{"root_cause": "cpu-saturation"},
		Provenance:    map[string]any{"promql": "rate(cpu[5m])"},
		DegradedLevel: alert.DegradedNormal,
		CreatedAt:     created,
	}); err != nil {
		t.Fatalf("PutEnrichment() error = %v", err)
	}

	code, body := doJSON(t, env.srv.Handler(), http.MethodGet, "/api/v1/enrichments", nil)
	if code != http.StatusOK {
		t.Fatalf("code = %d, want 200 (body=%v)", code, body)
	}
	data, _ := body["data"].([]any)
	if len(data) != 1 {
		t.Fatalf("len(data) = %d, want 1", len(data))
	}
	e := data[0].(map[string]any)
	if e["id"] != "e1" || e["source_fingerprint"] != "fp-1" || e["degraded_level"] != "normal" {
		t.Fatalf("enrichment = %v", e)
	}
	conclusion, _ := e["conclusion"].(map[string]any)
	if conclusion["root_cause"] != "cpu-saturation" {
		t.Fatalf("conclusion = %v", e["conclusion"])
	}
	provenance, _ := e["provenance"].(map[string]any)
	if provenance["promql"] != "rate(cpu[5m])" {
		t.Fatalf("provenance = %v", e["provenance"])
	}
	if e["created_at"] != "2026-02-01T00:00:00Z" {
		t.Fatalf("created_at = %v", e["created_at"])
	}
}

func TestFeedbackPOST(t *testing.T) {
	env := newEnv()
	code, body := doJSON(t, env.srv.Handler(), http.MethodPost, "/api/v1/enrichments/feedback",
		map[string]any{"source_fingerprint": "fp-1", "useful": true})
	if code != http.StatusOK {
		t.Fatalf("code = %d, want 200 (body=%v)", code, body)
	}
	if body["ok"] != true {
		t.Fatalf("ok = %v, want true", body["ok"])
	}

	fb := env.alert.ListFeedback(context.Background())
	if len(fb) != 1 || fb[0].SourceFingerprint != "fp-1" || !fb[0].Useful {
		t.Fatalf("ListFeedback() = %+v, want 1 fp-1 true", fb)
	}

	// 缺 source_fingerprint：400。
	code, body = doJSON(t, env.srv.Handler(), http.MethodPost, "/api/v1/enrichments/feedback",
		map[string]any{"useful": true})
	if code != http.StatusBadRequest {
		t.Fatalf("code = %d, want 400 (body=%v)", code, body)
	}
}

func TestSessionsGET(t *testing.T) {
	env := newEnv()
	ctx := context.Background()
	_ = env.session.SaveSession(ctx, session.Session{ID: "s2", Channel: session.ChannelWecomDM})
	_ = env.session.SaveSession(ctx, session.Session{ID: "s1", Channel: session.ChannelQQ})

	code, body := doJSON(t, env.srv.Handler(), http.MethodGet, "/api/v1/sessions", nil)
	if code != http.StatusOK {
		t.Fatalf("code = %d, want 200 (body=%v)", code, body)
	}
	data, _ := body["data"].([]any)
	if len(data) != 2 {
		t.Fatalf("len(data) = %d, want 2", len(data))
	}
	// 按 ID 升序。
	if data[0].(map[string]any)["id"] != "s1" || data[1].(map[string]any)["id"] != "s2" {
		t.Fatalf("data order = %v, want [s1 s2]", data)
	}
	if data[0].(map[string]any)["channel"] != session.ChannelQQ {
		t.Fatalf("data[0] = %v", data[0])
	}
}

func TestTasksGET(t *testing.T) {
	env := newEnv()
	ctx := context.Background()
	_ = env.session.SaveTask(ctx, session.Task{ID: "t1", SessionID: "s1", Intent: session.IntentQueryMetric, Status: session.TaskDone})

	code, body := doJSON(t, env.srv.Handler(), http.MethodGet, "/api/v1/tasks", nil)
	if code != http.StatusOK {
		t.Fatalf("code = %d, want 200 (body=%v)", code, body)
	}
	data, _ := body["data"].([]any)
	if len(data) != 1 {
		t.Fatalf("len(data) = %d, want 1", len(data))
	}
	task := data[0].(map[string]any)
	if task["id"] != "t1" || task["session_id"] != "s1" || task["intent"] != "query_metric" {
		t.Fatalf("task = %v", task)
	}
}

func TestCORSPreflight(t *testing.T) {
	env := newEnv()
	req := httptest.NewRequest(http.MethodOptions, "/api/v1/datasources", nil)
	rec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("OPTIONS code = %d, want 204", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("Access-Control-Allow-Origin = %q, want *", got)
	}
	if got := rec.Header().Get("Access-Control-Allow-Methods"); got != "GET,POST,DELETE,OPTIONS" {
		t.Fatalf("Access-Control-Allow-Methods = %q", got)
	}

	// 普通 GET 也携带 CORS 头。
	req = httptest.NewRequest(http.MethodGet, "/api/v1/datasources", nil)
	rec = httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(rec, req)
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("GET Access-Control-Allow-Origin = %q, want *", got)
	}
}
