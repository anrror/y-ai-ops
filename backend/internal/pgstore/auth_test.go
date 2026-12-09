package pgstore

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"

	"aiops/internal/auth"
)

func TestAuthStoreIdentity(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()

	mock.ExpectExec(`INSERT INTO identity (id, enterprise_id) VALUES ($1, $2) ON CONFLICT (id) DO UPDATE SET enterprise_id = EXCLUDED.enterprise_id`).
		WithArgs("id-1", "emp-1").
		WillReturnResult(sqlmock.NewResult(1, 1))

	store := NewAuthStore(NewDB(db), "tenant-x")
	if err := store.UpsertIdentity(context.Background(), auth.Identity{ID: "id-1", EnterpriseID: "emp-1"}); err != nil {
		t.Fatalf("UpsertIdentity() error = %v, want nil", err)
	}

	mock.ExpectQuery(`SELECT id, enterprise_id FROM identity WHERE id = $1`).
		WithArgs("id-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "enterprise_id"}).AddRow("id-1", "emp-1"))

	got, ok := store.IdentityByID(context.Background(), "id-1")
	if !ok {
		t.Fatal("IdentityByID() ok = false, want true")
	}
	if got.ID != "id-1" || got.EnterpriseID != "emp-1" {
		t.Fatalf("IdentityByID() = %+v, want id-1/emp-1", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestAuthStoreBindAndLookupIM(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()

	mock.ExpectExec(`INSERT INTO im_binding (id, im_platform, im_userid, identity_id) VALUES ($1, $2, $3, $4) ON CONFLICT (im_platform, im_userid) DO UPDATE SET identity_id = EXCLUDED.identity_id`).
		WithArgs(sqlmock.AnyArg(), "wecom", "u1", "id-1").
		WillReturnResult(sqlmock.NewResult(1, 1))

	store := NewAuthStore(NewDB(db), "tenant-x")
	if err := store.BindIM(context.Background(), auth.Binding{IMPlatform: "wecom", IMUserID: "u1", IdentityID: "id-1"}); err != nil {
		t.Fatalf("BindIM() error = %v, want nil", err)
	}

	mock.ExpectQuery(`SELECT i.id, i.enterprise_id FROM identity i INNER JOIN im_binding b ON b.identity_id = i.id WHERE b.im_platform = $1 AND b.im_userid = $2`).
		WithArgs("wecom", "u1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "enterprise_id"}).AddRow("id-1", "emp-1"))

	got, ok := store.IdentityByIM(context.Background(), "wecom", "u1")
	if !ok {
		t.Fatal("IdentityByIM() ok = false, want true")
	}
	if got.ID != "id-1" || got.EnterpriseID != "emp-1" {
		t.Fatalf("IdentityByIM() = %+v, want id-1/emp-1", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestAuthStoreRole(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()

	mock.ExpectExec(`DELETE FROM role_binding WHERE identity_id = $1`).
		WithArgs("id-1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO role_binding (id, identity_id, role) VALUES ($1, $2, $3)`).
		WithArgs(sqlmock.AnyArg(), "id-1", auth.RoleAdmin).
		WillReturnResult(sqlmock.NewResult(1, 1))

	store := NewAuthStore(NewDB(db), "tenant-x")
	if err := store.AssignRole(context.Background(), auth.Role{IdentityID: "id-1", Role: auth.RoleAdmin}); err != nil {
		t.Fatalf("AssignRole() error = %v, want nil", err)
	}

	mock.ExpectQuery(`SELECT role FROM role_binding WHERE identity_id = $1`).
		WithArgs("id-1").
		WillReturnRows(sqlmock.NewRows([]string{"role"}).AddRow(auth.RoleAdmin))

	got, ok := store.RoleByIdentity(context.Background(), "id-1")
	if !ok {
		t.Fatal("RoleByIdentity() ok = false, want true")
	}
	if got != auth.RoleAdmin {
		t.Fatalf("RoleByIdentity() = %q, want %q", got, auth.RoleAdmin)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestAuthStoreACL(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()

	mock.ExpectExec(`INSERT INTO data_catalog_acl (id, role, scope_type, scope_ref) VALUES ($1, $2, $3, $4) ON CONFLICT (role, scope_type, scope_ref) DO NOTHING`).
		WithArgs(sqlmock.AnyArg(), auth.RoleDataAnalyst, auth.ScopeNamespace, "ns-a").
		WillReturnResult(sqlmock.NewResult(1, 1))

	store := NewAuthStore(NewDB(db), "tenant-x")
	if err := store.GrantACL(context.Background(), auth.ACL{Role: auth.RoleDataAnalyst, ScopeType: auth.ScopeNamespace, ScopeRef: "ns-a"}); err != nil {
		t.Fatalf("GrantACL() error = %v, want nil", err)
	}

	mock.ExpectQuery(`SELECT role, scope_type, scope_ref FROM data_catalog_acl WHERE role = $1 ORDER BY scope_type ASC, scope_ref ASC`).
		WithArgs(auth.RoleDataAnalyst).
		WillReturnRows(sqlmock.NewRows([]string{"role", "scope_type", "scope_ref"}).
			AddRow(auth.RoleDataAnalyst, auth.ScopeNamespace, "ns-a").
			AddRow(auth.RoleDataAnalyst, auth.ScopeService, "svc-a"))

	got := store.ACLsByRole(context.Background(), auth.RoleDataAnalyst)
	if len(got) != 2 {
		t.Fatalf("ACLsByRole() len = %d, want 2", len(got))
	}
	if got[0].ScopeType != auth.ScopeNamespace || got[0].ScopeRef != "ns-a" {
		t.Fatalf("ACLsByRole()[0] = %+v, want namespace/ns-a", got[0])
	}
	if got[1].ScopeType != auth.ScopeService || got[1].ScopeRef != "svc-a" {
		t.Fatalf("ACLsByRole()[1] = %+v, want service/svc-a", got[1])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestAuthStoreTenant(t *testing.T) {
	db, _, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer db.Close()

	store := NewAuthStore(NewDB(db), "tenant-42")
	if got := store.Tenant(context.Background()); got != "tenant-42" {
		t.Fatalf("Tenant() = %q, want tenant-42", got)
	}
}
