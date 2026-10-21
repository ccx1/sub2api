package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOpenAICPSSchedulingUsesRawModelForBorrowedExit(t *testing.T) {
	for _, test := range []struct {
		request string
		mapped  string
		borrow  bool
	}{
		{"gpt-5.5", "gpt-6-astra", false},
		{"gpt-6-astra", "gpt-5.5", true},
	} {
		t.Run(test.request, func(t *testing.T) {
			svc, repo, account := astraSchedulingProxyFixture()
			account.Extra[OpenAICPSEnabledExtraKey] = true
			account.Extra[OpenAICPSTicketEnabledExtraKey] = true
			account.Credentials = map[string]any{"model_mapping": map[string]any{test.request: test.mapped}}
			repo.proxy = &Proxy{ID: 8, Protocol: "http", Host: "own-exit", Port: 8888, Status: StatusActive}
			ctx := withAstraSchedulingProxyRequest(t.Context(), test.request, true)
			selected, err := svc.hydrateSelectedAccount(ctx, account)
			require.NoError(t, err)
			require.Equal(t, test.borrow, selected.astraBorrowingRequired)
			require.Equal(t, test.request, resolveOpenAIAccountUpstreamModelForRequest(account, test.request, false))
			if test.borrow {
				require.Zero(t, repo.calls)
				require.Nil(t, selected.Proxy)
			} else {
				require.Equal(t, 1, repo.calls)
				require.Equal(t, "http://own-exit:8888", selected.Proxy.URL())
			}
			require.Empty(t, repo.disabled)
		})
	}
}
