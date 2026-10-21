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

func TestCPSCookieEmpty404RecoveryThroughExplicitAndRegionalHTTP(t *testing.T) {
	const proxy = "http://cps-recovery.test:9000"
	for index, regional := range []bool{false, true} {
		t.Run(map[bool]string{false: "explicit", true: "regional"}[regional], func(t *testing.T) {
			account := &service.Account{ID: int64(910200 + index), Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Credentials: map[string]any{"chatgpt_account_id": "workspace", "cookie": "cf_clearance=existing"}, Extra: map[string]any{service.OpenAICPSEnabledExtraKey: true}}
			svc := NewHTTPUpstream(regionalHTTPConfig(t, proxy, "chatgpt.com")).(*httpUpstreamService)
			entry, err := svc.getOrCreateClient(proxy, account.ID, 2)
			require.NoError(t, err)
			var cookies []string
			entry.client.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
				cookies = append(cookies, request.Header.Get("Cookie"))
				return &http.Response{StatusCode: 404, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: request}, nil
			})
			ctx := service.WithOpenAICPSCookieContext(context.Background(), account, false)
			selected := proxy
			if regional {
				selected = ""
			}
			for range 2 {
				request, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://chatgpt.com/backend-api/codex/responses", strings.NewReader("{}"))
				require.NoError(t, err)
				response, err := svc.Do(request, selected, account.ID, 2)
				require.NoError(t, err)
				body, err := io.ReadAll(response.Body)
				require.NoError(t, err)
				require.Empty(t, body)
				require.NoError(t, response.Body.Close())
			}
			require.Equal(t, []string{"cf_clearance=existing", ""}, cookies)
		})
	}
}
