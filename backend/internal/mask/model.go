// Package mask 定义脱敏契约（方案 8.1.4）。
package mask

// 脱敏级别（方案 7.2.3 P0-P3 分级，脱敏只针对数据原文）。
const (
	LevelNone = "none" // 公开/摘要
	LevelP2   = "p2"   // 数据原文：仅私聊 + 按权限
	LevelP3   = "p3"   // 高敏感（凭证/业务敏感）：仅私聊 + 二次确认 + 审计
)

// MaskRule 脱敏规则（密钥/token/密码/手机号/身份证/邮箱/IP）。
// 新增源必须声明脱敏级别才能入库，未声明默认最高脱敏（fail-safe）。
type MaskRule struct {
	SourceType string
	Level      string
	Patterns   []string
}
