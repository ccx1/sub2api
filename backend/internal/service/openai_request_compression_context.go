package service

import "context"

type openAICodexHTTPRequestContextKey struct{}

func WithOpenAICodexHTTPRequest(ctx context.Context) context.Context {
	return context.WithValue(ctx, openAICodexHTTPRequestContextKey{}, true)
}

func IsOpenAICodexHTTPRequest(ctx context.Context) bool {
	return ctx != nil && ctx.Value(openAICodexHTTPRequestContextKey{}) == true
}

// 采票、受保护历史和特殊执行器保留既有发送证明，不能由通用压缩改变字节。
func UpstreamCompressionRequiresPlainBody(ctx context.Context) bool {
	profile := HTTPUpstreamProfileFromContext(ctx)
	return profile == HTTPUpstreamProfileExcelBPS || profile == HTTPUpstreamProfileOpenAIHarvest ||
		IsCodexTicketProbeRequest(ctx) || IsOpenAICodexStateProbeRequest(ctx) ||
		AstraManagedTicketFromContext(ctx) || OpenAIAgentRecoveryNoReplay(ctx) || openAIAgentRecoveryBound(ctx)
}
