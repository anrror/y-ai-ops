// Package main 的跨包适配器：把各模块的真实类型适配为 alert 包声明的
// 依赖小接口（Aligner / HealthProbe / Masker / Auditor）。
//
// alert 用本地小接口隔离依赖（避免 import 环），装配点在此用适配器接合，
// 语义保持与方案一致：告警标签里的服务名经实体对齐（7.1）回查 service_id，
// 未命中则保持未对齐（不参与跨域关联）。
package main

import (
	"context"
	"fmt"
	"strings"

	"aiops/internal/alert"
	"aiops/internal/align"
	"aiops/internal/audit"
	"aiops/internal/health"
	"aiops/internal/imsender"
	"aiops/internal/mask"
)

// alertAlign 把 align.Service 适配为 alert.Aligner。
// 告警侧 source 是告警来源系统（alertmanager/kubesphere），而 align 的别名
// 源枚举为采集侧来源；告警标签中的服务名在方案中归属 alert_label 源，
// 故固定以 align.SourceAlertLabel 回查，忽略传入的告警来源系统名。
type alertAlign struct{ svc align.Service }

func (a alertAlign) ResolveService(ctx context.Context, _, externalID string) (string, bool) {
	ref, err := a.svc.ResolveService(ctx, align.ResolveReq{
		Source:     align.SourceAlertLabel,
		ExternalID: externalID,
	})
	if err != nil {
		return "", false
	}
	return ref.ServiceID, true
}

// alertHealth 把 health.Service 适配为 alert.HealthProbe。
type alertHealth struct{ svc health.Service }

// DegradedLevel 探针出错时返回 severe（fail-safe）：不关闭 severe 置信度封顶，
// 保守地强制低置信度，而不是假装一切正常。
func (h alertHealth) DegradedLevel(ctx context.Context) string {
	st, err := h.svc.GetPlatformState(ctx, health.GetStateReq{})
	if err != nil {
		return health.DegradedSevere
	}
	return st.DegradedLevel
}

// alertMask 把 mask.Masker 适配为 alert.Masker（默认规则，最高脱敏 fail-safe）。
type alertMask struct{ m mask.Masker }

func (m alertMask) MaskMap(ctx context.Context, in map[string]any) (map[string]any, error) {
	return m.m.Mask(ctx, in, mask.MaskRule{})
}

// alertAudit 把 audit.Service 适配为 alert.Auditor。
type alertAudit struct{ svc audit.Service }

func (a alertAudit) Record(ctx context.Context, who, what, target string) error {
	return a.svc.Record(ctx, audit.AuditEvent{
		Who:    who,
		What:   what,
		Target: target,
	})
}

// alertSender 把 imsender.Sender（投递 Message）适配为 alert.Sender
// （投递 alert.Dispatch）。投递时反查富化结论，经 RenderCard 拆出
// P0/P1 可广播字段渲染根因卡（P2/P3 绝不出现在群广播消息体）。
type alertSender struct {
	inner imsender.Sender
	store alert.Store
}

func (s alertSender) Send(ctx context.Context, d alert.Dispatch) error {
	content := s.renderCard(ctx, d)
	return s.inner.Send(ctx, imsender.Message{
		Title:   fmt.Sprintf("告警 %s", d.SourceFingerprint),
		Content: content,
	})
}

// renderCard 反查富化结论并渲染可广播部分；无结论时退化为摘要。
func (s alertSender) renderCard(ctx context.Context, d alert.Dispatch) string {
	if d.ConclusionID == nil {
		return fmt.Sprintf("告警 %s（severity=%d）已生成富化结论", d.SourceFingerprint, d.SeverityLevel)
	}
	e, ok := s.store.GetEnrichment(ctx, *d.ConclusionID)
	if !ok {
		return fmt.Sprintf("告警 %s（severity=%d）已生成富化结论", d.SourceFingerprint, d.SeverityLevel)
	}
	broadcast, _ := alert.RenderCard(e)

	var b strings.Builder
	fmt.Fprintf(&b, "告警 %s\n", d.SourceFingerprint)
	if rc, ok := broadcast["root_cause"]; ok && rc != nil {
		fmt.Fprintf(&b, "根因：%v\n", rc)
	}
	if conf, ok := broadcast["confidence"]; ok && conf != nil {
		fmt.Fprintf(&b, "置信度：%v\n", conf)
	}
	if ev, ok := broadcast["evidence"]; ok && ev != nil {
		fmt.Fprintf(&b, "证据：%v\n", ev)
	}
	if b.Len() == 0 {
		return fmt.Sprintf("告警 %s（severity=%d）已生成富化结论", d.SourceFingerprint, d.SeverityLevel)
	}
	return strings.TrimSpace(b.String())
}
