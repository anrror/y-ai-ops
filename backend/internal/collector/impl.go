package collector

import (
	"context"
	"errors"

	"aiops/internal/mask"
)

var (
	// ErrInvalidSourceType 表示 SourceType 不在已知集合内。
	ErrInvalidSourceType = errors.New("collector: invalid source type")
	// ErrEmptyAssetID 表示 AssetID 为空。
	ErrEmptyAssetID = errors.New("collector: asset id is empty")
)

// knownSourceTypes 归一化源类型白名单（model.go Source* 常量）。
var knownSourceTypes = map[string]struct{}{
	SourceK8sDeployment: {},
	SourceK8sPod:        {},
	SourceK8sEvent:      {},
	SourceNacosConfig:   {},
	SourceConsulKV:      {},
	SourceConfigMap:     {},
	SourceGitRepo:       {},
	SourceLog:           {},
	SourceMetric:        {},
	SourceTrace:         {},
}

// Impl 实现 Service（方案 8.1.5）。
type Impl struct {
	masker mask.Masker
	store  Store
}

var _ Service = (*Impl)(nil)

// New 装配 Service。masker 为 nil 时用内置默认脱敏器兜底（fail-safe，绝不明文入库）。
func New(masker mask.Masker, store Store) Service {
	if masker == nil {
		masker = mask.New()
	}
	return &Impl{masker: masker, store: store}
}

// Ingest 归一化写入（幂等，去重逻辑在 Store 内按源类型区分）。
func (i *Impl) Ingest(ctx context.Context, rec NormalizedRecord) (Ack, error) {
	if _, ok := knownSourceTypes[rec.SourceType]; !ok {
		return Ack{}, ErrInvalidSourceType
	}
	if rec.AssetID == "" {
		return Ack{}, ErrEmptyAssetID
	}

	if i.masker != nil {
		masked, err := i.masker.Mask(ctx, rec.Data, mask.MaskRule{SourceType: rec.SourceType})
		if err != nil {
			return Ack{}, err
		}
		rec.Data = masked
	}

	if _, err := i.store.Ingest(ctx, rec); err != nil {
		return Ack{}, err
	}
	return Ack{OK: true}, nil
}

// UpdateFreshness 上报各源 last-successful-collect 时刻。
func (i *Impl) UpdateFreshness(ctx context.Context, req FreshnessReq) (Ack, error) {
	if err := i.store.UpdateFreshness(ctx, req.SourceType, req.LastSuccessfulCollect); err != nil {
		return Ack{}, err
	}
	return Ack{OK: true}, nil
}
