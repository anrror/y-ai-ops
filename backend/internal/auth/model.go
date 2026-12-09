// Package auth 定义身份与授权契约（方案 7.3）。
package auth

// IM 平台（方案 7.3.1 im_binding.im_platform）。
const (
	IMPlatformWecom    = "wecom"
	IMPlatformDingtalk = "dingtalk"
	IMPlatformQQ       = "qq"
)

// 角色（方案 7.3.1 role_binding.role）。
const (
	RoleReadonlyOps = "readonly_ops"
	RoleDataAnalyst = "data_analyst"
	RoleAdmin       = "admin"
)

// 数据目录白名单 scope_type（方案 7.3.1 data_catalog_acl.scope_type）。
const (
	ScopeNamespace = "namespace"
	ScopeService   = "service"
	ScopeDataAsset = "data_asset"
)

// Identity 企业身份。
type Identity struct {
	ID           string
	EnterpriseID string // 统一企业账号（工号/邮箱）
}

// Binding IM userid → 企业身份 映射。
type Binding struct {
	IMPlatform string
	IMUserID   string
	IdentityID string
}

// Role 角色绑定。
type Role struct {
	IdentityID string
	Role       string
}

// ACL 数据目录白名单（角色 × 资产）。
type ACL struct {
	Role      string
	ScopeType string
	ScopeRef  string // 具体 namespace/service/资产
}
