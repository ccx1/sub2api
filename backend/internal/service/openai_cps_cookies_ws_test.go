package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type cpsCookieWSRoundTripper func(*http.Request) (*http.Response, error)

func (f cpsCookieWSRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestOpenAICPSCookieNativeWSHandshakeRecoversAndKeepsErrorBody(t *testing.T) {
	const proxy = "http://cps-cookie-ws.test:9000"
	for index, test := range []struct {
		name   string
		status int
		body   string
		retain bool
	}{
		{"challenge", 403, "<html>Just a moment</html>", false},
		{"empty path block", 404, "", false},
		{"truncated whitespace", 404, strings.Repeat(" ", 2048), true},
	} {
		t.Run(test.name, func(t *testing.T) {
			account := cpsCookieAccount(int64(910100 + index))
			account.Credentials["cookie"] = "cf_clearance=existing"
			ctx := WithOpenAICPSCookieContext(context.Background(), account, false)
			dialer := newDefaultOpenAIWSClientDialer().(*coderOpenAIWSClientDialer)
			dialer.proxyClients[proxy] = &openAIWSProxyClientEntry{lastUsedUnixNano: time.Now().UnixNano(), client: &http.Client{Transport: cpsCookieWSRoundTripper(func(request *http.Request) (*http.Response, error) {
				require.Equal(t, "cf_clearance=existing", request.Header.Get("Cookie"))
				return &http.Response{StatusCode: test.status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(test.body)), Request: request}, nil
			})}}
			identity := cpsCookieRequest(t, "wss://chatgpt.com/backend-api/codex/responses").Header
			_, status, _, err := dialer.Dial(ctx, "wss://chatgpt.com/backend-api/codex/responses", identity, proxy)
			require.Error(t, err)
			require.Equal(t, test.status, status)
			var handshake *openAIWSHandshakeError
			require.True(t, errors.As(err, &handshake))
			require.Equal(t, test.body[:min(len(test.body), 1024)], string(handshake.Body))
			next := cpsCookieRequest(t, "wss://chatgpt.com/backend-api/codex/responses").WithContext(ctx)
			lease := ApplyOpenAICPSCookieFromContext(next, proxy)
			defer lease.release()
			scope := lease.account.state.Scopes[0]
			if test.retain {
				require.Equal(t, "cf_clearance=existing", next.Header.Get("Cookie"))
			} else if test.status == 404 {
				require.Empty(t, next.Header.Get("Cookie"))
			} else {
				require.WithinDuration(t, time.Now().Add(10*time.Second), scope.Cookies[0].ExpiresAt, time.Second)
			}
		})
	}
}

func TestOpenAICPSCookieBorrowedHandshakeCannotRecoverOrdinaryJar(t *testing.T) {
	account := cpsCookieAccount(910103)
	ordinary := cpsCookieRequest(t, chatgptCodexURL)
	lease := ApplyOpenAICPSCookie(account, ordinary, "proxy", false)
	lease.observe(http.Header{"Set-Cookie": {"cf_clearance=ordinary; Secure; Path=/"}})
	lease.release()
	ctx := WithOpenAICPSCookieContext(context.Background(), account, true)
	borrowed := cpsCookieRequest(t, chatgptCodexURL).WithContext(ctx)
	borrowed.Header.Set("Cookie", "__oailb=source")
	borrowedLease := ApplyOpenAICPSCookieFromContext(borrowed, "proxy")
	require.Nil(t, borrowedLease)
	response := &http.Response{StatusCode: 404, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(""))}
	CompleteOpenAICPSCookieResponse(ctx, borrowedLease, response)
	require.Equal(t, "__oailb=source", borrowed.Header.Get("Cookie"))
	next := cpsCookieRequest(t, chatgptCodexURL)
	final := ApplyOpenAICPSCookie(account, next, "proxy", false)
	defer final.release()
	require.Equal(t, "cf_clearance=ordinary", next.Header.Get("Cookie"))
}
