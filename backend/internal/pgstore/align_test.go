package pgstore

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"aiops/internal/align"
)

func TestAlignStoreCreateAndGetService(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()

	created := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	updated := created.Add(time.Hour)

	mock.ExpectExec(`INSERT INTO service (id, name, cluster, namespace, tenant, owner, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT (cluster, namespace, tenant, name) DO NOTHING`).
		WithArgs("svc-1", "order-svc", "prod", "default", "default", "team-a", created, updated).
		WillReturnResult(sqlmock.NewResult(1, 1))

	// CreateService 现在按自然键回读（含冲突路径），需 mock 该查询。
	mock.ExpectQuery(`SELECT id, name, cluster, namespace, tenant, owner, created_at, updated_at FROM service WHERE cluster = $1 AND namespace = $2 AND tenant = $3 AND name = $4`).
		WithArgs("prod", "default", "default", "order-svc").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "cluster", "namespace", "tenant", "owner", "created_at", "updated_at"}).
			AddRow("svc-1", "order-svc", "prod", "default", "default", "team-a", created, updated))

	store := NewAlignStore(db)
	got, err := store.CreateService(context.Background(), align.ServiceRecord{
		ID: "svc-1", Name: "order-svc", Cluster: "prod", Namespace: "default",
		Tenant: "default", Owner: "team-a", CreatedAt: created, UpdatedAt: updated,
	})
	if err != nil {
		t.Fatalf("CreateService() error = %v, want nil", err)
	}
	if got.ID != "svc-1" || got.Name != "order-svc" || got.Cluster != "prod" || got.Tenant != "default" || got.Owner != "team-a" {
		t.Fatalf("CreateService() mismatch: %+v", got)
	}
	if !got.CreatedAt.Equal(created) || !got.UpdatedAt.Equal(updated) {
		t.Fatalf("CreateService() time mismatch: %v %v", got.CreatedAt, got.UpdatedAt)
	}

	mock.ExpectQuery(`SELECT id, name, cluster, namespace, tenant, owner, created_at, updated_at FROM service WHERE id = $1`).
		WithArgs("svc-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "cluster", "namespace", "tenant", "owner", "created_at", "updated_at"}).
			AddRow("svc-1", "order-svc", "prod", "default", "default", "team-a", created, updated))

	got2, ok := store.GetService(context.Background(), "svc-1")
	if !ok {
		t.Fatal("GetService() ok = false, want true")
	}
	if got2.ID != "svc-1" || got2.Owner != "team-a" || !got2.CreatedAt.Equal(created) {
		t.Fatalf("GetService() mismatch: %+v", got2)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

// TestAlignStoreCreateServiceConflictReturnsExisting 覆盖 B1 修复：冲突时
// 按自然键回读既有记录（含真实 ID），不得返回新生成的幽灵 ID。
func TestAlignStoreCreateServiceConflictReturnsExisting(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()

	// 空 ID → CreateService 内 newID() 生成随机 ID，无法精确断言参数；
	// 用 sqlmock.AnyArg() 承接生成的 id，其余参数逐值断言。
	mock.ExpectExec(`INSERT INTO service (id, name, cluster, namespace, tenant, owner, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT (cluster, namespace, tenant, name) DO NOTHING`).
		WithArgs(sqlmock.AnyArg(), "order-svc", "prod", "default", "default", nil, sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 0)) // 冲突：0 行插入

	existingCreated := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	// 冲突后按自然键回读，返回既有记录的真实 ID（svc-existing）。
	mock.ExpectQuery(`SELECT id, name, cluster, namespace, tenant, owner, created_at, updated_at FROM service WHERE cluster = $1 AND namespace = $2 AND tenant = $3 AND name = $4`).
		WithArgs("prod", "default", "default", "order-svc").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "cluster", "namespace", "tenant", "owner", "created_at", "updated_at"}).
			AddRow("svc-existing", "order-svc", "prod", "default", "default", "team-a", existingCreated, existingCreated))

	store := NewAlignStore(db)
	got, err := store.CreateService(context.Background(), align.ServiceRecord{
		Name: "order-svc", Cluster: "prod", Namespace: "default", Tenant: "default",
	})
	if err != nil {
		t.Fatalf("CreateService() error = %v, want nil", err)
	}
	if got.ID != "svc-existing" {
		t.Fatalf("CreateService() conflict returned ID %q, want svc-existing (ghost-id bug)", got.ID)
	}
	if got.Owner != "team-a" {
		t.Fatalf("CreateService() conflict Owner = %q, want team-a", got.Owner)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestAlignStoreUpsertGetListAlias(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()

	meta := map[string]any{"app": "order-svc", "version": float64(2)}
	metaJSON, err := json.Marshal(meta)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}

	mock.ExpectExec(`INSERT INTO service_alias (id, service_id, source, external_id, external_meta) VALUES ($1, $2, $3, $4, $5) ON CONFLICT (source, external_id) DO UPDATE SET service_id = EXCLUDED.service_id, external_meta = EXCLUDED.external_meta`).
		WithArgs("alias-1", "svc-1", align.SourceK8sDeployment, "deploy/order-svc", metaJSON).
		WillReturnResult(sqlmock.NewResult(1, 1))

	store := NewAlignStore(db)
	got, err := store.UpsertAlias(context.Background(), align.ServiceAlias{
		ID: "alias-1", ServiceID: "svc-1", Source: align.SourceK8sDeployment,
		ExternalID: "deploy/order-svc", ExternalMeta: meta,
	})
	if err != nil {
		t.Fatalf("UpsertAlias() error = %v, want nil", err)
	}
	if got.ID != "alias-1" || got.ServiceID != "svc-1" || got.Source != align.SourceK8sDeployment {
		t.Fatalf("UpsertAlias() mismatch: %+v", got)
	}

	mock.ExpectQuery(`SELECT id, service_id, source, external_id, external_meta FROM service_alias WHERE source = $1 AND external_id = $2`).
		WithArgs(align.SourceK8sDeployment, "deploy/order-svc").
		WillReturnRows(sqlmock.NewRows([]string{"id", "service_id", "source", "external_id", "external_meta"}).
			AddRow("alias-1", "svc-1", align.SourceK8sDeployment, "deploy/order-svc", metaJSON))

	got2, ok := store.GetAlias(context.Background(), align.SourceK8sDeployment, "deploy/order-svc")
	if !ok {
		t.Fatal("GetAlias() ok = false, want true")
	}
	if got2.ID != "alias-1" || got2.ServiceID != "svc-1" {
		t.Fatalf("GetAlias() mismatch: %+v", got2)
	}
	if len(got2.ExternalMeta) != 2 || got2.ExternalMeta["app"] != "order-svc" || got2.ExternalMeta["version"] != float64(2) {
		t.Fatalf("GetAlias() meta roundtrip mismatch: %v", got2.ExternalMeta)
	}

	mock.ExpectQuery(`SELECT id, service_id, source, external_id, external_meta FROM service_alias ORDER BY source ASC, external_id ASC`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "service_id", "source", "external_id", "external_meta"}).
			AddRow("alias-1", "svc-1", align.SourceK8sDeployment, "deploy/order-svc", metaJSON))

	list := store.ListAliases(context.Background())
	if len(list) != 1 {
		t.Fatalf("ListAliases() len = %d, want 1", len(list))
	}
	if list[0].ID != "alias-1" {
		t.Fatalf("ListAliases()[0] = %+v", list[0])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestAlignStoreAlignmentLifecycle(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()

	validFrom := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	alignedAt := validFrom.Add(time.Minute)
	ev := map[string]any{"rule": "naming", "score": float64(0.9)}
	evJSON, err := json.Marshal(ev)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}

	mock.ExpectExec(`INSERT INTO service_align (id, service_id, source, external_id, confidence, match_rule, valid_from, valid_to, aligned_at, evidence) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`).
		WithArgs("align-1", "svc-1", align.SourceK8sDeployment, "deploy/order-svc", 0.9, align.RuleNaming, validFrom, nil, alignedAt, evJSON).
		WillReturnResult(sqlmock.NewResult(1, 1))

	store := NewAlignStore(db)
	got, err := store.AddAlignment(context.Background(), align.Alignment{
		ID: "align-1", ServiceID: "svc-1", Source: align.SourceK8sDeployment, ExternalID: "deploy/order-svc",
		Confidence: 0.9, MatchRule: align.RuleNaming, ValidFrom: validFrom, ValidTo: nil, AlignedAt: alignedAt, Evidence: ev,
	})
	if err != nil {
		t.Fatalf("AddAlignment() error = %v, want nil", err)
	}
	if got.ID != "align-1" {
		t.Fatalf("AddAlignment() ID = %q, want align-1", got.ID)
	}

	mock.ExpectQuery(`SELECT id, service_id, source, external_id, confidence, match_rule, valid_from, valid_to, aligned_at, evidence FROM service_align WHERE source = $1 AND external_id = $2 ORDER BY valid_from DESC LIMIT 1`).
		WithArgs(align.SourceK8sDeployment, "deploy/order-svc").
		WillReturnRows(sqlmock.NewRows([]string{"id", "service_id", "source", "external_id", "confidence", "match_rule", "valid_from", "valid_to", "aligned_at", "evidence"}).
			AddRow("align-1", "svc-1", align.SourceK8sDeployment, "deploy/order-svc", 0.9, align.RuleNaming, validFrom, nil, alignedAt, evJSON))

	latest, ok := store.LatestAlignment(context.Background(), align.SourceK8sDeployment, "deploy/order-svc")
	if !ok {
		t.Fatal("LatestAlignment() ok = false, want true")
	}
	if latest.ID != "align-1" || latest.Confidence != 0.9 || latest.MatchRule != align.RuleNaming {
		t.Fatalf("LatestAlignment() mismatch: %+v", latest)
	}
	if latest.ValidTo != nil {
		t.Fatalf("LatestAlignment() ValidTo = %v, want nil", latest.ValidTo)
	}
	if len(latest.Evidence) != 2 || latest.Evidence["score"] != float64(0.9) {
		t.Fatalf("LatestAlignment() evidence roundtrip mismatch: %v", latest.Evidence)
	}

	mock.ExpectQuery(`SELECT id, service_id, source, external_id, confidence, match_rule, valid_from, valid_to, aligned_at, evidence FROM service_align ORDER BY valid_from ASC`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "service_id", "source", "external_id", "confidence", "match_rule", "valid_from", "valid_to", "aligned_at", "evidence"}).
			AddRow("align-1", "svc-1", align.SourceK8sDeployment, "deploy/order-svc", 0.9, align.RuleNaming, validFrom, nil, alignedAt, evJSON))

	list := store.ListAlignments(context.Background())
	if len(list) != 1 || list[0].ID != "align-1" {
		t.Fatalf("ListAlignments() = %+v, want 1 align-1", list)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestAlignStoreCloseAlignment(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()

	at := time.Date(2026, 2, 2, 0, 0, 0, 0, time.UTC)
	mock.ExpectExec(`UPDATE service_align SET valid_to = $3 WHERE source = $1 AND external_id = $2 AND valid_to IS NULL`).
		WithArgs(align.SourceK8sDeployment, "deploy/order-svc", at).
		WillReturnResult(sqlmock.NewResult(0, 1))

	if err := NewAlignStore(db).CloseAlignment(context.Background(), align.SourceK8sDeployment, "deploy/order-svc", at); err != nil {
		t.Fatalf("CloseAlignment() error = %v, want nil", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestAlignStorePendingLifecycle(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()

	validFrom := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	alignedAt := validFrom

	mock.ExpectExec(`INSERT INTO service_align_pending (id, service_id, source, external_id, confidence, match_rule, valid_from, valid_to, aligned_at, evidence) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`).
		WithArgs("pending-1", "svc-1", align.SourceK8sService, "svc/order", 0.6, align.RuleHeuristic, validFrom, nil, alignedAt, []byte("null")).
		WillReturnResult(sqlmock.NewResult(1, 1))

	store := NewAlignStore(db)
	got, err := store.AddPending(context.Background(), align.Alignment{
		ID: "pending-1", ServiceID: "svc-1", Source: align.SourceK8sService, ExternalID: "svc/order",
		Confidence: 0.6, MatchRule: align.RuleHeuristic, ValidFrom: validFrom, ValidTo: nil, AlignedAt: alignedAt, Evidence: nil,
	})
	if err != nil {
		t.Fatalf("AddPending() error = %v, want nil", err)
	}
	if got.ID != "pending-1" {
		t.Fatalf("AddPending() ID = %q, want pending-1", got.ID)
	}

	mock.ExpectQuery(`SELECT id, service_id, source, external_id, confidence, match_rule, valid_from, valid_to, aligned_at, evidence FROM service_align_pending WHERE id = $1`).
		WithArgs("pending-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "service_id", "source", "external_id", "confidence", "match_rule", "valid_from", "valid_to", "aligned_at", "evidence"}).
			AddRow("pending-1", "svc-1", align.SourceK8sService, "svc/order", 0.6, align.RuleHeuristic, validFrom, nil, alignedAt, []byte("null")))

	got2, ok := store.GetPending(context.Background(), "pending-1")
	if !ok {
		t.Fatal("GetPending() ok = false, want true")
	}
	if got2.ID != "pending-1" || got2.Confidence != 0.6 {
		t.Fatalf("GetPending() mismatch: %+v", got2)
	}

	mock.ExpectQuery(`SELECT id, service_id, source, external_id, confidence, match_rule, valid_from, valid_to, aligned_at, evidence FROM service_align_pending ORDER BY id ASC`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "service_id", "source", "external_id", "confidence", "match_rule", "valid_from", "valid_to", "aligned_at", "evidence"}).
			AddRow("pending-1", "svc-1", align.SourceK8sService, "svc/order", 0.6, align.RuleHeuristic, validFrom, nil, alignedAt, []byte("null")))

	list := store.ListPending(context.Background())
	if len(list) != 1 || list[0].ID != "pending-1" {
		t.Fatalf("ListPending() = %+v, want 1 pending-1", list)
	}

	mock.ExpectExec(`DELETE FROM service_align_pending WHERE id = $1`).
		WithArgs("pending-1").
		WillReturnResult(sqlmock.NewResult(0, 1))

	if err := store.RemovePending(context.Background(), "pending-1"); err != nil {
		t.Fatalf("RemovePending() error = %v, want nil", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestAlignStoreObserved(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()

	mock.ExpectExec(`INSERT INTO service_observed (source, external_id) VALUES ($1, $2) ON CONFLICT (source, external_id) DO NOTHING`).
		WithArgs(align.SourceK8sDeployment, "deploy/order-svc").
		WillReturnResult(sqlmock.NewResult(1, 1))

	store := NewAlignStore(db)
	if err := store.MarkObserved(context.Background(), align.SourceK8sDeployment, "deploy/order-svc"); err != nil {
		t.Fatalf("MarkObserved() error = %v, want nil", err)
	}

	mock.ExpectQuery(`SELECT 1 FROM service_observed WHERE source = $1 AND external_id = $2`).
		WithArgs(align.SourceK8sDeployment, "deploy/order-svc").
		WillReturnRows(sqlmock.NewRows([]string{"?column?"}).AddRow(1))

	if !store.IsObserved(context.Background(), align.SourceK8sDeployment, "deploy/order-svc") {
		t.Fatal("IsObserved() = false, want true")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}
