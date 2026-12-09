package orchestrator

import (
	"context"
	"errors"
	"testing"

	"aiops/internal/align"
	"aiops/internal/connector"
)

// fakeConnector 实现 connector.Connector，供测试注入资产清单或错误。
type fakeConnector struct {
	assets      []connector.Asset
	discoverErr error
}

func (f *fakeConnector) Discover(ctx context.Context) ([]connector.Asset, error) {
	if f.discoverErr != nil {
		return nil, f.discoverErr
	}
	return f.assets, nil
}

func (f *fakeConnector) Fetch(ctx context.Context, assetID string) (connector.Record, error) {
	return connector.Record{}, nil
}

func TestReconcileTwoAssetsCreatesAlignments(t *testing.T) {
	store := align.NewMemoryStore()
	svc := align.New(store)
	o := New(svc)
	ctx := context.Background()

	conn := &fakeConnector{assets: []connector.Asset{
		{
			ID:   "deploy/order-svc",
			Type: connector.SourceK8sDeployment,
			Name: "order-service",
			Meta: map[string]any{"cluster": "prod", "namespace": "ns-1", "tenant": "default"},
		},
		{
			ID:   "deploy/payment-svc",
			Type: connector.SourceK8sDeployment,
			Name: "payment-service",
			Meta: map[string]any{"cluster": "prod", "namespace": "ns-1", "tenant": "default"},
		},
	}}

	res, err := o.Reconcile(ctx, align.SourceK8sDeployment, conn)
	if err != nil {
		t.Fatalf("Reconcile returned error: %v", err)
	}
	if res.Created != 2 || res.Errors != 0 {
		t.Fatalf("Created/Errors = %d/%d, want 2/0", res.Created, res.Errors)
	}
	if len(res.FailedAssets) != 0 {
		t.Fatalf("FailedAssets = %v, want empty", res.FailedAssets)
	}

	for _, id := range []string{"deploy/order-svc", "deploy/payment-svc"} {
		ref, err := svc.ResolveService(ctx, align.ResolveReq{
			Source:     align.SourceK8sDeployment,
			ExternalID: id,
			Tenant:     "default",
			Namespace:  "ns-1",
		})
		if err != nil {
			t.Fatalf("ResolveService(%q) returned error: %v", id, err)
		}
		if ref.Namespace != "ns-1" || ref.Tenant != "default" {
			t.Fatalf("ResolveService(%q) namespace/tenant = %q/%q, want ns-1/default", id, ref.Namespace, ref.Tenant)
		}
		if ref.Cluster != "prod" {
			t.Fatalf("ResolveService(%q) cluster = %q, want prod", id, ref.Cluster)
		}
	}
}

func TestReconcileEmptyAssets(t *testing.T) {
	o := New(align.New(align.NewMemoryStore()))
	res, err := o.Reconcile(context.Background(), align.SourceK8sDeployment, &fakeConnector{})
	if err != nil {
		t.Fatalf("Reconcile returned error: %v", err)
	}
	if res.Created != 0 || res.Errors != 0 {
		t.Fatalf("Created/Errors = %d/%d, want 0/0", res.Created, res.Errors)
	}
	if len(res.FailedAssets) != 0 {
		t.Fatalf("FailedAssets = %v, want empty", res.FailedAssets)
	}
}

func TestReconcileDiscoverError(t *testing.T) {
	o := New(align.New(align.NewMemoryStore()))
	wantErr := errors.New("discover boom")
	_, err := o.Reconcile(context.Background(), align.SourceK8sDeployment, &fakeConnector{discoverErr: wantErr})
	if !errors.Is(err, wantErr) {
		t.Fatalf("Reconcile error = %v, want wrapped %v", err, wantErr)
	}
}

func TestReconcileDifferentNamespaces(t *testing.T) {
	store := align.NewMemoryStore()
	svc := align.New(store)
	o := New(svc)
	ctx := context.Background()

	// 同名 service 落在不同 namespace（tenant 缺省 → default），必须建出不同 service。
	conn := &fakeConnector{assets: []connector.Asset{
		{
			ID:   "deploy/order-a",
			Type: connector.SourceK8sDeployment,
			Name: "order-service",
			Meta: map[string]any{"cluster": "prod", "namespace": "ns-1"},
		},
		{
			ID:   "deploy/order-b",
			Type: connector.SourceK8sDeployment,
			Name: "order-service",
			Meta: map[string]any{"cluster": "prod", "namespace": "ns-2"},
		},
	}}

	res, err := o.Reconcile(ctx, align.SourceK8sDeployment, conn)
	if err != nil {
		t.Fatalf("Reconcile returned error: %v", err)
	}
	if res.Created != 2 {
		t.Fatalf("Created = %d, want 2", res.Created)
	}

	refA, err := svc.ResolveService(ctx, align.ResolveReq{
		Source: align.SourceK8sDeployment, ExternalID: "deploy/order-a", Namespace: "ns-1",
	})
	if err != nil {
		t.Fatalf("ResolveService(order-a/ns-1) error = %v", err)
	}
	if refA.Namespace != "ns-1" {
		t.Fatalf("refA.Namespace = %q, want ns-1", refA.Namespace)
	}

	refB, err := svc.ResolveService(ctx, align.ResolveReq{
		Source: align.SourceK8sDeployment, ExternalID: "deploy/order-b", Namespace: "ns-2",
	})
	if err != nil {
		t.Fatalf("ResolveService(order-b/ns-2) error = %v", err)
	}
	if refB.Namespace != "ns-2" {
		t.Fatalf("refB.Namespace = %q, want ns-2", refB.Namespace)
	}

	if refA.ServiceID == refB.ServiceID {
		t.Fatalf("same-name services in different namespaces must get distinct IDs, got %q == %q", refA.ServiceID, refB.ServiceID)
	}

	// 跨 namespace 查询同 external_id → ErrAliasNotFound（namespace 过滤生效）。
	if _, err := svc.ResolveService(ctx, align.ResolveReq{
		Source: align.SourceK8sDeployment, ExternalID: "deploy/order-a", Namespace: "ns-2",
	}); !errors.Is(err, align.ErrAliasNotFound) {
		t.Fatalf("cross-namespace ResolveService error = %v, want ErrAliasNotFound", err)
	}
}

func TestMapSource(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{connector.SourceK8sDeployment, align.SourceK8sDeployment},
		{connector.SourceConfigMap, align.SourceConfigMap},
		{connector.SourceNacosConfig, align.SourceNacos},
		{connector.SourceConsulKV, align.SourceConsul},
		{connector.SourceGitRepo, align.SourceGitRepo},
	}
	for _, c := range cases {
		if got := MapSource(c.in); got != c.want {
			t.Errorf("MapSource(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
