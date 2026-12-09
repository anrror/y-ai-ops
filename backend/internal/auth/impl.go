package auth

import (
	"context"
	"errors"
)

// 哨兵错误。
var (
	// ErrIdentityNotBound 表示 IM userid 未绑定企业身份且不在群聊上下文，拒绝授权。
	ErrIdentityNotBound = errors.New("auth: identity not bound")
	// ErrPermissionDenied 表示身份已解析但无权限（保留给接入侧强制拒绝场景）。
	ErrPermissionDenied = errors.New("auth: permission denied")
)

// publicRole 是 data_catalog_acl 中显式 public 白名单的角色标记，
// 与 role==""（匿名）一起构成匿名群可见的 public 白名单。
const publicRole = "public"

// Impl 实现 Service（授权决策点，方案 7.3.2）。
type Impl struct {
	store Store
}

var _ Service = (*Impl)(nil)

// New 用给定 store 构造授权决策点；tenant 等谓词全部服务端绑定，来自 store。
func New(store Store) Service {
	return &Impl{store: store}
}

// Authorize 解析 IM userid → identity → role，注入服务端绑定谓词。
func (s *Impl) Authorize(ctx context.Context, req AuthorizeReq) (Authorization, error) {
	authz := Authorization{
		Tenant:     s.store.Tenant(ctx),
		Namespaces: []string{},
		Services:   []string{},
	}

	// 1. 身份解析：im_binding → identity。
	identity, ok := s.store.IdentityByIM(ctx, req.IMPlatform, req.IMUserID)
	if !ok {
		// 未绑定：有群 → 匿名群身份；无群 → 拒绝。
		if req.GroupChatID == "" {
			return Authorization{}, ErrIdentityNotBound
		}
		authz.IsAnonymous = true
		authz.Role = ""
		// 匿名群身份 anonymous@group:{chatid}，仅 public 白名单。
		authz.Namespaces, authz.Services = splitACL(s.publicACLs(ctx))
		return authz, nil
	}

	authz.IdentityID = identity.ID

	// 2. 角色判定：role_binding。
	role, hasRole := s.store.RoleByIdentity(ctx, identity.ID)
	authz.Role = role

	// 3. 谓词注入：按角色查 data_catalog_acl；无角色 → 空白名单。
	if hasRole && role != "" {
		authz.Namespaces, authz.Services = splitACL(s.store.ACLsByRole(ctx, role))
	}

	// 4. 群聊最低权限：GroupChatID 非空时裁剪到 public 白名单（群内权限交集下界）。
	if req.GroupChatID != "" {
		pubNS, pubSvc := splitACL(s.publicACLs(ctx))
		authz.Namespaces = intersect(authz.Namespaces, pubNS)
		authz.Services = intersect(authz.Services, pubSvc)
	}

	// 5. 敏感分级：P2/P3 数据仅 data_analyst / admin（强制私聊 + 二次确认）。
	authz.P2P3Allowed = role == RoleDataAnalyst || role == RoleAdmin

	return authz, nil
}

// publicACLs 返回匿名群可见的 public 白名单：ACL 中 role=="" 或显式 "public" 标记。
func (s *Impl) publicACLs(ctx context.Context) []ACL {
	acls := make([]ACL, 0)
	acls = append(acls, s.store.ACLsByRole(ctx, "")...)
	acls = append(acls, s.store.ACLsByRole(ctx, publicRole)...)
	return acls
}

// splitACL 按 scope_type 把 ACL 分流为 Namespaces（namespace）与 Services（service）。
func splitACL(acls []ACL) (namespaces, services []string) {
	namespaces = []string{}
	services = []string{}
	for _, a := range acls {
		switch a.ScopeType {
		case ScopeNamespace:
			namespaces = append(namespaces, a.ScopeRef)
		case ScopeService:
			services = append(services, a.ScopeRef)
		}
	}
	return namespaces, services
}

// intersect 返回 a 与 b 的交集，保持 a 顺序并去重。
func intersect(a, b []string) []string {
	if len(a) == 0 || len(b) == 0 {
		return []string{}
	}
	set := make(map[string]struct{}, len(b))
	for _, x := range b {
		set[x] = struct{}{}
	}
	seen := make(map[string]struct{}, len(a))
	out := make([]string, 0, len(a))
	for _, x := range a {
		if _, inB := set[x]; !inB {
			continue
		}
		if _, dup := seen[x]; dup {
			continue
		}
		seen[x] = struct{}{}
		out = append(out, x)
	}
	return out
}
