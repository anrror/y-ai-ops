package pgstore

import (
	"context"

	"aiops/internal/auth"
)

// AuthStore 是 auth.Store 的 PostgreSQL 实现。
type AuthStore struct {
	db     *DB
	tenant string
}

var _ auth.Store = (*AuthStore)(nil)

// NewAuthStore 构造 AuthStore；tenant 由调用方注入，永不由请求参数控制。
func NewAuthStore(db *DB, tenant string) *AuthStore {
	return &AuthStore{db: db, tenant: tenant}
}

const (
	identityUpsertSQL = `INSERT INTO identity (id, enterprise_id) VALUES ($1, $2) ON CONFLICT (id) DO UPDATE SET enterprise_id = EXCLUDED.enterprise_id`
	identityByIDSQL   = `SELECT id, enterprise_id FROM identity WHERE id = $1`

	bindingUpsertSQL = `INSERT INTO im_binding (id, im_platform, im_userid, identity_id) VALUES ($1, $2, $3, $4) ON CONFLICT (im_platform, im_userid) DO UPDATE SET identity_id = EXCLUDED.identity_id`
	identityByIMSQL  = `SELECT i.id, i.enterprise_id FROM identity i INNER JOIN im_binding b ON b.identity_id = i.id WHERE b.im_platform = $1 AND b.im_userid = $2`

	roleDeleteSQL     = `DELETE FROM role_binding WHERE identity_id = $1`
	roleInsertSQL     = `INSERT INTO role_binding (id, identity_id, role) VALUES ($1, $2, $3)`
	roleByIdentitySQL = `SELECT role FROM role_binding WHERE identity_id = $1`

	aclGrantSQL = `INSERT INTO data_catalog_acl (id, role, scope_type, scope_ref) VALUES ($1, $2, $3, $4) ON CONFLICT (role, scope_type, scope_ref) DO NOTHING`
	aclListSQL  = `SELECT role, scope_type, scope_ref FROM data_catalog_acl WHERE role = $1 ORDER BY scope_type ASC, scope_ref ASC`
)

// UpsertIdentity 幂等写入企业身份。
func (s *AuthStore) UpsertIdentity(ctx context.Context, id auth.Identity) error {
	_, err := s.db.db.ExecContext(ctx, identityUpsertSQL, id.ID, id.EnterpriseID)
	return err
}

// IdentityByID 按 id 读取身份；未命中返回 (Identity{}, false)。
func (s *AuthStore) IdentityByID(ctx context.Context, id string) (auth.Identity, bool) {
	row := s.db.db.QueryRowContext(ctx, identityByIDSQL, id)
	var got auth.Identity
	if err := row.Scan(&got.ID, &got.EnterpriseID); err != nil {
		return auth.Identity{}, false
	}
	return got, true
}

// BindIM 幂等绑定 IM userid → 企业身份（(im_platform, im_userid) 唯一冲突覆盖 identity_id）。
func (s *AuthStore) BindIM(ctx context.Context, b auth.Binding) error {
	id, err := newID()
	if err != nil {
		return err
	}
	_, err = s.db.db.ExecContext(ctx, bindingUpsertSQL, id, b.IMPlatform, b.IMUserID, b.IdentityID)
	return err
}

// IdentityByIM 通过 im_binding 联表解析企业身份；未命中返回 (Identity{}, false)。
func (s *AuthStore) IdentityByIM(ctx context.Context, platform, userID string) (auth.Identity, bool) {
	row := s.db.db.QueryRowContext(ctx, identityByIMSQL, platform, userID)
	var got auth.Identity
	if err := row.Scan(&got.ID, &got.EnterpriseID); err != nil {
		return auth.Identity{}, false
	}
	return got, true
}

// AssignRole 覆盖式绑定角色。role_binding 表无 identity_id 唯一约束（迁移冻结），
// 故先 DELETE 同 identity_id 旧行再 INSERT，保证每身份单角色（与 MemoryStore 覆盖语义一致）。
func (s *AuthStore) AssignRole(ctx context.Context, r auth.Role) error {
	if _, err := s.db.db.ExecContext(ctx, roleDeleteSQL, r.IdentityID); err != nil {
		return err
	}
	id, err := newID()
	if err != nil {
		return err
	}
	_, err = s.db.db.ExecContext(ctx, roleInsertSQL, id, r.IdentityID, r.Role)
	return err
}

// RoleByIdentity 按身份读取角色；未命中返回 ("", false)。
func (s *AuthStore) RoleByIdentity(ctx context.Context, identityID string) (string, bool) {
	row := s.db.db.QueryRowContext(ctx, roleByIdentitySQL, identityID)
	var role string
	if err := row.Scan(&role); err != nil {
		return "", false
	}
	return role, true
}

// GrantACL 幂等授予数据目录白名单（(role, scope_type, scope_ref) 唯一冲突忽略）。
func (s *AuthStore) GrantACL(ctx context.Context, a auth.ACL) error {
	id, err := newID()
	if err != nil {
		return err
	}
	_, err = s.db.db.ExecContext(ctx, aclGrantSQL, id, a.Role, a.ScopeType, a.ScopeRef)
	return err
}

// ACLsByRole 按角色返回全部白名单条目（按 scope_type、scope_ref 稳定排序）。
func (s *AuthStore) ACLsByRole(ctx context.Context, role string) []auth.ACL {
	rows, err := s.db.db.QueryContext(ctx, aclListSQL, role)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var out []auth.ACL
	for rows.Next() {
		var a auth.ACL
		if err := rows.Scan(&a.Role, &a.ScopeType, &a.ScopeRef); err != nil {
			return nil
		}
		out = append(out, a)
	}
	return out
}

// Tenant 返回构造时注入的服务端绑定租户。
func (s *AuthStore) Tenant(_ context.Context) string {
	return s.tenant
}
