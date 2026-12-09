package auth

import "context"

// Service 定义身份与授权契约（方案 7.3.2 授权决策点）。
type Service interface {
	// Authorize 解析 IM userid → identity → role，并注入授权谓词。
	// 谓词由服务端绑定注入，永不由用户/LLM 参数控制。
	Authorize(ctx context.Context, req AuthorizeReq) (Authorization, error)
}

type AuthorizeReq struct {
	IMPlatform  string
	IMUserID    string
	GroupChatID string // 群聊 = anonymous@group:{chatid}，仅 public 白名单
}

// Authorization 授权结果。
type Authorization struct {
	IdentityID  string
	Role        string
	Tenant      string   // 服务端绑定，永不由用户/LLM 参数控制
	Namespaces  []string // namespace 白名单过滤
	Services    []string // service 白名单过滤
	IsAnonymous bool
	P2P3Allowed bool // P2/P3 数据强制私聊 + 二次确认
}
