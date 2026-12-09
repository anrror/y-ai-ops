// Package collector 定义采集归一化契约（方案 8.1）。
package collector

import "time"

// 归一化源类型（方案 8.1.2 normalized_record.source_type）。
const (
	SourceK8sDeployment = "k8s_deployment"
	SourceK8sPod        = "k8s_pod"
	SourceK8sEvent      = "k8s_event"
	SourceNacosConfig   = "nacos_config"
	SourceConsulKV      = "consul_kv"
	SourceConfigMap     = "configmap"
	SourceGitRepo       = "git_repo"
	SourceLog           = "log"
	SourceMetric        = "metric"
	SourceTrace         = "trace"
)

// NormalizedRecord 所有源归一为统一结构（方案 8.1.2）。
//
// 注意 fingerprint 语义与日志模板挖掘（drain3）严格分离（方案 8.1.3）：
//   - 日志模板挖掘（drain3）：原始日志行 → Drain → 模板「connected to <IP>」，用于降噪/模式发现；
//   - 错误指纹（Sentry-style）：堆栈 → 系统帧剥离 → 递归检测 → 关键帧签名，用于报错折叠成根因 Issue。
//
// 二者是两种算法，不得混用（drain3 不做堆栈异常分组）；且不全局剥离行号
// （行号是区分同函数两处 bug 的关键）。
type NormalizedRecord struct {
	SourceType  string         // 源类型
	AssetID     string         // 外部身份（对齐到 service_alias.external_id）
	Schema      map[string]any // 字段 schema
	Data        map[string]any // 已脱敏的数据
	SourceTime  time.Time      // 数据产生时刻（区别于采集时刻）
	CollectedAt time.Time      // 采集时刻（freshness 计算用）
	Fingerprint string         // 错误指纹（仅日志/错误类）
}
