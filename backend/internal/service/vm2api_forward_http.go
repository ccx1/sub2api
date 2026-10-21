package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

var ErrVM2APIDirectExecution = errors.New("VM 托管账号不允许本地 OAuth、票据或直连执行")

// 内部传输不使用账号的官方出口代理、TLS 指纹，也不允许重定向泄漏专属 Key。
// 建连单独限时，vm2api 宕机或网络不通时尽快失败并触发短冷却，而不是等系统 TCP 超时。
var vm2apiInferenceHTTPClient = &http.Client{
	Timeout: 10 * time.Minute,
	Transport: &http.Transport{
		DialContext:  (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		MaxIdleConns: 128, MaxIdleConnsPerHost: 32,
		IdleConnTimeout: 90 * time.Second, ResponseHeaderTimeout: 120 * time.Second,
	},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (s *VM2APIService) forwardInference(ctx context.Context, account *Account, endpoint string, body []byte, headers http.Header) (*http.Response, error) {
	if s == nil {
		return nil, errors.New("VM 托管服务未配置")
	}
	resolved, err := s.ResolveAccount(ctx, account)
	if err != nil {
		return nil, err
	}
	request, err := vm2apiInferenceRequest(ctx, resolved, endpoint, body, headers)
	if err != nil {
		return nil, err
	}
	response, err := vm2apiInferenceHTTPClient.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// 不携带地址、响应体或凭证向用户传播 transport error，只保留是否连不上的判断。
		return nil, newVM2APIInferenceTransportError(err)
	}
	return response, nil
}

func vm2apiInferenceRequest(ctx context.Context, resolved *VM2APIResolvedAccount, endpoint string, body []byte, headers http.Header) (*http.Request, error) {
	if resolved == nil || strings.TrimSpace(resolved.APIKey) == "" || strings.TrimSpace(resolved.VMID) == "" {
		return nil, errors.New("VM 专属密钥或绑定缺失")
	}
	base, err := url.Parse(strings.TrimRight(resolved.BaseURL, "/"))
	if err != nil || base.Host == "" || (base.Scheme != "http" && base.Scheme != "https") || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return nil, errors.New("VM 托管服务地址无效")
	}
	if endpoint != "/v1/messages" && endpoint != "/v1/responses" {
		return nil, fmt.Errorf("VM 不支持执行接口 %s", endpoint)
	}
	base.Path = strings.TrimSuffix(strings.TrimRight(base.Path, "/"), "/v1") + endpoint
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, base.String(), bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("VM 请求创建失败")
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+resolved.APIKey)
	// 只传协议信息，绝不继承用户 Key、OAuth、Cookie 或打票 Header。
	for _, name := range []string{"Anthropic-Version", "Anthropic-Beta", "X-Request-Id"} {
		if value := headers.Get(name); value != "" {
			request.Header.Set(name, value)
		}
	}
	if endpoint == "/v1/messages" && request.Header.Get("Anthropic-Version") == "" {
		request.Header.Set("Anthropic-Version", "2023-06-01")
	}
	return request, nil
}

func vm2apiClientHeaders(c *gin.Context) http.Header {
	if c == nil || c.Request == nil {
		return http.Header{}
	}
	return c.Request.Header
}
