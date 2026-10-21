//go:build unit

package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptrace"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/stretchr/testify/require"
)

type cpsCookieFallbackTransport struct {
	HTTPUpstream
	cookies []string
	proxies []string
}

func (u *cpsCookieFallbackTransport) Do(request *http.Request, proxy string, _ int64, _ int) (*http.Response, error) {
	lease := ApplyOpenAICPSCookieFromContext(request, proxy)
	defer lease.ReleaseOpenAICPSCookie()
	u.cookies = append(u.cookies, request.Header.Get("Cookie"))
	u.proxies = append(u.proxies, proxy)
	if len(u.cookies) == 1 {
		trace := httptrace.ContextClientTrace(request.Context())
		trace.GetConn(request.URL.Host)
		return nil, errors.New("connection refused")
	}
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("ok"))}, nil
}

func (u *cpsCookieFallbackTransport) DoWithTLS(request *http.Request, proxy string, id int64, count int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(request, proxy, id, count)
}

func TestOpenAICPSCookieUnsentProxyFallbackRetainsSeparateEgressJar(t *testing.T) {
	account := cpsCookieAccount(900101)
	account.Credentials["cookie"] = "cf_clearance=primary-only"
	account.Proxy = &Proxy{ID: 41, Protocol: "http", Host: "failed-egress", Port: 9000, Status: StatusActive, FallbackMode: FallbackModeDirect}
	upstream := &cpsCookieFallbackTransport{}
	svc := &OpenAIGatewayService{httpUpstream: upstream}
	ctx := WithOpenAICPSCookieContext(context.Background(), account, false)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, chatgptCodexURL, strings.NewReader("{}"))
	require.NoError(t, err)
	response, err := svc.doUpstreamWithProxyFallback(ctx, request, account, account.Proxy.URL())
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())
	require.Equal(t, []string{account.Proxy.URL(), ""}, upstream.proxies)
	require.Equal(t, []string{"cf_clearance=primary-only", ""}, upstream.cookies)
}
