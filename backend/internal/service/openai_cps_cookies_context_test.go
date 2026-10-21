package service

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOpenAICPSCookieContextPreservesLateBorrowedPinAndNormalMode(t *testing.T) {
	account := cpsCookieAccount(900001)
	ctx := WithOpenAICPSCookieContext(context.Background(), account, false)
	ctx = WithOpenAICPSCookieBorrowed(ctx)
	request := cpsCookieRequest(t, chatgptCodexURL).WithContext(ctx)
	request.Header.Set("Cookie", "__oailb=late-pin")
	require.Nil(t, ApplyOpenAICPSCookieFromContext(request, "source-egress"))
	require.Equal(t, "__oailb=late-pin", request.Header.Get("Cookie"))
	account.Extra[OpenAICPSEnabledExtraKey] = false
	normal := WithOpenAICPSCookieContext(context.Background(), account, false)
	request = cpsCookieRequest(t, chatgptCodexURL).WithContext(normal)
	request.Header.Set("Cookie", "normal=original")
	require.Nil(t, ApplyOpenAICPSCookieFromContext(request, "proxy"))
	require.Equal(t, "normal=original", request.Header.Get("Cookie"))
}

func TestOpenAICPSCookiePublicNativeWSHelpers(t *testing.T) {
	account := cpsCookieAccount(900002)
	request := cpsCookieRequest(t, "wss://chatgpt.com/backend-api/codex/responses")
	first := ApplyOpenAICPSCookieHeaders(account, request.Header, request.URL, "proxy", false)
	require.NotNil(t, first)
	changed, rejected := first.ObserveOpenAICPSCookieHeaders(http.Header{"Set-Cookie": {"cf_clearance=ws-cookie; Secure; Path=/"}})
	require.True(t, changed)
	require.Zero(t, rejected)
	first.ReleaseOpenAICPSCookie()
	first.ReleaseOpenAICPSCookie()
	next := cpsCookieRequest(t, "wss://chatgpt.com/backend-api/codex/responses")
	second := ApplyOpenAICPSCookieHeaders(account, next.Header, next.URL, "proxy", false)
	defer second.ReleaseOpenAICPSCookie()
	require.Equal(t, "cf_clearance=ws-cookie", next.Header.Get("Cookie"))
	response := &http.Response{Header: http.Header{"Set-Cookie": {"cf_clearance=; Secure; Path=/; Max-Age=0"}}}
	changed, rejected = second.ObserveOpenAICPSCookieResponse(response)
	require.True(t, changed)
	require.Zero(t, rejected)
}
