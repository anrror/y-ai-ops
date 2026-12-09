// Package orchestrator 定义 AI 智能运维平台的编排层：把连接器 Discover 的资产
// 喂给实体对齐子系统，建立 服务 ↔ 外部身份 对齐边（方案 7.1）。
package orchestrator

import (
	"context"

	"aiops/internal/align"
	"aiops/internal/connector"
)

// Orchestrator 串起 connector 与 align：Reconcile 是唯一编排入口。
type Orchestrator struct {
	align align.Service
}

// New 构造对齐编排器。
func New(a align.Service) *Orchestrator {
	return &Orchestrator{align: a}
}

// ReconcileResult 一次对齐编排的统计结果。
type ReconcileResult struct {
	Created      int      // 成功建立对齐边的资产数（MVP：每 asset 计数）
	Errors       int      // UpsertAlias 失败的资产数
	FailedAssets []string // 失败的资产 ID
}

// MapSource 将连接器源类型映射到 align 的 source 枚举。
func MapSource(connectorSourceType string) string {
	switch connectorSourceType {
	case connector.SourceK8sDeployment:
		return align.SourceK8sDeployment
	case connector.SourceConfigMap:
		return align.SourceConfigMap
	case connector.SourceNacosConfig:
		return align.SourceNacos
	case connector.SourceConsulKV:
		return align.SourceConsul
	case connector.SourceGitRepo:
		return align.SourceGitRepo
	default:
		return connectorSourceType
	}
}

// Reconcile 从连接器 Discover 资产，经命名规则建对齐边（方案 7.1）。
// source 先经 MapSource 规范化，避免连接器源类型（如 consul_kv/nacos_config）
// 原样写入 service_alias.source 触发 CHECK 违约。
func (o *Orchestrator) Reconcile(ctx context.Context, source string, conn connector.Connector) (ReconcileResult, error) {
	source = MapSource(source)
	var res ReconcileResult
	assets, err := conn.Discover(ctx)
	if err != nil {
		return res, err
	}

	for _, asset := range assets {
		meta := extractMeta(asset)
		if _, err := o.align.UpsertAlias(ctx, align.UpsertAliasReq{
			ServiceID:    asset.Name,
			Source:       source,
			ExternalID:   asset.ID,
			ExternalMeta: meta,
		}); err != nil {
			res.Errors++
			res.FailedAssets = append(res.FailedAssets, asset.ID)
			continue
		}
		res.Created++
	}
	return res, nil
}

// extractMeta 从 asset 提取 cluster/namespace/tenant/name 作为对齐元数据：
// tenant 缺省 default，name 取 asset.Name，其余键原样保留。
func extractMeta(asset connector.Asset) map[string]any {
	meta := make(map[string]any, len(asset.Meta)+2)
	for k, v := range asset.Meta {
		meta[k] = v
	}
	if _, ok := meta["tenant"]; !ok {
		meta["tenant"] = "default"
	}
	meta["name"] = asset.Name
	return meta
}
