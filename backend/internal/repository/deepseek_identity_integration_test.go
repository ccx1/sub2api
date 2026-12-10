//go:build integration

package repository

import (
	"context"
	"testing"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestDeepseekObservationIdentityPostgres(t *testing.T) {
	for _, scenario := range []string{"saved", "cleared", "rotated credentials", "changed extra", "changed proxy"} {
		t.Run(scenario, func(t *testing.T) {
			tx := testEntTx(t)
			ctx := dbent.NewTxContext(context.Background(), tx)
			repo := newAccountRepositoryWithSQL(tx.Client(), tx, nil)
			a := mustCreateAccount(t, tx.Client(), &service.Account{Name: "deepseek-marker", Platform: service.PlatformDeepseek, Type: service.AccountTypeAPIKey,
				Credentials: map[string]any{"api_key": "fixture-key", "base_url": "https://relay.example"},
				Extra:       map[string]any{"local_preserved": true, "deepseek_tools_supported": false}})
			observed, err := repo.GetByID(ctx, a.ID)
			require.NoError(t, err)
			switch scenario {
			case "rotated credentials":
				require.NoError(t, tx.Client().Account.UpdateOneID(a.ID).SetCredentials(map[string]any{"api_key": "rotated"}).Exec(ctx))
			case "changed extra":
				require.NoError(t, tx.Client().Account.UpdateOneID(a.ID).SetExtra(map[string]any{"local_preserved": true, "proxy_mode": "random", "deepseek_tools_supported": false}).Exec(ctx))
			case "changed proxy":
				p := mustCreateProxy(t, tx.Client(), &service.Proxy{Name: "deepseek-proxy"})
				require.NoError(t, tx.Client().Account.UpdateOneID(a.ID).SetProxyID(p.ID).Exec(ctx))
			}
			marker := new(true)
			if scenario == "cleared" {
				marker = nil
			}
			require.NoError(t, repo.UpdateDeepseekToolsSupport(ctx, observed, marker))
			got, err := repo.GetByID(ctx, a.ID)
			require.NoError(t, err)
			require.Equal(t, true, got.Extra["local_preserved"])
			if scenario == "saved" {
				require.Equal(t, true, got.Extra["deepseek_tools_supported"])
			} else if scenario == "cleared" {
				require.NotContains(t, got.Extra, "deepseek_tools_supported")
			} else {
				require.Equal(t, false, got.Extra["deepseek_tools_supported"], "stale probe must not replace the current observation")
			}
		})
	}
}

func TestDeepseekCredentialUpdateInvalidatesObservationPostgres(t *testing.T) {
	for _, mode := range []string{"single", "bulk"} {
		t.Run(mode, func(t *testing.T) {
			tx := testEntTx(t)
			ctx := dbent.NewTxContext(context.Background(), tx)
			repo := newAccountRepositoryWithSQL(tx.Client(), tx, nil)
			a := mustCreateAccount(t, tx.Client(), &service.Account{Name: "deepseek-edit", Platform: service.PlatformDeepseek, Type: service.AccountTypeAPIKey,
				Credentials: map[string]any{"api_key": "old"}, Extra: map[string]any{"deepseek_tools_supported": true, "local_preserved": "value"}})
			next := map[string]any{"api_key": "rotated"}
			if mode == "single" {
				require.NoError(t, repo.UpdateCredentials(ctx, a.ID, next))
			} else {
				n, err := repo.BulkUpdate(ctx, []int64{a.ID}, service.AccountBulkUpdate{Credentials: next})
				require.NoError(t, err)
				require.EqualValues(t, 1, n)
			}
			got, err := repo.GetByID(ctx, a.ID)
			require.NoError(t, err)
			require.NotContains(t, got.Extra, "deepseek_tools_supported")
			require.Equal(t, "value", got.Extra["local_preserved"])
			require.Equal(t, "rotated", got.GetCredential("api_key"))
		})
	}
}
