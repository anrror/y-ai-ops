// Package credential 实现 Credential Broker：把 vault:// 引用或直接值解析为运行期凭据。
//
// 安全底线一（方案 2.6）：系统内只存凭据引用，运行期解析后即用即弃、不落日志。
// fail-closed（方案 P0-4）：任何解析失败都返回错误，绝不回退到静态值或空串。
package credential

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"aiops/internal/vault"
)

// vaultPrefix 是凭据引用前缀，引用格式：vault://secret/path#field。
const vaultPrefix = "vault://"

// Resolver 解析凭据引用，返回运行期凭据值。
// 实现必须遵循 fail-closed：解析失败返回错误，不得返回空串或静态值。
type Resolver interface {
	Resolve(ctx context.Context, ref string) (string, error)
}

// Broker 是 Credential Broker：负责把 vault:// 引用或直接值解析为运行期凭据。
// vault:// 引用解析成功后按引用缓存，避免每次请求都打 Vault。
type Broker struct {
	resolver Resolver
	mu       sync.RWMutex
	cache    map[string]string
}

// New 构造 Credential Broker。
func New(resolver Resolver) *Broker {
	return &Broker{
		resolver: resolver,
		cache:    make(map[string]string),
	}
}

// Resolve 把 ref 解析为运行期凭据。
//
//   - vault:// 引用：解析 path+field，交给 resolver 取实际值；解析失败或字段缺失
//     返回错误（fail-closed，绝不 fallback 静态值）。成功后按引用缓存。
//   - 直接值（非 vault://）：原样返回（MVP 兼容 env 直读；生产应只存引用）。
func (b *Broker) Resolve(ctx context.Context, ref string) (string, error) {
	if !strings.HasPrefix(ref, vaultPrefix) {
		return ref, nil
	}

	// 先校验引用格式，畸形引用直接 fail-closed，不触达 resolver。
	if _, _, err := parseRef(ref); err != nil {
		return "", err
	}

	if v, ok := b.cacheGet(ref); ok {
		return v, nil
	}

	v, err := b.resolver.Resolve(ctx, ref)
	if err != nil {
		return "", fmt.Errorf("credential: resolve %q: %w", ref, err)
	}

	b.cacheSet(ref, v)
	return v, nil
}

func (b *Broker) cacheGet(ref string) (string, bool) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	v, ok := b.cache[ref]
	return v, ok
}

func (b *Broker) cacheSet(ref, v string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.cache[ref] = v
}

// VaultResolver 基于 internal/vault 的 Resolver 实现。
// Resolve("vault://secret/path#field") 调 c.ReadSecret(ctx, "secret/path")，
// 取 data[field]；字段不存在或非 string 时返回错误（fail-closed）。
type VaultResolver struct {
	c *vault.Client
}

// NewVaultResolver 构造 VaultResolver。
func NewVaultResolver(c *vault.Client) *VaultResolver {
	return &VaultResolver{c: c}
}

// Resolve 解析 vault://path#field 引用并返回字段值。
func (v *VaultResolver) Resolve(ctx context.Context, ref string) (string, error) {
	path, field, err := parseRef(ref)
	if err != nil {
		return "", err
	}

	data, err := v.c.ReadSecret(ctx, path)
	if err != nil {
		return "", fmt.Errorf("credential: read secret %q: %w", path, err)
	}

	raw, ok := data[field]
	if !ok {
		return "", fmt.Errorf("credential: field %q missing in secret %q (fail-closed)", field, path)
	}
	s, ok := raw.(string)
	if !ok {
		return "", fmt.Errorf("credential: field %q in secret %q is %T, want string (fail-closed)", field, path, raw)
	}
	return s, nil
}

var _ Resolver = (*VaultResolver)(nil)

// parseRef 解析 vault://path#field，返回 path 与 field。
// path 与 field 均不可为空，否则返回错误（fail-closed）。
func parseRef(ref string) (path, field string, err error) {
	body := strings.TrimPrefix(ref, vaultPrefix)
	if body == "" {
		return "", "", errors.New("credential: malformed vault ref: empty path")
	}
	i := strings.IndexByte(body, '#')
	if i < 0 {
		return "", "", fmt.Errorf("credential: malformed vault ref %q: missing #field", ref)
	}
	path, field = body[:i], body[i+1:]
	if path == "" {
		return "", "", fmt.Errorf("credential: malformed vault ref %q: empty path", ref)
	}
	if field == "" {
		return "", "", fmt.Errorf("credential: malformed vault ref %q: empty field", ref)
	}
	return path, field, nil
}
