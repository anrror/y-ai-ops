// Package config 定义配置契约。
package config

// Config 平台配置。非敏感字段（端点/地址）走 env 注入；
// 敏感字段（API key/token/secret）存储引用或由 Credential Broker 解析，
// 本结构体只承载「配置名 + 引用」，运行期解析后即弃、不落日志。
type Config struct {
	// 服务
	ServerAddr string
	GrpcAddr   string
	DBDSN      string
	Tenant     string
	LogLevel   string

	// 连接器端点（非敏感）
	K8sKubeconfig string
	NacosAddr     string
	ConsulAddr    string
	RedisAddr     string

	// LLM（endpoint 非敏感；APIKey 敏感，见 Credential Broker）
	LLMEndpoint string
	LLMAPIKey   string
	LLMModel    string

	// Vault（Addr 非敏感；Token 敏感）
	VaultAddr  string
	VaultToken string

	// IM webhook（webhook URL 与 secret 均敏感）
	WecomWebhook    string
	WecomToken      string // 企微回调验签 token（非敏感）
	DingtalkWebhook string
	DingtalkSecret  string
}

// Default 返回缺省配置。
func Default() Config {
	return Config{
		ServerAddr: ":8080",
		GrpcAddr:   ":9090",
		Tenant:     "default",
		LogLevel:   "info",
		LLMModel:   "deepseek-chat",
	}
}

// Redacted 返回脱敏后的配置副本（敏感字段打码），用于日志/诊断输出。
func (c Config) Redacted() Config {
	mask := "***"
	if c.LLMAPIKey != "" {
		c.LLMAPIKey = mask
	}
	if c.VaultToken != "" {
		c.VaultToken = mask
	}
	if c.WecomWebhook != "" {
		c.WecomWebhook = mask
	}
	if c.WecomToken != "" {
		c.WecomToken = mask
	}
	if c.DingtalkWebhook != "" {
		c.DingtalkWebhook = mask
	}
	if c.DingtalkSecret != "" {
		c.DingtalkSecret = mask
	}
	if c.DBDSN != "" {
		c.DBDSN = mask
	}
	return c
}
