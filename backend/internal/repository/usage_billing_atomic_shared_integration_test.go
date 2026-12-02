//go:build integration

package repository

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestAtomicBillingPostgresSharedEarningsAndUsageRollbackTogether(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	f := newBatchBillingFixture(t, client, 100)
	cmd := atomicBillingCommand(t, f)
	owner := mustCreateUser(t, client, &service.User{Email: "atomic-owner-" + uuid.NewString() + "@example.com", PasswordHash: "hash"})
	group := mustCreateGroup(t, client, &service.Group{Name: "atomic-pool-" + uuid.NewString(),
		Platform: service.PlatformOpenAI, SubscriptionType: service.SubscriptionTypeStandard})
	_, err := integrationDB.Exec(`INSERT INTO shared_pool_accounts(account_id,owner_user_id,credential_fingerprint) VALUES($1,$2,$3)`, f.accountP, owner.ID, uuid.NewString())
	require.NoError(t, err)
	_, err = integrationDB.Exec(`INSERT INTO shared_pool_user_rates(user_id,platform_rate_bps,proxy_rate_bps) VALUES($1,2000,0)`, owner.ID)
	require.NoError(t, err)
	cmd.SharedPoolOwnerID, cmd.GroupID, cmd.SharedPoolGroup = owner.ID, group.ID, true
	cmd.Usage.GroupID = &group.ID
	for _, stage := range []struct{ name, table, predicate string }{
		{"earnings", "shared_pool_earnings", fmt.Sprintf("NEW.consumer_user_id=%d", f.userID)},
		{"usage_after_earnings", "usage_logs", fmt.Sprintf("NEW.user_id=%d", f.userID)},
	} {
		t.Run(stage.name, func(t *testing.T) {
			atomicBillingRejectTrigger(t, stage.table, stage.predicate)
			_, err := NewUsageBillingRepository(nil, integrationDB).Apply(ctx, cmd)
			require.ErrorContains(t, err, "atomic billing fixture rejection")
			assertAtomicBillingState(t, f, 0, 0)
			var count int
			require.NoError(t, integrationDB.QueryRow("SELECT COUNT(*) FROM shared_pool_earnings WHERE owner_user_id=$1", owner.ID).Scan(&count))
			require.Zero(t, count)
		})
	}
	lanes := service.NewUsageBillingLaneCombiner(NewUsageBillingRepository(nil, integrationDB))
	defer lanes.Stop()
	require.True(t, lanes.AtomicUsageBilling())
	var wg sync.WaitGroup
	errs := make(chan error, 12)
	for range 12 {
		wg.Go(func() { copy := *cmd; _, err := lanes.Apply(ctx, &copy); errs <- err })
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	assertAtomicBillingState(t, f, 0.25, 1)
	var count int
	var amount float64
	require.NoError(t, integrationDB.QueryRow("SELECT COUNT(*),SUM(owner_amount) FROM shared_pool_earnings WHERE owner_user_id=$1", owner.ID).Scan(&count, &amount))
	require.Equal(t, 1, count)
	require.Equal(t, 0.2, amount)
}

func TestAtomicBillingPostgresArchivedLostResponseReplaysCanonical(t *testing.T) {
	ctx := context.Background()
	f := newBatchBillingFixture(t, testEntClient(t), 100)
	cmd := atomicBillingCommand(t, f)
	repo := NewUsageBillingRepository(nil, integrationDB)
	first, err := repo.Apply(ctx, cmd)
	require.NoError(t, err)
	_, err = integrationDB.Exec(`INSERT INTO usage_billing_dedup_archive(request_id,api_key_id,request_fingerprint,created_at)
		SELECT request_id,api_key_id,request_fingerprint,created_at FROM usage_billing_dedup WHERE request_id=$1 AND api_key_id=$2;
		`, cmd.RequestID, cmd.APIKeyID)
	require.NoError(t, err)
	_, err = integrationDB.Exec("DELETE FROM usage_billing_dedup WHERE request_id=$1 AND api_key_id=$2", cmd.RequestID, cmd.APIKeyID)
	require.NoError(t, err)
	replay, err := repo.Apply(ctx, cmd)
	require.NoError(t, err)
	require.False(t, replay.Applied)
	require.Equal(t, first.Usage.ID, replay.Usage.ID)
	var count int
	require.NoError(t, integrationDB.QueryRow("SELECT COUNT(*) FROM usage_billing_dedup WHERE request_id=$1 AND api_key_id=$2", cmd.RequestID, cmd.APIKeyID).Scan(&count))
	require.Zero(t, count, "archived duplicate claim must be rolled back")
}

func TestAtomicBillingPostgresSubscriptionUsageSharesTransaction(t *testing.T) {
	f := newBatchBillingFixture(t, testEntClient(t), 100)
	cmd := atomicBillingCommand(t, f)
	cmd.SubscriptionID, cmd.SubscriptionCost, cmd.BalanceCost = &f.subscriptionID, 0.25, 0
	cmd.Usage.SubscriptionID = &f.subscriptionID
	result, err := NewUsageBillingRepository(nil, integrationDB).Apply(context.Background(), cmd)
	require.NoError(t, err)
	require.Equal(t, &f.subscriptionID, result.Usage.SubscriptionID)
	var daily, weekly, monthly, balance float64
	require.NoError(t, integrationDB.QueryRow(`SELECT daily_usage_usd,weekly_usage_usd,monthly_usage_usd
		FROM user_subscriptions WHERE id=$1`, f.subscriptionID).Scan(&daily, &weekly, &monthly))
	require.Equal(t, 0.25, daily)
	require.Equal(t, daily, weekly)
	require.Equal(t, daily, monthly)
	require.NoError(t, integrationDB.QueryRow("SELECT balance FROM users WHERE id=$1", f.userID).Scan(&balance))
	require.Equal(t, 100.0, balance)
}

func TestAtomicBillingPostgresCommitFailureRollsBackUsageAndCharge(t *testing.T) {
	f := newBatchBillingFixture(t, testEntClient(t), 100)
	cmd := atomicBillingCommand(t, f)
	cmd.Usage.Model = "atomic-commit-reject"
	_, err := integrationDB.Exec(`CREATE FUNCTION reject_atomic_commit() RETURNS trigger AS $$
	BEGIN IF NEW.model='atomic-commit-reject' THEN RAISE EXCEPTION 'atomic commit fixture rejection'; END IF; RETURN NEW; END;
	$$ LANGUAGE plpgsql;
	CREATE CONSTRAINT TRIGGER reject_atomic_commit AFTER INSERT ON usage_logs DEFERRABLE INITIALLY DEFERRED
	FOR EACH ROW EXECUTE FUNCTION reject_atomic_commit();`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := integrationDB.Exec(`DROP TRIGGER reject_atomic_commit ON usage_logs; DROP FUNCTION reject_atomic_commit();`)
		require.NoError(t, err)
	})
	result, err := NewUsageBillingRepository(nil, integrationDB).Apply(context.Background(), cmd)
	require.ErrorContains(t, err, "atomic commit fixture rejection")
	require.Nil(t, result)
	assertAtomicBillingState(t, f, 0, 0)
}

func TestAtomicBillingPostgresConcurrentLaneRetainsBatchAndCanonicalUsage(t *testing.T) {
	f := newBatchBillingFixture(t, testEntClient(t), 100)
	lanes := service.NewUsageBillingLaneCombiner(NewUsageBillingRepository(nil, integrationDB))
	defer lanes.Stop()
	const requests = 24
	cmds := make([]*service.UsageBillingCommand, requests)
	for i := range cmds {
		cmds[i] = atomicBillingCommand(t, f)
	}
	start := make(chan struct{})
	results := make(chan service.UsageBillingBatchOutcome, requests)
	var wg sync.WaitGroup
	for _, cmd := range cmds {
		wg.Go(func() {
			<-start
			result, err := lanes.Apply(context.Background(), cmd)
			results <- service.UsageBillingBatchOutcome{Result: result, Err: err}
		})
	}
	close(start)
	wg.Wait()
	close(results)
	for out := range results {
		require.NoError(t, out.Err)
		require.True(t, out.Result.Applied)
		require.Positive(t, out.Result.Usage.ID)
	}
	assertAtomicBillingState(t, f, 0.25*requests, requests)
	require.Positive(t, lanes.Stats().Batches)
	require.Zero(t, lanes.Stats().BatchFallbacks)
}
