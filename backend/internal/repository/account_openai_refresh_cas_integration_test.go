//go:build integration

package repository

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestOpenAIRefreshCASPreservesConcurrentAccountState(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	repo := newAccountRepositoryWithSQL(client, integrationDB, nil)
	for _, scenario := range []string{"manual_pause", "reauthorized", "vm_execution"} {
		t.Run(scenario, func(t *testing.T) {
			account := mustCreateAccount(t, client, &service.Account{
				Name: "openai-refresh-cas-" + scenario, Platform: service.PlatformOpenAI,
				Type: service.AccountTypeOAuth, Credentials: map[string]any{
					"access_token": "attempted-access", "refresh_token": "attempted-refresh", "_token_version": 1,
				}, Extra: map[string]any{"quota_used": 7},
			})
			t.Cleanup(func() {
				_, err := integrationDB.ExecContext(ctx, "DELETE FROM scheduler_outbox WHERE account_id = $1", account.ID)
				require.NoError(t, err)
				_, err = integrationDB.ExecContext(ctx, "DELETE FROM accounts WHERE id = $1", account.ID)
				require.NoError(t, err)
			})
			observed, err := repo.GetByID(ctx, account.ID)
			require.NoError(t, err)
			prepareOpenAIRefreshCASConcurrentState(t, scenario, account.ID)
			_, err = integrationDB.ExecContext(ctx, "DELETE FROM scheduler_outbox WHERE account_id = $1", account.ID)
			require.NoError(t, err)
			applied, err := repo.UpdateOpenAIOAuthCredentialsIfUnchanged(ctx, account.ID,
				observed.Credentials, observed.ProxyID, map[string]any{
					"access_token": "rotated-access", "refresh_token": "rotated-refresh", "_token_version": 2,
				})
			require.NoError(t, err)
			require.Equal(t, scenario == "manual_pause", applied)
			got, err := repo.GetByID(ctx, account.ID)
			require.NoError(t, err)
			if scenario == "manual_pause" {
				require.Equal(t, service.StatusDisabled, got.Status)
				require.False(t, got.Schedulable)
				require.Equal(t, "rotated-refresh", got.GetOpenAIRefreshToken())
			} else {
				require.NotEqual(t, "rotated-refresh", got.GetOpenAIRefreshToken())
			}
			var outbox int
			require.NoError(t, integrationDB.QueryRowContext(ctx,
				"SELECT count(*) FROM scheduler_outbox WHERE account_id = $1", account.ID).Scan(&outbox))
			require.Equal(t, boolInt(applied), outbox)
		})
	}
}

func prepareOpenAIRefreshCASConcurrentState(t *testing.T, scenario string, accountID int64) {
	t.Helper()
	query := "UPDATE accounts SET status = 'disabled', schedulable = false WHERE id = $1"
	if scenario == "reauthorized" {
		query = `UPDATE accounts SET credentials = '{"access_token":"reauthorized-access","refresh_token":"reauthorized-refresh","_token_version":3}'::jsonb WHERE id = $1`
	} else if scenario == "vm_execution" {
		query = `UPDATE accounts SET extra = extra || '{"execution_mode":"vm2api"}'::jsonb WHERE id = $1`
	}
	_, err := integrationDB.ExecContext(context.Background(), query, accountID)
	require.NoError(t, err)
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
