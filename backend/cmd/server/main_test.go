package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"

	healthv1 "aiops/api/proto/health"

	"aiops/internal/config"
)

// TestAssembleSmokeHTTP 进程级 smoke：装配后 HTTP /healthz 命中 200。
func TestAssembleSmokeHTTP(t *testing.T) {
	svc := assemble(config.Default())
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	svc.HTTP.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("healthz status = %d, want 200", rec.Code)
	}
}

// TestAssembleSmokeGRPC 进程级 smoke：装配后 gRPC 经 bufconn 命中
// HealthService.GetPlatformState，返回 normal。
func TestAssembleSmokeGRPC(t *testing.T) {
	svc := assemble(config.Default())
	gs := grpc.NewServer()
	svc.GRPC.Register(gs)

	lis := bufconn.Listen(1024 * 1024)
	go func() {
		_ = gs.Serve(lis)
	}()
	defer gs.Stop()

	conn, err := grpc.DialContext(context.Background(), "bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return lis.Dial()
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("dial bufconn: %v", err)
	}
	defer conn.Close()

	client := healthv1.NewHealthServiceClient(conn)
	st, err := client.GetPlatformState(context.Background(), &healthv1.GetStateReq{})
	if err != nil {
		t.Fatalf("GetPlatformState: %v", err)
	}
	if st.DegradedLevel != "normal" {
		t.Fatalf("degraded_level = %q, want normal", st.DegradedLevel)
	}
}
