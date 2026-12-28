package antiad

import (
	"context"
	"fmt"
	"slices"

	"menshen/internal/core"
	"menshen/internal/upstream"
)

// ListUpstreamModels 向上游查询可用模型 ID 列表。
func ListUpstreamModels(ctx context.Context, sh *core.Shared, upstreamID int64) ([]string, error) {
	var up *upstream.Upstream
	for _, u := range sh.Cache.Snap().Upstreams {
		if u.ID == upstreamID {
			up = u
			break
		}
	}
	if up == nil {
		return nil, ErrUpstreamNotFound
	}
	return upstream.ListModels(ctx, sh.AIClient, up)
}

// VerifyUpstreamModel 确认模型 ID 确实存在于上游返回的模型列表中。
//
// 新增模型的所有入口都必须走这里，避免手输的模型 ID 与上游不一致。
func VerifyUpstreamModel(ctx context.Context, sh *core.Shared, upstreamName, modelID string) error {
	var up *upstream.Upstream
	for _, u := range sh.Cache.Snap().Upstreams {
		if u.Name == upstreamName {
			up = u
			break
		}
	}
	if up == nil {
		return fmt.Errorf("上游 %s 不存在", upstreamName)
	}
	models, err := upstream.ListModels(ctx, sh.AIClient, up)
	if err != nil {
		return core.Bad("无法从上游 %s 获取模型列表：%v", upstreamName, err)
	}
	if !slices.Contains(models, modelID) {
		return core.Bad("模型 %s 不在上游 %s 当前可用的模型列表中", modelID, upstreamName)
	}
	return nil
}
