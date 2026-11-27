package service

import (
	"errors"
	"net/http"
	"strings"
)

func (s *OpenAIGatewayService) doSIWCUpstream(request *http.Request, proxyURL string, account *Account) (*http.Response, error) {
	u := request.URL
	if u == nil || u.Scheme != "https" || u.Host != "api.openai.com" || u.Path != "/v1/responses" || u.RawQuery != "" || u.User != nil || u.Fragment != "" {
		return nil, errors.New("SIWC request must use the official Responses endpoint")
	}
	// 清除兼容适配器补入的 Cookie、Codex 票据等身份，只保留 SIWC 头。
	authorization := request.Header.Get("Authorization")
	applySIWCRequestHeaders(request)
	request.Host = ""
	request = request.WithContext(withOpenAIPluginBypass(request.Context()))
	resp, err := s.doUpstreamWithProxyFallback(request.Context(), request, account, proxyURL)
	if err == nil && resp != nil && resp.StatusCode == http.StatusUnauthorized && s.excelOAuthReauth != nil {
		var cache OpenAITokenCache
		if s.openAITokenProvider != nil {
			cache = s.openAITokenProvider.tokenCache
		}
		s.excelOAuthReauth.rejectSIWCAccessToken(request.Context(), account, strings.TrimPrefix(authorization, "Bearer "), cache)
	}
	if observeRandomProxyHTTPResult(request, account, s.accountRepo, resp, err) {
		err = &randomProxyReportedTransportError{err}
	}
	return resp, err
}
