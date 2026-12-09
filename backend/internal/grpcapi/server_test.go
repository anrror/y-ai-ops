package grpcapi

import (
	"context"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	alertv1 "aiops/api/proto/alert"
	alignv1 "aiops/api/proto/align"
	authv1 "aiops/api/proto/auth"
	collectorv1 "aiops/api/proto/collector"
	healthv1 "aiops/api/proto/health"
	sessionv1 "aiops/api/proto/session"

	"aiops/internal/alert"
	"aiops/internal/align"
	"aiops/internal/auth"
	"aiops/internal/collector"
	"aiops/internal/health"
	"aiops/internal/session"
)

// dialBufconn 在内存 bufconn 上启动一个 gRPC server 并返回客户端连接与清理函数。
func dialBufconn(t *testing.T, srv *Server) (*grpc.ClientConn, func()) {
	t.Helper()
	lis := bufconn.Listen(1024 * 1024)
	gs := grpc.NewServer()
	srv.Register(gs)
	go func() { _ = gs.Serve(lis) }()

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) {
			return lis.Dial()
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("grpc.NewClient: %v", err)
	}
	return conn, func() {
		_ = conn.Close()
		gs.Stop()
	}
}

func TestAlignResolveService(t *testing.T) {
	alignSvc := align.New(align.NewMemoryStore())
	if _, err := alignSvc.UpsertAlias(context.Background(), align.UpsertAliasReq{
		ServiceID:  "svc-x",
		Source:     align.SourceK8sDeployment,
		ExternalID: "deploy-1",
		ExternalMeta: map[string]any{
			"name":      "orders",
			"namespace": "ns1",
			"cluster":   "c1",
			"tenant":    "default",
		},
	}); err != nil {
		t.Fatalf("seed alias: %v", err)
	}

	conn, cleanup := dialBufconn(t, New(alignSvc, nil, nil, nil, nil, nil, nil))
	defer cleanup()

	client := alignv1.NewAlignServiceClient(conn)
	ref, err := client.ResolveService(context.Background(), &alignv1.ResolveReq{
		Source:     align.SourceK8sDeployment,
		ExternalId: "deploy-1",
	})
	if err != nil {
		t.Fatalf("ResolveService: %v", err)
	}
	if ref.GetServiceId() == "" {
		t.Fatal("expected non-empty service_id")
	}
	if ref.GetName() != "orders" {
		t.Fatalf("name = %q, want orders", ref.GetName())
	}
	if ref.GetNamespace() != "ns1" {
		t.Fatalf("namespace = %q, want ns1", ref.GetNamespace())
	}
	if ref.GetConfidence() != 1.0 {
		t.Fatalf("confidence = %v, want 1.0", ref.GetConfidence())
	}
}

func TestAlertIngestAlert(t *testing.T) {
	alertSvc := alert.New(alert.NewMemoryStore(), nil, nil, nil, nil, nil, nil)
	conn, cleanup := dialBufconn(t, New(nil, alertSvc, nil, nil, nil, nil, nil))
	defer cleanup()

	client := alertv1.NewIngestServiceClient(conn)
	ack, err := client.IngestAlert(context.Background(), &alertv1.AlertmanagerWebhook{
		SourceFingerprint: "fp-1",
		SourceSystem:      "alertmanager",
		Status:            "firing",
		Severity:          "warning",
		Labels:            `{"service":"orders"}`,
	})
	if err != nil {
		t.Fatalf("IngestAlert: %v", err)
	}
	if !ack.GetOk() {
		t.Fatal("expected ack.ok = true")
	}
}

func TestAlertEnrichNotFound(t *testing.T) {
	alertSvc := alert.New(alert.NewMemoryStore(), nil, nil, nil, nil, nil, nil)
	conn, cleanup := dialBufconn(t, New(nil, alertSvc, nil, nil, nil, nil, nil))
	defer cleanup()

	client := alertv1.NewEnrichmentServiceClient(conn)
	_, err := client.Enrich(context.Background(), &alertv1.EnrichReq{SourceFingerprint: "no-such-fp"})
	if err == nil {
		t.Fatal("expected error for unknown fingerprint")
	}
	if got := status.Code(err); got != codes.NotFound {
		t.Fatalf("code = %v, want NotFound (err=%v)", got, err)
	}
}

func TestAuthAuthorize(t *testing.T) {
	store := auth.NewMemoryStore()
	ctx := context.Background()
	_ = store.UpsertIdentity(ctx, auth.Identity{ID: "id-1", EnterpriseID: "emp-1"})
	_ = store.BindIM(ctx, auth.Binding{IMPlatform: "wecom", IMUserID: "user-1", IdentityID: "id-1"})
	_ = store.AssignRole(ctx, auth.Role{IdentityID: "id-1", Role: auth.RoleDataAnalyst})
	_ = store.GrantACL(ctx, auth.ACL{Role: auth.RoleDataAnalyst, ScopeType: auth.ScopeNamespace, ScopeRef: "ns1"})

	conn, cleanup := dialBufconn(t, New(nil, nil, auth.New(store), nil, nil, nil, nil))
	defer cleanup()

	client := authv1.NewAuthServiceClient(conn)
	authz, err := client.Authorize(ctx, &authv1.AuthorizeReq{ImPlatform: "wecom", ImUserid: "user-1"})
	if err != nil {
		t.Fatalf("Authorize: %v", err)
	}
	if authz.GetRole() != auth.RoleDataAnalyst {
		t.Fatalf("role = %q, want %q", authz.GetRole(), auth.RoleDataAnalyst)
	}
	if authz.GetTenant() != "default" {
		t.Fatalf("tenant = %q, want default", authz.GetTenant())
	}
}

func TestCollectorIngest(t *testing.T) {
	collectorSvc := collector.New(nil, collector.NewMemoryStore())
	conn, cleanup := dialBufconn(t, New(nil, nil, nil, collectorSvc, nil, nil, nil))
	defer cleanup()

	client := collectorv1.NewCollectorServiceClient(conn)
	now := time.Now().Format(time.RFC3339Nano)
	ack, err := client.Ingest(context.Background(), &collectorv1.NormalizedRecord{
		SourceType:  collector.SourceK8sDeployment,
		AssetId:     "deploy-1",
		Schema:      `{"kind":"Deployment"}`,
		Data:        `{"replicas":3}`,
		SourceTime:  now,
		CollectedAt: now,
	})
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}
	if !ack.GetOk() {
		t.Fatal("expected ack.ok = true")
	}
}

func TestSessionOpenAndSubmitTask(t *testing.T) {
	sessionSvc := session.New(session.NewMemoryStore())
	conn, cleanup := dialBufconn(t, New(nil, nil, nil, nil, sessionSvc, nil, nil))
	defer cleanup()

	sessClient := sessionv1.NewSessionServiceClient(conn)
	sess, err := sessClient.OpenSession(context.Background(), &sessionv1.OpenReq{
		Channel:    session.ChannelWecomDM,
		ChannelRef: "user-1",
		IdentityId: "id-1",
	})
	if err != nil {
		t.Fatalf("OpenSession: %v", err)
	}
	if sess.GetId() == "" {
		t.Fatal("expected non-empty session id")
	}

	taskClient := sessionv1.NewTaskServiceClient(conn)
	task, err := taskClient.SubmitTask(context.Background(), &sessionv1.SubmitReq{
		SessionId: sess.GetId(),
		Intent:    session.IntentQueryMetric,
		Input:     `{"q":"cpu usage"}`,
	})
	if err != nil {
		t.Fatalf("SubmitTask: %v", err)
	}
	if task.GetId() == "" {
		t.Fatal("expected non-empty task id")
	}
	if task.GetStatus() != session.TaskPending {
		t.Fatalf("task status = %q, want %q", task.GetStatus(), session.TaskPending)
	}
}

func TestHealthReportAndGetPlatformState(t *testing.T) {
	healthSvc := health.NewWithThreshold(1)
	conn, cleanup := dialBufconn(t, New(nil, nil, nil, nil, nil, healthSvc, healthSvc))
	defer cleanup()

	client := healthv1.NewHealthServiceClient(conn)
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		ack, err := client.ReportHealth(ctx, &healthv1.HealthReq{
			Dependency:  "vault",
			HealthState: health.StateDown,
		})
		if err != nil {
			t.Fatalf("ReportHealth: %v", err)
		}
		if !ack.GetOk() {
			t.Fatal("expected ack.ok = true")
		}
	}

	state, err := client.GetPlatformState(ctx, &healthv1.GetStateReq{})
	if err != nil {
		t.Fatalf("GetPlatformState: %v", err)
	}
	if state.GetDegradedLevel() != health.DegradedSevere {
		t.Fatalf("degraded_level = %q, want %q", state.GetDegradedLevel(), health.DegradedSevere)
	}
}
