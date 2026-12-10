//go:build integration

package repository

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func saveOAuthPoolPGFixture(t *testing.T, c service.OAuthPoolPolicyConfig, state service.OAuthPoolState) {
	t.Helper()
	ctx := context.Background()
	for key, value := range map[string]any{service.OAuthPoolPolicySettingKey: service.OAuthPoolPolicyStored{OAuthPoolPolicyConfig: c, Versions: c.TargetVersions}, service.OAuthPoolRuntimeSettingKey: state} {
		raw, err := json.Marshal(value)
		require.NoError(t, err)
		_, err = integrationDB.ExecContext(ctx, "INSERT INTO settings(key,value) VALUES($1,$2) ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value", key, string(raw))
		require.NoError(t, err)
	}
	t.Cleanup(func() {
		_, _ = integrationDB.ExecContext(ctx, "DELETE FROM settings WHERE key=ANY($1::text[])", pq.Array([]string{service.OAuthPoolPolicySettingKey, service.OAuthPoolRuntimeSettingKey}))
	})
}

func TestOAuthPoolPGPendingManualTimerWinsAfterAccountLock(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	repo := newAccountRepositoryWithSQL(client, integrationDB, nil)
	a := mustCreateAccount(t, client, &service.Account{Name: "pool-pending-timer", Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey})
	t.Cleanup(func() {
		_, _ = integrationDB.ExecContext(ctx, "DELETE FROM account_schedulable_timers WHERE account_id=$1", a.ID)
		_, _ = integrationDB.ExecContext(ctx, "DELETE FROM accounts WHERE id=$1", a.ID)
	})
	_, err := integrationDB.ExecContext(ctx, "UPDATE accounts SET schedulable=false WHERE id=$1", a.ID)
	require.NoError(t, err)
	a, err = repo.GetByID(ctx, a.ID)
	require.NoError(t, err)
	now := time.Now().UTC()
	cfg := service.DefaultOAuthPoolPolicyConfig()
	cfg.Enabled = true
	cfg.ObserveOnly = false
	cfg.RecoverySeconds = 0
	cfg.CooldownSeconds = 0
	cfg.Revision = "pg-pause"
	cfg.TargetAccountIDs = []int64{a.ID}
	state := service.OAuthPoolState{Revision: cfg.Revision, Owned: map[int64]time.Time{a.ID: a.UpdatedAt}, ResumeAt: map[int64]time.Time{a.ID: now.Add(-time.Minute)}}
	saveOAuthPoolPGFixture(t, cfg, state)
	timerTx, err := integrationDB.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer timerTx.Rollback()
	var id int64
	require.NoError(t, timerTx.QueryRowContext(ctx, "SELECT id FROM accounts WHERE id=$1 FOR UPDATE", a.ID).Scan(&id))
	_, err = timerTx.ExecContext(ctx, `INSERT INTO account_schedulable_timers(account_id,action,version,execute_at,timezone,requested_by,status,next_attempt_at)
 VALUES($1,'close',1,$2,'UTC',1,'pending',$2)`, a.ID, now.Add(time.Hour))
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() {
		_, cycleErr := repo.RunOAuthPoolCycle(ctx, cfg, service.OAuthPoolObservation{At: now, InventoryOK: true, Total: 2, Available: 2}, nil)
		done <- cycleErr
	}()
	select {
	case err := <-done:
		t.Fatalf("cycle must wait for the timer's account lock: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	require.NoError(t, timerTx.Commit())
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("pool cycle did not finish")
	}
	var schedulable bool
	require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT schedulable FROM accounts WHERE id=$1", a.ID).Scan(&schedulable))
	require.False(t, schedulable)
	_, saved, err := repo.GetOAuthPoolPolicy(ctx)
	require.NoError(t, err)
	require.Empty(t, saved.Owned)
	require.Empty(t, saved.ResumeAt)
}

func TestOAuthPoolPGOpenAndManualDisableOwnership(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	repo := newAccountRepositoryWithSQL(client, integrationDB, nil)
	a := mustCreateAccount(t, client, &service.Account{Name: "pool-owned-cas", Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey})
	t.Cleanup(func() { _, _ = integrationDB.ExecContext(ctx, "DELETE FROM accounts WHERE id=$1", a.ID) })
	_, err := integrationDB.ExecContext(ctx, "UPDATE accounts SET schedulable=false WHERE id=$1", a.ID)
	require.NoError(t, err)
	a, err = repo.GetByID(ctx, a.ID)
	require.NoError(t, err)
	cfg := service.DefaultOAuthPoolPolicyConfig()
	cfg.Enabled = true
	cfg.ObserveOnly = false
	cfg.TriggerSeconds = 0
	cfg.CooldownSeconds = 0
	cfg.Revision = "pg-open"
	cfg.TargetAccountIDs = []int64{a.ID}
	cfg.TargetVersions = map[int64]time.Time{a.ID: a.UpdatedAt}
	saveOAuthPoolPGFixture(t, cfg, service.OAuthPoolState{})
	now := time.Now().UTC()
	state, err := repo.RunOAuthPoolCycle(ctx, cfg, service.OAuthPoolObservation{At: now, InventoryOK: true, Total: 1}, []*service.Account{a})
	require.NoError(t, err)
	require.Contains(t, state.Owned, a.ID)
	_, err = integrationDB.ExecContext(ctx, "UPDATE accounts SET schedulable=false,updated_at=clock_timestamp() WHERE id=$1", a.ID)
	require.NoError(t, err)
	a, err = repo.GetByID(ctx, a.ID)
	require.NoError(t, err)
	_, err = repo.RunOAuthPoolCycle(ctx, cfg, service.OAuthPoolObservation{At: now.Add(time.Second), InventoryOK: true, Total: 1}, []*service.Account{a})
	require.NoError(t, err)
	a, err = repo.GetByID(ctx, a.ID)
	require.NoError(t, err)
	require.False(t, a.Schedulable, "a newer manual disable is never reopened")
}

func TestOAuthPoolPGMetricExcludesPartialStreamFromSuccess(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	repo := newAccountRepositoryWithSQL(client, integrationDB, nil)
	user := mustCreateUser(t, client, &service.User{})
	key := mustCreateApiKey(t, client, &service.APIKey{UserID: user.ID})
	account := mustCreateAccount(t, client, &service.Account{Name: "pool-metric-oauth", Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth})
	start := time.Date(2021, 5, 21, 0, 0, 0, 0, time.UTC)
	end := start.Add(time.Minute)
	t.Cleanup(func() {
		for _, q := range []string{"DELETE FROM usage_logs WHERE account_id=$1", "DELETE FROM ops_error_logs WHERE account_id=$1", "DELETE FROM accounts WHERE id=$1"} {
			_, _ = integrationDB.ExecContext(ctx, q, account.ID)
		}
		_, _ = integrationDB.ExecContext(ctx, "DELETE FROM api_keys WHERE id=$1", key.ID)
		_, _ = integrationDB.ExecContext(ctx, "DELETE FROM users WHERE id=$1", user.ID)
	})
	for _, row := range []struct {
		id     string
		stream bool
	}{{"metric-known-success", false}, {"metric-partial-unknown", true}, {"metric-stream-failed", true}} {
		_, err := integrationDB.ExecContext(ctx, `INSERT INTO usage_logs(user_id,api_key_id,account_id,request_id,model,created_at,stream) VALUES($1,$2,$3,$4,'fixture',$5,$6)`, user.ID, key.ID, account.ID, row.id, start, row.stream)
		require.NoError(t, err)
	}
	_, err := integrationDB.ExecContext(ctx, `INSERT INTO ops_error_logs(api_key_id,account_id,request_id,platform,status_code,error_type,error_phase,is_business_limited,report_metadata,created_at)
 VALUES($1,$2,'metric-stream-failed','openai',200,'upstream_error','upstream',false,'{"stream_error":true}'::jsonb,$3)`, key.ID, account.ID, start)
	require.NoError(t, err)
	rate, samples, err := repo.OAuthPoolMetric(ctx, []int64{account.ID}, start, end)
	require.NoError(t, err)
	require.EqualValues(t, 2, samples, "unknown partial output is outside the known-outcome denominator")
	require.Equal(t, 50.0, rate)
}
