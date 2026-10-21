package service

import (
	"context"
	"net/http"
)

// 观察原始握手响应，避免 coder/websocket 的 1 KiB 错误正文副本把截断
// 或读取失败误当作完整空 404。101 的升级 Body 保持原始接口。
func openAICPSCookieHandshakeClient(ctx context.Context, client *http.Client, lease *OpenAICPSCookieLease) *http.Client {
	if lease == nil {
		return client
	}
	if client == nil {
		client = http.DefaultClient
	}
	clone := *client
	transport := clone.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	clone.Transport = &openAICPSCookieHandshakeTransport{ctx: ctx, base: transport, lease: lease}
	return &clone
}

type openAICPSCookieHandshakeTransport struct {
	ctx   context.Context
	base  http.RoundTripper
	lease *OpenAICPSCookieLease
}

func (t *openAICPSCookieHandshakeTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	response, err := t.base.RoundTrip(request)
	if response != nil {
		CompleteOpenAICPSCookieResponse(t.ctx, t.lease, response)
	}
	return response, err
}
