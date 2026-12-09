package mask

import "context"

// Masker 定义脱敏契约：防明文直出，非防脑补。
//
// 安全边界说明（方案 8.1.4 安全底线一）：脱敏是输出端二次校验，防止
// 明文凭据直接流出；它不承诺对抗"上下文脑补式"的敏感信息重构。
type Masker interface {
	// Mask 依据规则对数据做脱敏，返回脱敏后的数据。
	Mask(ctx context.Context, in map[string]any, rule MaskRule) (map[string]any, error)
}
