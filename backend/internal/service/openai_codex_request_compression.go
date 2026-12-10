package service

import "context"

type codexAccountRequestCompressionKey struct{}

func (a *Account) IsCodexRequestCompressionEnabled() bool {
	if a == nil || a.Platform != PlatformOpenAI || (a.Type != AccountTypeOAuth && a.Type != AccountTypeSetupToken) {
		return false
	}
	enabled, _ := a.Extra["codex_request_compression"].(bool)
	return enabled
}

func WithCodexAccountRequestCompression(ctx context.Context, account *Account) context.Context {
	return context.WithValue(ctx, codexAccountRequestCompressionKey{}, account.IsCodexRequestCompressionEnabled())
}

// A missing decision identifies legacy callers that use the gateway-wide default.
func CodexAccountRequestCompression(ctx context.Context) (enabled, configured bool) {
	if ctx == nil {
		return false, false
	}
	enabled, configured = ctx.Value(codexAccountRequestCompressionKey{}).(bool)
	return enabled, configured
}
