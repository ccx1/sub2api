//go:build integration

package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func staticProxyPGPolicy(t *testing.T, limit int) (*accountRepository, *service.Proxy) {
	t.Helper()
	ctx := context.Background()
	client := testEntClient(t)
	ip := fmt.Sprintf("8.8.%d.%d", time.Now().UnixNano()%100+20, time.Now().UnixNano()%200+20)
	p := mustCreateProxy(t, client, &service.Proxy{Name: "static-pool-original", Host: ip, Port: 8080})
	duplicate := mustCreateProxy(t, client, &service.Proxy{Name: "static-pool-duplicate", Host: ip, Port: 8081})
	c := service.DefaultOAuthInitialProxyPolicy()
	c.Enabled = true
	c.ApplyToNew = true
	c.ProxyIDs = []int64{p.ID, duplicate.ID}
	c.DailyLimit = limit
	raw, err := json.Marshal(c)
	require.NoError(t, err)
	_, err = integrationDB.ExecContext(ctx, "INSERT INTO settings(key,value) VALUES($1,$2) ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value", service.OAuthInitialProxyPolicySettingKey, string(raw))
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = integrationDB.ExecContext(ctx, "DELETE FROM settings WHERE key=$1", service.OAuthInitialProxyPolicySettingKey)
		_, _ = integrationDB.ExecContext(ctx, "DELETE FROM oauth_initial_proxy_daily_usage WHERE ip=$1::inet", ip)
		_, _ = integrationDB.ExecContext(ctx, "DELETE FROM proxies WHERE id=ANY($1::bigint[])", pq.Array([]int64{p.ID, duplicate.ID}))
	})
	return newAccountRepositoryWithSQL(client, integrationDB, nil), p
}

func TestOAuthInitialProxyPGDuplicateIPConcurrentLimit(t *testing.T) {
	repo, p := staticProxyPGPolicy(t, 1)
	ctx := context.Background()
	const count = 4
	var wg sync.WaitGroup
	errs := make(chan error, count)
	ids := make(chan int64, count)
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			a := &service.Account{Name: fmt.Sprintf("static-concurrent-%d", i), Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Status: service.StatusActive, Schedulable: true, Concurrency: 1, Credentials: map[string]any{}, Extra: map[string]any{}}
			err := repo.Create(ctx, a)
			if err == nil {
				ids <- a.ID
			}
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	close(ids)
	success := 0
	for err := range errs {
		if err == nil {
			success++
		} else {
			require.ErrorIs(t, err, service.ErrOAuthInitialProxyPoolExhausted)
		}
	}
	require.Equal(t, 1, success, "duplicate proxy rows for one IP share the daily limit")
	for id := range ids {
		a, err := repo.GetByID(ctx, id)
		require.NoError(t, err)
		require.True(t, a.RequireInitialProxy())
		require.NoError(t, a.ValidateInitialProxy())
		_, _ = integrationDB.ExecContext(ctx, "DELETE FROM accounts WHERE id=$1", id)
	}
	var used int64
	require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT usage_count FROM oauth_initial_proxy_daily_usage WHERE ip=$1::inet", p.Host).Scan(&used))
	require.EqualValues(t, 1, used)
}

func TestOAuthInitialProxyPGAllocationRollsBackWithAccountTransaction(t *testing.T) {
	_, p := staticProxyPGPolicy(t, 1)
	ctx := context.Background()
	tx, err := integrationEntClient.Tx(ctx)
	require.NoError(t, err)
	a := &service.Account{Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Extra: map[string]any{}}
	require.NoError(t, prepareOAuthInitialProxyCreate(ctx, tx.Client(), a))
	require.NotNil(t, a.ProxyID)
	require.NoError(t, tx.Rollback())
	var count int
	require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM oauth_initial_proxy_daily_usage WHERE ip=$1::inet", p.Host).Scan(&count))
	require.Zero(t, count)
}
