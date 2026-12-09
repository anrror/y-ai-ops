package config

import "os"

// Load 从环境变量加载配置。敏感字段通过环境变量名引用，
// 实际值由 Credential Broker 在运行期解析（本函数只读入引用）。
func Load() Config {
	cfg := Default()
	envStr(&cfg.ServerAddr, "AIOPS_SERVER_ADDR")
	envStr(&cfg.GrpcAddr, "AIOPS_GRPC_ADDR")
	envStr(&cfg.DBDSN, "AIOPS_DB_DSN")
	envStr(&cfg.Tenant, "AIOPS_TENANT")
	envStr(&cfg.LogLevel, "AIOPS_LOG_LEVEL")

	envStr(&cfg.K8sKubeconfig, "AIOPS_K8S_KUBECONFIG")
	envStr(&cfg.NacosAddr, "AIOPS_NACOS_ADDR")
	envStr(&cfg.ConsulAddr, "AIOPS_CONSUL_ADDR")
	envStr(&cfg.RedisAddr, "AIOPS_REDIS_ADDR")

	envStr(&cfg.LLMEndpoint, "AIOPS_LLM_ENDPOINT")
	envStr(&cfg.LLMAPIKey, "AIOPS_LLM_API_KEY")
	envStr(&cfg.LLMModel, "AIOPS_LLM_MODEL")

	envStr(&cfg.VaultAddr, "AIOPS_VAULT_ADDR")
	envStr(&cfg.VaultToken, "AIOPS_VAULT_TOKEN")

	envStr(&cfg.WecomWebhook, "AIOPS_WECOM_WEBHOOK")
	envStr(&cfg.WecomToken, "AIOPS_WECOM_TOKEN")
	envStr(&cfg.DingtalkWebhook, "AIOPS_DINGTALK_WEBHOOK")
	envStr(&cfg.DingtalkSecret, "AIOPS_DINGTALK_SECRET")
	return cfg
}

// envStr 若环境变量非空则写入目标字段。
func envStr(dst *string, key string) {
	if v := os.Getenv(key); v != "" {
		*dst = v
	}
}
