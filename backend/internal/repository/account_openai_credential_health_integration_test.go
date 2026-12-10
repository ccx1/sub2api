//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestOpenAICredentialHealthPostgresSnapshotBarrier(t *testing.T) {
	for _, change := range []string{"none", "credentials", "manual_pause", "new_error", "new_proxy"} {
		t.Run(change, func(t *testing.T) {
			ctx := context.Background()
			tx := testEntTx(t)
			cache := &schedulerCacheRecorder{}
			repo := newAccountRepositoryWithSQL(tx.Client(), tx, cache)
			a := mustCreateAccount(t, tx.Client(), &service.Account{Name: "credential-health", Platform: service.PlatformOpenAI,
				Type: service.AccountTypeOAuth, Credentials: map[string]any{"access_token": "fixture-old", "refresh_token": "fixture-refresh"}})
			require.NoError(t, repo.SetSchedulable(ctx, a.ID, true))
			a, err := repo.GetByID(ctx, a.ID)
			require.NoError(t, err)
			switch change {
			case "credentials":
				require.NoError(t, repo.UpdateCredentials(ctx, a.ID, map[string]any{"access_token": "fixture-new"}))
			case "manual_pause":
				require.NoError(t, repo.SetSchedulable(ctx, a.ID, false))
			case "new_error":
				require.NoError(t, repo.SetError(ctx, a.ID, "newer error"))
			case "new_proxy":
				proxy := mustCreateProxy(t, tx.Client(), &service.Proxy{Name: "new-proxy"})
				require.NoError(t, tx.Client().Account.UpdateOneID(a.ID).SetProxyID(proxy.ID).Exec(ctx))
			}
			expected, err := repo.GetByID(ctx, a.ID)
			require.NoError(t, err)
			publications := len(cache.setAccounts)
			applied, err := repo.SetOpenAICredentialHealthIfUnchanged(ctx, a, service.OpenAICredentialHealthMutation{Cooldown: time.Minute, Message: "old refusal"})
			require.NoError(t, err)
			require.Equal(t, change == "none", applied)
			current, err := repo.GetByID(ctx, a.ID)
			require.NoError(t, err)
			require.Equal(t, expected.Credentials, current.Credentials)
			require.Equal(t, expected.ProxyID, current.ProxyID)
			require.Equal(t, expected.Schedulable, current.Schedulable)
			if applied {
				require.NotNil(t, current.TempUnschedulableUntil)
				require.Contains(t, current.TempUnschedulableReason, "old refusal")
				require.Len(t, cache.setAccounts, publications+1)
			} else {
				require.Equal(t, expected.Status, current.Status)
				require.Equal(t, expected.ErrorMessage, current.ErrorMessage)
				require.Len(t, cache.setAccounts, publications)
			}
		})
	}
}

func TestOpenAICredentialCooldownPostgresClearSnapshotBarrier(t *testing.T) {
	for _, change := range []string{"none", "credentials", "manual_pause", "new_cooldown"} {
		t.Run(change, func(t *testing.T) {
			ctx := context.Background()
			tx := testEntTx(t)
			cache := &schedulerCacheRecorder{}
			repo := newAccountRepositoryWithSQL(tx.Client(), tx, cache)
			a := mustCreateAccount(t, tx.Client(), &service.Account{Name: "credential-recovery", Platform: service.PlatformOpenAI,
				Type: service.AccountTypeOAuth, Credentials: map[string]any{"access_token": "fixture"}})
			require.NoError(t, repo.SetSchedulable(ctx, a.ID, true))
			require.NoError(t, repo.SetTempUnschedulable(ctx, a.ID, time.Now().Add(time.Hour), "Authentication failed (401): fixture"))
			validated, err := repo.GetByID(ctx, a.ID)
			require.NoError(t, err)
			switch change {
			case "credentials":
				require.NoError(t, repo.UpdateCredentials(ctx, a.ID, map[string]any{"access_token": "newer"}))
			case "manual_pause":
				require.NoError(t, repo.SetSchedulable(ctx, a.ID, false))
			case "new_cooldown":
				require.NoError(t, repo.SetTempUnschedulable(ctx, a.ID, time.Now().Add(2*time.Hour), "newer rejection"))
			}
			expected, err := repo.GetByID(ctx, a.ID)
			require.NoError(t, err)
			publications := len(cache.setAccounts)
			applied, err := repo.ClearOpenAICredentialCooldownIfUnchanged(ctx, validated)
			require.NoError(t, err)
			require.Equal(t, change == "none", applied)
			current, err := repo.GetByID(ctx, a.ID)
			require.NoError(t, err)
			require.Equal(t, expected.Schedulable, current.Schedulable)
			require.Equal(t, expected.Credentials, current.Credentials)
			if applied {
				require.Nil(t, current.TempUnschedulableUntil)
				require.Len(t, cache.setAccounts, publications+1)
			} else {
				require.Equal(t, expected.TempUnschedulableUntil, current.TempUnschedulableUntil)
				require.Equal(t, expected.TempUnschedulableReason, current.TempUnschedulableReason)
				require.Len(t, cache.setAccounts, publications)
			}
		})
	}
}
