package service

import "context"

type deepseekToolsSlotOwnerKey struct{}

// 工具转发负责在上游读完后释放槽位，客户端取消不代表上游已停止工作。
func WithDeepseekToolsSlotOwner(ctx context.Context) context.Context {
	return context.WithValue(ctx, deepseekToolsSlotOwnerKey{}, true)
}

func HasDeepseekToolsSlotOwner(ctx context.Context) bool {
	return ctx != nil && ctx.Value(deepseekToolsSlotOwnerKey{}) == true
}
