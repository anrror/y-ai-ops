// Package connector 定义 AI 智能运维平台异构源的统一只读连接器契约（方案 2.1）。
//
// 统一三能力 Discover / Fetch / Stream 中，本期实现 Discover 与 Fetch；
// Stream（订阅变更，无事件能力的源退化为有界轮询）后续接 client-go / watch 再落地
// （见 MOMUS 缺陷4：K8s watch 退化问题本期先做 Discover/Fetch）。
//
// 本包是叶子包：不 import collector / align。Record 的字段语义对齐
// collector.NormalizedRecord，由后续对齐编排器（Wave3）转接。
package connector

import (
	"context"
	"time"
)

// 归一化源类型常量（值对齐 collector.NormalizedRecord 的 source_type 语义，本包不 import collector）。
const (
	SourceK8sDeployment = "k8s_deployment"
	SourceConfigMap     = "configmap"
	SourceNacosConfig   = "nacos_config"
	SourceConsulKV      = "consul_kv"
)

// Connector 是异构源的统一只读连接器契约（方案 2.1）。
//
// Discover 返回该源可提供的资产清单（只读枚举）。
// Fetch 按条件查询/拉取（同步）。
// Stream 订阅变更（异步；无事件能力的源退化为有界轮询）——本期未纳入接口。
type Connector interface {
	Discover(ctx context.Context) ([]Asset, error)
	Fetch(ctx context.Context, assetID string) (Record, error)
}

// Asset 是 Discover 返回的资产条目。
type Asset struct {
	ID   string
	Type string
	Name string
	Meta map[string]any
}

// Record 是 Fetch 返回的统一数据对象，字段语义对齐 collector.NormalizedRecord。
type Record struct {
	SourceType  string
	AssetID     string
	Schema      map[string]any
	Data        map[string]any
	SourceTime  time.Time
	CollectedAt time.Time
}

// 编译期断言：四个连接器均实现 Connector 接口。
var (
	_ Connector = (*K8s)(nil)
	_ Connector = (*ConfigMap)(nil)
	_ Connector = (*Nacos)(nil)
	_ Connector = (*Consul)(nil)
)
