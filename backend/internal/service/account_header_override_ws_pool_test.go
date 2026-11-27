//go:build unit

package service

import (
	"context"
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestOpenAIWSConnPoolSeparatesActualReportedIdentities(t *testing.T) {
	for _, maxConns := range []int{1, 3} {
		t.Run(string(rune('0'+maxConns)), func(t *testing.T) {
			cfg := &config.Config{}
			cfg.Gateway.OpenAIWS.MaxConnsPerAccount = maxConns
			cfg.Gateway.OpenAIWS.MaxIdlePerAccount = maxConns
			pool := newOpenAIWSConnPool(cfg)
			defer pool.Close()
			dialer := &openAIWSCountingDialer{}
			pool.setClientDialerForTest(dialer)
			account := headerOverrideVarsAccount(PlatformOpenAI, AccountTypeAPIKey,
				map[string]any{"x-reported-user": "{{user_id}}"})
			acquire := func(userID int64) *openAIWSConnLease {
				ctx := WithHeaderOverrideRequestScope(context.Background(), userID, 31, nil)
				headers := http.Header{}
				account.ApplyHeaderOverrides(withHeaderOverrideConnectionScope(ctx), headers)
				lease, err := pool.Acquire(ctx, openAIWSAcquireRequest{
					Account: account, WSURL: "wss://example.com/v1/responses", Headers: headers,
				})
				require.NoError(t, err)
				return lease
			}
			first := acquire(7)
			firstID := first.ConnID()
			first.Release()
			same := acquire(7)
			require.True(t, same.Reused())
			require.Equal(t, firstID, same.ConnID())
			same.Release()
			different := acquire(8)
			require.False(t, different.Reused())
			require.NotEqual(t, firstID, different.ConnID())
			different.Release()
			require.Equal(t, 2, dialer.DialCount())
		})
	}
}
