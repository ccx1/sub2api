//go:build unit

package admin

import (
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestOpenAIResetQuota_PreservesCodexTicketSwitch(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		name := "disabled"
		if enabled {
			name = "enabled"
		}
		t.Run(name, func(t *testing.T) {
			quota := successfulOpenAIQuotaWorkflowStub()
			adminService := recoveredAccountStub()
			adminService.account.Extra = map[string]any{service.OpenAICodexTicketEnabledExtraKey: enabled}
			handler := &OpenAIOAuthHandler{
				adminService: adminService, quotaService: quota,
				rateLimitService: &openAIAccountStateRecovererStub{},
			}

			status, envelope := performOpenAIQuotaResetRequest(t, handler)

			require.Equal(t, http.StatusOK, status)
			require.True(t, envelope.Data.AccountStateRecovered)
			require.True(t, envelope.Data.CacheRefreshed)
			require.NotNil(t, envelope.Data.Account)
			require.NotNil(t, envelope.Data.Account.CodexTicketEnabled)
			require.Equal(t, enabled, *envelope.Data.Account.CodexTicketEnabled)
			require.Equal(t, enabled, adminService.account.Extra[service.OpenAICodexTicketEnabledExtraKey])
			require.False(t, envelope.Data.Account.Schedulable)
			require.Equal(t, 1, quota.resetCalls)
		})
	}
}
