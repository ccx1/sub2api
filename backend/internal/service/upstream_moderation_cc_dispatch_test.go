//go:build unit

package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestCCDispatchChecksSelectedAccountModerationBeforeProviderWrite(t *testing.T) {
	for _, blocked := range []bool{false, true} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
		account := &Account{ID: 77, Platform: PlatformMistral, Type: AccountTypeAPIKey}
		denied := &UpstreamModerationDeniedError{Message: "fixture rejection"}
		calls := 0
		c.Set(upstreamModerationGateKey, upstreamModerationGate(func(_ context.Context, selected *Account) error {
			calls++
			require.Equal(t, account.ID, selected.ID)
			if blocked {
				return denied
			}
			return nil
		}))
		upstream := &httpUpstreamRecorder{resp: &http.Response{StatusCode: 200, Header: http.Header{}, Body: http.NoBody}}
		svc := &OpenAIGatewayService{cfg: deepSeekChatFallbackTestConfig(), httpUpstream: upstream}
		_, err := svc.sendCCUpstreamRequest(t.Context(), c, account, "https://api.mistral.ai/v1/chat/completions", []byte(`{"model":"mistral-small-latest","messages":[{"role":"user","content":"hello"}]}`), false, "fixture-key", "", "")
		require.Equal(t, 1, calls)
		if blocked {
			require.ErrorIs(t, err, denied)
			require.Nil(t, upstream.lastReq)
		} else {
			require.NoError(t, err)
			require.Equal(t, "Bearer fixture-key", upstream.lastReq.Header.Get("Authorization"))
		}
	}
}
