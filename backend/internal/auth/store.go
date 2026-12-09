package auth

import (
	"context"
	"sync"
)

// Store 定义授权决策点所需数据的读写：identity / im_binding / role_binding / data_catalog_acl。
// MemoryStore 是线程安全的进程内实现，供测试与接入侧种子数据。
// 写路径返回 error，供二期 pgstore 持久化（deny-by-default）向上传播 SQL 写失败；内存实现恒返 nil。
type Store interface {
	// identity
	UpsertIdentity(ctx context.Context, id Identity) error
	IdentityByID(ctx context.Context, id string) (Identity, bool)

	// im_binding
	BindIM(ctx context.Context, b Binding) error
	IdentityByIM(ctx context.Context, platform, userID string) (Identity, bool)

	// role_binding
	AssignRole(ctx context.Context, r Role) error
	RoleByIdentity(ctx context.Context, identityID string) (string, bool)

	// data_catalog_acl
	GrantACL(ctx context.Context, a ACL) error
	ACLsByRole(ctx context.Context, role string) []ACL

	// Tenant 返回服务端绑定的租户（构造注入，永不由请求参数控制）。
	Tenant(ctx context.Context) string
}

// MemoryStore 是 Store 的线程安全进程内实现。
type MemoryStore struct {
	mu         sync.RWMutex
	tenant     string
	identities map[string]Identity
	bindings   map[string]Binding
	roles      map[string]string
	acls       map[string][]ACL
}

// NewMemoryStore 创建 tenant 缺省为 "default" 的 MemoryStore。
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		tenant:     "default",
		identities: make(map[string]Identity),
		bindings:   make(map[string]Binding),
		roles:      make(map[string]string),
		acls:       make(map[string][]ACL),
	}
}

// NewMemoryStoreWithTenant 创建绑定指定 tenant 的 MemoryStore（测试注入自定义 tenant）。
func NewMemoryStoreWithTenant(tenant string) *MemoryStore {
	s := NewMemoryStore()
	s.tenant = tenant
	return s
}

func (s *MemoryStore) Tenant(ctx context.Context) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.tenant
}

func (s *MemoryStore) UpsertIdentity(ctx context.Context, id Identity) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.identities[id.ID] = id
	return nil
}

func (s *MemoryStore) IdentityByID(ctx context.Context, id string) (Identity, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.identities[id]
	return v, ok
}

func (s *MemoryStore) BindIM(ctx context.Context, b Binding) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bindings[imKey(b.IMPlatform, b.IMUserID)] = b
	return nil
}

func (s *MemoryStore) IdentityByIM(ctx context.Context, platform, userID string) (Identity, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	b, ok := s.bindings[imKey(platform, userID)]
	if !ok {
		return Identity{}, false
	}
	v, ok := s.identities[b.IdentityID]
	return v, ok
}

func (s *MemoryStore) AssignRole(ctx context.Context, r Role) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.roles[r.IdentityID] = r.Role
	return nil
}

func (s *MemoryStore) RoleByIdentity(ctx context.Context, identityID string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.roles[identityID]
	return v, ok
}

func (s *MemoryStore) GrantACL(ctx context.Context, a ACL) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.acls[a.Role] = append(s.acls[a.Role], a)
	return nil
}

func (s *MemoryStore) ACLsByRole(ctx context.Context, role string) []ACL {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]ACL(nil), s.acls[role]...)
}

// imKey 生成 im_binding 复合键，避免 platform/userID 拼接歧义。
func imKey(platform, userID string) string {
	return platform + "\x00" + userID
}
