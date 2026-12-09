package connector

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// SourceGitRepo 是 Git 代码仓库连接器的归一化源类型（方案 2.1）。
const SourceGitRepo = "git_repo"

// AssetTypeGitFile 是 Discover 返回的源码文件资产类型。
const AssetTypeGitFile = "git_file"

// Git 是 GitLab 代码仓库的只读连接器（方案 2.1：只读 Deploy Token 语义）。
type Git struct {
	baseURL string
	token   string
	project string
	branch  string
	client  *http.Client
}

// NewGit 返回指向 baseURL（GitLab server）的只读连接器，token 作为 PRIVATE-TOKEN 头发送。
func NewGit(baseURL, token string, opts ...Option) *Git {
	return &Git{
		baseURL: strings.TrimRight(baseURL, "/"),
		token:   token,
		branch:  "main",
		client:  resolveHTTPClient(opts),
	}
}

// SetProject 设置仓库路径前缀（形如 group/repo，可为命名空间嵌套路径）。
func (g *Git) SetProject(p string) *Git {
	g.project = strings.Trim(p, "/")
	return g
}

// SetBranch 设置 Fetch 的 ref（默认 main）。
func (g *Git) SetBranch(b string) *Git {
	if b != "" {
		g.branch = b
	}
	return g
}

// authHeaders 返回 GitLab 只读鉴权头（空 token 不设置）。
func (g *Git) authHeaders() map[string]string {
	h := map[string]string{}
	if g.token != "" {
		h["PRIVATE-TOKEN"] = g.token
	}
	return h
}

// projectPrefix 返回 /api/v4/projects/{urlencoded-project} 前缀。
func (g *Git) projectPrefix() string {
	return "/api/v4/projects/" + url.PathEscape(g.project)
}

// Discover 枚举仓库文件清单（GET repository/tree?recursive=true&per_page=100），
// 仅返回 blob（源码文件），tree 目录条目被过滤。
func (g *Git) Discover(ctx context.Context) ([]Asset, error) {
	u := g.baseURL + g.projectPrefix() + "/repository/tree?recursive=true&per_page=100"
	body, err := doGet(ctx, g.client, u, g.authHeaders())
	if err != nil {
		return nil, err
	}

	var nodes []struct {
		Name string `json:"name"`
		Path string `json:"path"`
		Type string `json:"type"`
	}
	if err := json.Unmarshal(body, &nodes); err != nil {
		return nil, fmt.Errorf("git: decode repository tree: %w", err)
	}

	assets := make([]Asset, 0, len(nodes))
	for _, n := range nodes {
		if n.Type != "blob" {
			continue
		}
		assets = append(assets, Asset{
			ID:   n.Path,
			Type: AssetTypeGitFile,
			Name: n.Path,
		})
	}
	return assets, nil
}

// Fetch 读取单个文件原文（GET repository/files/{urlencoded-path}/raw?ref={branch}）。
func (g *Git) Fetch(ctx context.Context, assetID string) (Record, error) {
	u := g.baseURL + g.projectPrefix() + "/repository/files/" + url.PathEscape(assetID) +
		"/raw?ref=" + url.QueryEscape(g.branch)
	body, err := doGet(ctx, g.client, u, g.authHeaders())
	if err != nil {
		return Record{}, err
	}

	return Record{
		SourceType:  SourceGitRepo,
		AssetID:     assetID,
		Data:        map[string]any{"content": string(body)},
		CollectedAt: time.Now(),
	}, nil
}

// 编译期断言：Git 实现 Connector 接口。
var _ Connector = (*Git)(nil)
