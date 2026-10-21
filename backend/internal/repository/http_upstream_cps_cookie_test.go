package repository

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestRegionalFinalEgressCPSCookiesStayOnActualProxy(t *testing.T) {
	const proxyA, proxyB = "http://proxy-a.test:9000", "http://proxy-b.test:9000"
	account := &service.Account{ID: 702, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Credentials: map[string]any{"chatgpt_account_id": "workspace"}, Extra: map[string]any{service.OpenAICPSEnabledExtraKey: true}}
	svc := NewHTTPUpstream(regionalHTTPConfig(t, proxyA, "chatgpt.com")).(*httpUpstreamService)
	var aCookies, bCookies []string
	for proxy, capture := range map[string]*[]string{proxyA: &aCookies, proxyB: &bCookies} {
		entry, err := svc.getOrCreateClient(proxy, account.ID, 2)
		require.NoError(t, err)
		entry.client.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
			*capture = append(*capture, request.Header.Get("Cookie"))
			return &http.Response{StatusCode: 200, Header: http.Header{"Set-Cookie": {"cf_clearance=" + strings.TrimPrefix(proxy, "http://") + "; Secure; Path=/"}}, Body: io.NopCloser(strings.NewReader("ok")), Request: request}, nil
		})
	}
	ctx := service.WithOpenAICPSCookieContext(context.Background(), account, false)
	send := func(proxy string) {
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://chatgpt.com/backend-api/codex/responses", strings.NewReader("{}"))
		require.NoError(t, err)
		response, err := svc.Do(request, proxy, account.ID, 2)
		require.NoError(t, err)
		require.NoError(t, response.Body.Close())
	}
	send("")
	send("")
	send(proxyB)
	send(proxyB)
	send("")
	require.Equal(t, []string{"", "cf_clearance=proxy-a.test:9000", "cf_clearance=proxy-a.test:9000"}, aCookies)
	require.Equal(t, []string{"", "cf_clearance=proxy-b.test:9000"}, bCookies)
}

func TestExplicitFinalEgressCPSCookieHookPersistsAndBorrowedSkips(t *testing.T) {
	account := &service.Account{ID: 701, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Credentials: map[string]any{"chatgpt_account_id": "workspace"}, Extra: map[string]any{service.OpenAICPSEnabledExtraKey: true}}
	repo := &testCPSCookieRepository{}
	ctx := service.WithOpenAICPSCookieContext(context.Background(), account, false)
	ctx = service.WithOpenAICPSCookieRepository(ctx, repo)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://chatgpt.com/backend-api/codex/responses", nil)
	require.NoError(t, err)
	lease := applyCPSCookieForExplicitEgress(request, "http://proxy-a:9000")
	require.NotNil(t, lease)
	lease.ObserveOpenAICPSCookieHeaders(http.Header{"Set-Cookie": {"cf_clearance=proxy-a; Secure; Path=/"}})
	require.NoError(t, lease.PersistOpenAICPSCookies(ctx, nil))
	lease.ReleaseOpenAICPSCookie()
	require.Equal(t, 1, repo.writes)

	borrowedCtx := service.WithOpenAICPSCookieContext(context.Background(), account, true)
	borrowed, err := http.NewRequestWithContext(borrowedCtx, http.MethodPost, "https://chatgpt.com/backend-api/codex/responses", nil)
	require.NoError(t, err)
	borrowed.Header.Set("Cookie", "__oailb=source-route")
	require.Nil(t, applyCPSCookieForExplicitEgress(borrowed, "http://borrowed-proxy:9000"))
	require.Equal(t, "__oailb=source-route", borrowed.Header.Get("Cookie"))
}

type testCPSCookieRepository struct{ writes int }

func (r *testCPSCookieRepository) UpdateExtra(context.Context, int64, map[string]any) error {
	r.writes++
	return nil
}
