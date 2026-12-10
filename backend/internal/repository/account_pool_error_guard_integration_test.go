//go:build integration

package repository

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/poolguard"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func poolGuardIntegrationFixture(t *testing.T, threshold, samples int) (int64, *accountRepository, *accountPoolErrorGuard, *accountPoolErrorGuard) {
	t.Helper()
	ctx := context.Background()
	var id int64
	require.NoError(t, integrationDB.QueryRowContext(ctx, `INSERT INTO accounts(name,platform,type,status,schedulable,credentials,extra) VALUES('pool-guard-fixture','anthropic','apikey','active',true,jsonb_build_object('api_key','fixture-key','pool_mode',true,'pool_error_guard',jsonb_build_object('enabled',true,'threshold_percent',$1::int,'window_minutes',5,'min_samples',$2::int)),'{}') RETURNING id`, threshold, samples).Scan(&id))
	t.Cleanup(func() {
		_, _ = integrationDB.ExecContext(ctx, `DELETE FROM scheduler_outbox WHERE account_id=$1`, id)
		_, _ = integrationDB.ExecContext(ctx, `DELETE FROM accounts WHERE id=$1`, id)
	})
	srv := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: srv.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	repo := newAccountRepositoryWithSQL(testEntClient(t), integrationDB, nil)
	return id, repo, newAccountPoolErrorGuard(integrationDB, rdb, "fixture", repo), newAccountPoolErrorGuard(integrationDB, rdb, "fixture", repo)
}

func TestPoolGuardPostgresSharedPauseAndExplicitRecovery(t *testing.T) {
	ctx := context.Background()
	id, repo, first, second := poolGuardIntegrationFixture(t, 90, 20)
	for i := 0; i < 19; i++ {
		g := first
		if i%2 == 0 {
			g = second
		}
		done := g.begin(ctx, id)
		require.NotNil(t, done)
		done(poolguard.Outcome{Known: true, Failed: i < 18})
	}
	a, err := repo.GetByID(ctx, id)
	require.NoError(t, err)
	require.True(t, a.IsSchedulable())
	staleEditor := *a
	stale, err := first.load(ctx, id)
	require.NoError(t, err)
	done := second.begin(ctx, id)
	require.NotNil(t, done)
	done(poolguard.Outcome{Known: true, Failed: false})
	a, err = repo.GetByID(ctx, id)
	require.NoError(t, err)
	require.Equal(t, service.StatusError, a.Status)
	require.True(t, a.Schedulable)
	require.Contains(t, a.ErrorMessage, "90.00% (18/20)")
	staleEditor.Name = "pool-guard-edited"
	require.NoError(t, repo.Update(ctx, &staleEditor))
	a, err = repo.GetByID(ctx, id)
	require.NoError(t, err)
	require.Equal(t, service.StatusError, a.Status)
	require.True(t, a.Schedulable)
	require.NoError(t, repo.ClearError(ctx, id))
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- first.pause(ctx, id, stale, poolguard.Evidence{Ready: true, Total: 20, Failures: 20})
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		require.NoError(t, e)
	}
	a, err = repo.GetByID(ctx, id)
	require.NoError(t, err)
	require.True(t, a.IsSchedulable())
	current, err := first.load(ctx, id)
	require.NoError(t, err)
	require.NotEqual(t, stale.version, current.version)
	e, err := first.store.Snapshot(ctx, id, current.version, 5)
	require.NoError(t, err)
	require.Zero(t, e.Total)
	require.NoError(t, repo.SetSchedulable(ctx, id, false))
	require.NoError(t, repo.ClearError(ctx, id))
	a, err = repo.GetByID(ctx, id)
	require.NoError(t, err)
	require.False(t, a.Schedulable)
}

func TestPoolGuardPostgresPolicyAndCredentialEpochChanges(t *testing.T) {
	ctx := context.Background()
	id, repo, g, _ := poolGuardIntegrationFixture(t, 90, 20)
	old, err := g.load(ctx, id)
	require.NoError(t, err)
	a, err := repo.GetByID(ctx, id)
	require.NoError(t, err)
	oldCredentials := copyJSONMap(a.Credentials)
	a.Credentials["api_key"] = "replacement-key"
	require.NoError(t, repo.Update(ctx, a))
	a, err = repo.GetByID(ctx, id)
	require.NoError(t, err)
	a.Credentials = oldCredentials
	require.NoError(t, repo.Update(ctx, a))
	next, err := g.load(ctx, id)
	require.NoError(t, err)
	require.NotEqual(t, old.version, next.version)
	require.NoError(t, g.pause(ctx, id, old, poolguard.Evidence{Ready: true, Total: 20, Failures: 20}))
	a, err = repo.GetByID(ctx, id)
	require.NoError(t, err)
	require.Equal(t, service.StatusActive, a.Status)
	patch := service.AccountBulkUpdate{Credentials: map[string]any{"pool_error_guard": map[string]any{"enabled": true, "threshold_percent": 95, "window_minutes": 5, "min_samples": 20}}}
	_, err = repo.BulkUpdate(ctx, []int64{id}, patch)
	require.NoError(t, err)
	changed, err := g.load(ctx, id)
	require.NoError(t, err)
	require.NotEqual(t, next.version, changed.version)
	_, err = repo.BulkUpdate(ctx, []int64{id}, service.AccountBulkUpdate{Credentials: map[string]any{"pool_error_guard": oldCredentials["pool_error_guard"]}})
	require.NoError(t, err)
	final, err := g.load(ctx, id)
	require.NoError(t, err)
	require.NotEqual(t, next.version, final.version)
}

func TestPoolGuardPostgresRealHTTPRecordsStreamFailureWithoutReplay(t *testing.T) {
	ctx := context.Background()
	id, repo, g, _ := poolGuardIntegrationFixture(t, 100, 2)
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		require.Equal(t, "Bearer fixture-key", r.Header.Get("Authorization"))
		require.Equal(t, "/v1/messages", r.URL.Path)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"type\":\"error\",\"error\":{\"type\":\"upstream_error\"}}\n\n")
	}))
	t.Cleanup(server.Close)
	cfg := &config.Config{Security: config.SecurityConfig{URLAllowlist: config.URLAllowlistConfig{AllowPrivateHosts: true}}}
	up := NewHTTPUpstream(cfg).(*httpUpstreamService)
	up.poolGuard = g
	for range 2 {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/v1/messages", strings.NewReader(`{"model":"fixture","messages":[]}`))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer fixture-key")
		resp, err := up.Do(req, "", id, 2)
		require.NoError(t, err)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.Contains(t, string(body), "upstream_error")
		require.NoError(t, resp.Body.Close())
	}
	require.Equal(t, int64(2), calls.Load())
	a, err := repo.GetByID(ctx, id)
	require.NoError(t, err)
	require.Equal(t, service.StatusError, a.Status)
	require.True(t, a.Schedulable)
}

func TestPoolGuardPostgresExplicitDisablePreservesAdministratorIntent(t *testing.T) {
	ctx := context.Background()
	id, repo, g, _ := poolGuardIntegrationFixture(t, 90, 20)
	a, err := g.load(ctx, id)
	require.NoError(t, err)
	require.NoError(t, g.pause(ctx, id, a, poolguard.Evidence{Ready: true, Total: 20, Failures: 20}))
	account, err := repo.GetByID(ctx, id)
	require.NoError(t, err)
	account.Status = service.StatusDisabled
	require.NoError(t, repo.Update(ctx, account))
	current, err := repo.GetByID(ctx, id)
	require.NoError(t, err)
	require.Equal(t, service.StatusDisabled, current.Status)
}
