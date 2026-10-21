package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

const openAICPSCookieErrorSampleLimit = 8 << 10

// CompleteOpenAICPSCookieResponse 在实际出口观察响应。错误正文按调用方的读取
// 顺序采样，不预读或吞掉字节，成功响应和 SSE 首输出不增加等待。
func CompleteOpenAICPSCookieResponse(ctx context.Context, lease *OpenAICPSCookieLease, response *http.Response) {
	if lease == nil {
		return
	}
	if response == nil {
		lease.ReleaseOpenAICPSCookie()
		return
	}
	lease.complete.Do(func() {
		lease.ObserveOpenAICPSCookieHeaders(response.Header)
		if !openAICPSCookieCloudflareChallenge(response.StatusCode, response.Header, nil) && (response.StatusCode == http.StatusForbidden || response.StatusCode == http.StatusNotFound) {
			if response.Body != nil {
				response.Body = &openAICPSCookieResponseBody{ReadCloser: response.Body, ctx: ctx, lease: lease, status: response.StatusCode, headers: response.Header.Clone()}
				return
			}
		}
		lease.observeCookieOutcome(response.StatusCode, response.Header, nil, response.Body == nil, time.Now())
		lease.finishCookieResponse(ctx)
	})
}

type openAICPSCookieResponseBody struct {
	io.ReadCloser
	ctx     context.Context
	lease   *OpenAICPSCookieLease
	status  int
	headers http.Header
	sample  []byte
	mu      sync.Mutex
	done    sync.Once
}

func (b *openAICPSCookieResponseBody) Read(data []byte) (int, error) {
	n, err := b.ReadCloser.Read(data)
	b.mu.Lock()
	defer b.mu.Unlock()
	remaining := openAICPSCookieErrorSampleLimit - len(b.sample)
	if len(b.sample) < openAICPSCookieErrorSampleLimit {
		b.sample = append(b.sample, data[:min(n, remaining)]...)
	}
	if err != nil || len(b.sample) >= openAICPSCookieErrorSampleLimit || openAICPSCookieCloudflareChallenge(b.status, b.headers, b.sample) {
		b.finish(err == io.EOF && n <= remaining)
	}
	return n, err
}

func (b *openAICPSCookieResponseBody) Close() error {
	err := b.ReadCloser.Close()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.finish(false)
	return err
}

func (b *openAICPSCookieResponseBody) finish(complete bool) {
	b.done.Do(func() {
		b.lease.observeCookieOutcome(b.status, b.headers, b.sample, complete, time.Now())
		b.lease.finishCookieResponse(b.ctx)
	})
}

func openAICPSCookieCloudflareChallenge(status int, headers http.Header, body []byte) bool {
	if status != http.StatusForbidden {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(headers.Get("Cf-Mitigated")), "challenge") {
		return true
	}
	lower := strings.ToLower(string(body))
	for _, marker := range []string{"cf-mitigated", "cf-chl-bypass", "_cf_chl", "cf_chl", "attention required", "just a moment"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}
