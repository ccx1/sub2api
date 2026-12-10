package service

import "context"

type upstreamCostGuardBulkWriteKey struct{}

// 批量配置是明确的策略修改；后台普通快照保存不能带来同样的权限。
func WithUpstreamCostGuardBulkWrite(ctx context.Context) context.Context {
	return context.WithValue(ctx, upstreamCostGuardBulkWriteKey{}, true)
}

func UpstreamCostGuardBulkWriteAllowed(ctx context.Context) bool {
	allowed, _ := ctx.Value(upstreamCostGuardBulkWriteKey{}).(bool)
	return allowed
}
