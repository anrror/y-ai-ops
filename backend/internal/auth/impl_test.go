package auth

import (
	"context"
	"errors"
	"testing"
)

// mustGrantACL 断言 GrantACL 写路径 err==nil（内存实现恒返 nil）。
func mustGrantACL(t *testing.T, store *MemoryStore, a ACL) {
	t.Helper()
	if err := store.GrantACL(context.Background(), a); err != nil {
		t.Fatalf("GrantACL() error = %v, want nil", err)
	}
}

// newBoundStore 构造一个已绑定 identity（id-1）的 store；role 为空时不种角色绑定。
func newBoundStore(t *testing.T, role string) *MemoryStore {
	t.Helper()
	store := NewMemoryStore()
	if err := store.UpsertIdentity(context.Background(), Identity{ID: "id-1", EnterpriseID: "emp-1"}); err != nil {
		t.Fatalf("UpsertIdentity() error = %v, want nil", err)
	}
	if err := store.BindIM(context.Background(), Binding{IMPlatform: IMPlatformWecom, IMUserID: "u1", IdentityID: "id-1"}); err != nil {
		t.Fatalf("BindIM() error = %v, want nil", err)
	}
	if role != "" {
		if err := store.AssignRole(context.Background(), Role{IdentityID: "id-1", Role: role}); err != nil {
			t.Fatalf("AssignRole() error = %v, want nil", err)
		}
	}
	return store
}

func requireStrings(t *testing.T, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

// TestAuthorize_BoundIdentity 验证绑定身份命中 → 返回角色 + tenant + namespace/service 白名单。
func TestAuthorize_BoundIdentity(t *testing.T) {
	store := newBoundStore(t, RoleDataAnalyst)
	mustGrantACL(t, store, ACL{Role: RoleDataAnalyst, ScopeType: ScopeNamespace, ScopeRef: "ns-a"})
	mustGrantACL(t, store, ACL{Role: RoleDataAnalyst, ScopeType: ScopeService, ScopeRef: "svc-a"})

	authz, err := New(store).Authorize(context.Background(), AuthorizeReq{IMPlatform: IMPlatformWecom, IMUserID: "u1"})
	if err != nil {
		t.Fatalf("Authorize() error = %v, want nil", err)
	}
	if authz.IdentityID != "id-1" {
		t.Errorf("IdentityID = %q, want id-1", authz.IdentityID)
	}
	if authz.Role != RoleDataAnalyst {
		t.Errorf("Role = %q, want %q", authz.Role, RoleDataAnalyst)
	}
	if authz.Tenant != "default" {
		t.Errorf("Tenant = %q, want default", authz.Tenant)
	}
	if authz.IsAnonymous {
		t.Errorf("IsAnonymous = true, want false")
	}
	requireStrings(t, authz.Namespaces, "ns-a")
	requireStrings(t, authz.Services, "svc-a")
}

// TestAuthorize_AnonymousGroup 验证未绑定 + 群聊 → 匿名身份，仅 public 白名单。
func TestAuthorize_AnonymousGroup(t *testing.T) {
	store := NewMemoryStore()
	mustGrantACL(t, store, ACL{Role: "", ScopeType: ScopeNamespace, ScopeRef: "public-ns"})       // role 为空的 public 条目
	mustGrantACL(t, store, ACL{Role: "public", ScopeType: ScopeService, ScopeRef: "public-svc"})  // 显式 public 标记
	mustGrantACL(t, store, ACL{Role: RoleAdmin, ScopeType: ScopeNamespace, ScopeRef: "admin-ns"}) // 不应泄露

	authz, err := New(store).Authorize(context.Background(), AuthorizeReq{
		IMPlatform:  IMPlatformWecom,
		IMUserID:    "unknown",
		GroupChatID: "chat-1",
	})
	if err != nil {
		t.Fatalf("Authorize() error = %v, want nil", err)
	}
	if !authz.IsAnonymous {
		t.Errorf("IsAnonymous = false, want true")
	}
	if authz.IdentityID != "" {
		t.Errorf("IdentityID = %q, want empty", authz.IdentityID)
	}
	if authz.Role != "" {
		t.Errorf("Role = %q, want empty", authz.Role)
	}
	if authz.Tenant != "default" {
		t.Errorf("Tenant = %q, want default", authz.Tenant)
	}
	if authz.P2P3Allowed {
		t.Errorf("P2P3Allowed = true, want false")
	}
	requireStrings(t, authz.Namespaces, "public-ns")
	requireStrings(t, authz.Services, "public-svc")
}

// TestAuthorize_UnboundNoGroup 验证未绑定且无群聊 → 返回 ErrIdentityNotBound。
func TestAuthorize_UnboundNoGroup(t *testing.T) {
	store := NewMemoryStore()
	_, err := New(store).Authorize(context.Background(), AuthorizeReq{IMPlatform: IMPlatformWecom, IMUserID: "nobody"})
	if !errors.Is(err, ErrIdentityNotBound) {
		t.Fatalf("Authorize() error = %v, want ErrIdentityNotBound", err)
	}
}

// TestAuthorize_P2P3 验证敏感分级：仅 data_analyst / admin 允许 P2/P3。
func TestAuthorize_P2P3(t *testing.T) {
	cases := []struct {
		role string
		want bool
	}{
		{RoleReadonlyOps, false},
		{RoleDataAnalyst, true},
		{RoleAdmin, true},
	}
	for _, tc := range cases {
		t.Run(tc.role, func(t *testing.T) {
			store := newBoundStore(t, tc.role)
			authz, err := New(store).Authorize(context.Background(), AuthorizeReq{IMPlatform: IMPlatformWecom, IMUserID: "u1"})
			if err != nil {
				t.Fatalf("Authorize() error = %v", err)
			}
			if authz.P2P3Allowed != tc.want {
				t.Fatalf("P2P3Allowed = %v, want %v", authz.P2P3Allowed, tc.want)
			}
		})
	}
}

// TestAuthorize_ServerBoundTenant 验证 tenant 服务端绑定：注入 tenant 后返回该 tenant，请求不含 tenant 字段。
func TestAuthorize_ServerBoundTenant(t *testing.T) {
	store := NewMemoryStoreWithTenant("tenant-x")
	if err := store.UpsertIdentity(context.Background(), Identity{ID: "id-1"}); err != nil {
		t.Fatalf("UpsertIdentity() error = %v, want nil", err)
	}
	if err := store.BindIM(context.Background(), Binding{IMPlatform: IMPlatformWecom, IMUserID: "u1", IdentityID: "id-1"}); err != nil {
		t.Fatalf("BindIM() error = %v, want nil", err)
	}
	if err := store.AssignRole(context.Background(), Role{IdentityID: "id-1", Role: RoleReadonlyOps}); err != nil {
		t.Fatalf("AssignRole() error = %v, want nil", err)
	}

	authz, err := New(store).Authorize(context.Background(), AuthorizeReq{IMPlatform: IMPlatformWecom, IMUserID: "u1"})
	if err != nil {
		t.Fatalf("Authorize() error = %v", err)
	}
	if authz.Tenant != "tenant-x" {
		t.Fatalf("Tenant = %q, want tenant-x", authz.Tenant)
	}
}

// TestAuthorize_ACLSplit 验证 ACL 按 scope_type 正确分流到 Namespaces / Services，忽略 data_asset。
func TestAuthorize_ACLSplit(t *testing.T) {
	store := newBoundStore(t, RoleReadonlyOps)
	mustGrantACL(t, store, ACL{Role: RoleReadonlyOps, ScopeType: ScopeNamespace, ScopeRef: "ns-a"})
	mustGrantACL(t, store, ACL{Role: RoleReadonlyOps, ScopeType: ScopeNamespace, ScopeRef: "ns-b"})
	mustGrantACL(t, store, ACL{Role: RoleReadonlyOps, ScopeType: ScopeService, ScopeRef: "svc-a"})
	mustGrantACL(t, store, ACL{Role: RoleReadonlyOps, ScopeType: ScopeService, ScopeRef: "svc-b"})
	mustGrantACL(t, store, ACL{Role: RoleReadonlyOps, ScopeType: ScopeDataAsset, ScopeRef: "asset-x"})

	authz, err := New(store).Authorize(context.Background(), AuthorizeReq{IMPlatform: IMPlatformWecom, IMUserID: "u1"})
	if err != nil {
		t.Fatalf("Authorize() error = %v", err)
	}
	requireStrings(t, authz.Namespaces, "ns-a", "ns-b")
	requireStrings(t, authz.Services, "svc-a", "svc-b")
}

// TestAuthorize_EmptyRole 验证绑定身份但无角色 → 空白名单。
func TestAuthorize_EmptyRole(t *testing.T) {
	store := newBoundStore(t, "") // 不种角色绑定

	authz, err := New(store).Authorize(context.Background(), AuthorizeReq{IMPlatform: IMPlatformWecom, IMUserID: "u1"})
	if err != nil {
		t.Fatalf("Authorize() error = %v", err)
	}
	if authz.Role != "" {
		t.Errorf("Role = %q, want empty", authz.Role)
	}
	requireStrings(t, authz.Namespaces)
	requireStrings(t, authz.Services)
}

// TestAuthorize_GroupIntersection 验证群聊最低权限：个人角色 ACL 与 public 白名单取交集裁剪。
func TestAuthorize_GroupIntersection(t *testing.T) {
	store := newBoundStore(t, RoleReadonlyOps)
	mustGrantACL(t, store, ACL{Role: RoleReadonlyOps, ScopeType: ScopeNamespace, ScopeRef: "ns-a"})
	mustGrantACL(t, store, ACL{Role: RoleReadonlyOps, ScopeType: ScopeNamespace, ScopeRef: "ns-b"})
	mustGrantACL(t, store, ACL{Role: RoleReadonlyOps, ScopeType: ScopeService, ScopeRef: "svc-a"})
	mustGrantACL(t, store, ACL{Role: "", ScopeType: ScopeNamespace, ScopeRef: "ns-a"})     // public
	mustGrantACL(t, store, ACL{Role: "", ScopeType: ScopeService, ScopeRef: "svc-public"}) // public

	authz, err := New(store).Authorize(context.Background(), AuthorizeReq{
		IMPlatform:  IMPlatformWecom,
		IMUserID:    "u1",
		GroupChatID: "chat-1",
	})
	if err != nil {
		t.Fatalf("Authorize() error = %v", err)
	}
	requireStrings(t, authz.Namespaces, "ns-a") // [ns-a, ns-b] ∩ [ns-a]
	requireStrings(t, authz.Services)           // [svc-a] ∩ [svc-public] = 空
}
