package service

import "context"

// 复用业务请求的代理选择；随机代理仅修改请求副本，空池不直连。
func (s *OpenAIOAuthReauthService) reauthAccountProxyURL(ctx context.Context, account *Account) (string, error) {
	request := *account
	source := s.proxySource
	if source == nil {
		source = s.accounts
	}
	if err := ResolveRandomProxyFromSource(ctx, &request, source); err != nil {
		_ = DisableRandomProxyAccountOnUnavailable(ctx, &request, source, err)
		return "", err
	}
	return s.reauthProxyURL(ctx, request.ProxyID)
}
