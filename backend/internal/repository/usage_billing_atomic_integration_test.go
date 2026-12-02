//go:build integration

package repository

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func atomicBillingCommand(t *testing.T, f batchBillingFixture) *service.UsageBillingCommand {
	t.Helper()
	id := "atomic-" + uuid.NewString()
	usage := &service.UsageLog{RequestID: id, APIKeyID: f.keyA, UserID: f.userID,
		AccountID: f.accountP, Model: "atomic-model", InputTokens: 10, OutputTokens: 2,
		ActualCost: 0.25, TotalCost: 0.2, RateMultiplier: 1.25, SLAExcluded: true}
	return &service.UsageBillingCommand{RequestID: id, APIKeyID: f.keyA, UserID: f.userID,
		AccountID: f.accountP, AccountType: service.AccountTypeAPIKey, Model: usage.Model,
		InputTokens: 10, OutputTokens: 2, BalanceCost: 0.25, APIKeyQuotaCost: 0.25,
		APIKeyRateLimitCost: 0.25, AccountQuotaCost: 0.2, Usage: usage}
}

func assertAtomicBillingState(t *testing.T, f batchBillingFixture, cost float64, count int) {
	t.Helper()
	var balance, quota float64
	var logs, dedup int
	require.NoError(t, integrationDB.QueryRow("SELECT balance FROM users WHERE id=$1", f.userID).Scan(&balance))
	require.NoError(t, integrationDB.QueryRow("SELECT quota_used FROM api_keys WHERE id=$1", f.keyA).Scan(&quota))
	require.NoError(t, integrationDB.QueryRow("SELECT COUNT(*) FROM usage_logs WHERE user_id=$1", f.userID).Scan(&logs))
	require.NoError(t, integrationDB.QueryRow("SELECT COUNT(*) FROM usage_billing_dedup WHERE api_key_id=$1", f.keyA).Scan(&dedup))
	require.InDelta(t, 100-cost, balance, 1e-8)
	require.InDelta(t, cost, quota, 1e-8)
	require.Equal(t, count, logs)
	require.Equal(t, count, dedup)
}

func TestAtomicBillingPostgresConcurrentCanonicalReceiptAndReplay(t *testing.T) {
	ctx := context.Background()
	f := newBatchBillingFixture(t, testEntClient(t), 100)
	cmd := atomicBillingCommand(t, f)
	cmd.SettlementReceipt = json.RawMessage(`{"version":1,"image":{"actual_cost":0.25,"image_count":1}}`)
	repo := NewUsageBillingRepository(nil, integrationDB)
	results := make(chan service.UsageBillingBatchOutcome, 12)
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			copy := *cmd
			result, err := repo.Apply(ctx, &copy)
			results <- service.UsageBillingBatchOutcome{Result: result, Err: err}
		})
	}
	wg.Wait()
	close(results)
	applied := 0
	var canonicalID int64
	for out := range results {
		require.NoError(t, out.Err)
		require.NotNil(t, out.Result.Usage)
		require.True(t, out.Result.Usage.SLAExcluded)
		require.JSONEq(t, string(cmd.SettlementReceipt), string(out.Result.SettlementReceipt))
		if canonicalID == 0 {
			canonicalID = out.Result.Usage.ID
		}
		require.Equal(t, canonicalID, out.Result.Usage.ID)
		if out.Result.Applied {
			applied++
		}
	}
	require.Equal(t, 1, applied)
	assertAtomicBillingState(t, f, 0.25, 1)
	// 模拟首次提交回执丢失；候选显示字段改变不得覆盖首次用量及媒体回执。
	cmd.Usage.ActualCost = 999
	cmd.SettlementReceipt = json.RawMessage(`{"version":1,"image":{"actual_cost":999}}`)
	replay, err := repo.Apply(ctx, cmd)
	require.NoError(t, err)
	require.False(t, replay.Applied)
	require.Equal(t, 0.25, replay.Usage.ActualCost)
	require.Equal(t, canonicalID, replay.Usage.ID)
	require.Contains(t, string(replay.SettlementReceipt), "0.25")
	conflict := *cmd
	conflict.BalanceCost = 0.5
	conflict.RequestFingerprint = ""
	_, err = repo.Apply(ctx, &conflict)
	require.ErrorIs(t, err, service.ErrUsageBillingRequestConflict)
	assertAtomicBillingState(t, f, 0.25, 1)
}

func atomicBillingRejectTrigger(t *testing.T, table, predicate string) {
	t.Helper()
	_, err := integrationDB.Exec(`CREATE FUNCTION reject_atomic_billing() RETURNS trigger AS $$
	BEGIN RAISE EXCEPTION 'atomic billing fixture rejection'; END; $$ LANGUAGE plpgsql;
	CREATE TRIGGER reject_atomic_billing BEFORE INSERT OR UPDATE ON ` + table +
		` FOR EACH ROW WHEN (` + predicate + `) EXECUTE FUNCTION reject_atomic_billing();`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := integrationDB.Exec(`DROP TRIGGER reject_atomic_billing ON ` + table + `; DROP FUNCTION reject_atomic_billing();`)
		require.NoError(t, err)
	})
}

func TestAtomicBillingPostgresFailureRollsBackEveryStage(t *testing.T) {
	for _, stage := range []struct{ name, table, condition string }{
		{"quota", "api_keys", "NEW.name='atomic-reject'"},
		{"receipt", "usage_billing_settlement_receipts", "NEW.receipt ? 'force_error'"},
		{"usage", "usage_logs", "NEW.model='atomic-reject'"},
	} {
		t.Run(stage.name, func(t *testing.T) {
			f := newBatchBillingFixture(t, testEntClient(t), 100)
			cmd := atomicBillingCommand(t, f)
			_, err := integrationDB.Exec("UPDATE api_keys SET name='atomic-reject' WHERE id=$1", f.keyA)
			require.NoError(t, err)
			cmd.Usage.Model = "atomic-reject"
			cmd.SettlementReceipt = json.RawMessage(`{"force_error":true}`)
			atomicBillingRejectTrigger(t, stage.table, stage.condition)
			result, err := NewUsageBillingRepository(nil, integrationDB).Apply(context.Background(), cmd)
			require.ErrorContains(t, err, "atomic billing fixture rejection")
			require.Nil(t, result)
			assertAtomicBillingState(t, f, 0, 0)
			var receipts int
			require.NoError(t, integrationDB.QueryRow("SELECT COUNT(*) FROM usage_billing_settlement_receipts WHERE api_key_id=$1", f.keyA).Scan(&receipts))
			require.Zero(t, receipts)
		})
	}
}

func TestAtomicBillingPostgresBatchRollbackAndCanonicalReplays(t *testing.T) {
	ctx := context.Background()
	f := newBatchBillingFixture(t, testEntClient(t), 100)
	a, b := atomicBillingCommand(t, f), atomicBillingCommand(t, f)
	b.Usage.Model = "atomic-reject"
	t.Run("rollback", func(t *testing.T) {
		atomicBillingRejectTrigger(t, "usage_logs", "NEW.model='atomic-reject'")
		_, err := NewUsageBillingRepository(nil, integrationDB).ApplyBatch(ctx, []*service.UsageBillingCommand{a, b})
		require.ErrorContains(t, err, "atomic billing fixture rejection")
		assertAtomicBillingState(t, f, 0, 0)
	})
	b.Usage.Model = "atomic-model"
	repo := NewUsageBillingRepository(nil, integrationDB)
	first, err := repo.ApplyBatch(ctx, []*service.UsageBillingCommand{a, b})
	require.NoError(t, err)
	for _, out := range first {
		require.True(t, out.Result.Applied)
		require.Positive(t, out.Result.Usage.ID)
	}
	second, err := repo.ApplyBatch(ctx, []*service.UsageBillingCommand{a, b})
	require.NoError(t, err)
	for i, out := range second {
		require.False(t, out.Result.Applied)
		require.Equal(t, first[i].Result.Usage.ID, out.Result.Usage.ID)
	}
	assertAtomicBillingState(t, f, 0.5, 2)
}

func TestAtomicBillingPostgresUsageConflictAndLegacyMissingUsageFailClosed(t *testing.T) {
	f := newBatchBillingFixture(t, testEntClient(t), 100)
	cmd := atomicBillingCommand(t, f)
	repo := NewUsageBillingRepository(nil, integrationDB)
	legacy := *cmd
	legacy.Usage = nil
	_, err := repo.Apply(context.Background(), &legacy)
	require.NoError(t, err)
	_, err = repo.Apply(context.Background(), cmd)
	require.ErrorContains(t, err, "no canonical usage")
	var count int
	require.NoError(t, integrationDB.QueryRow("SELECT COUNT(*) FROM usage_logs WHERE user_id=$1", f.userID).Scan(&count))
	require.Zero(t, count, "old charges must not fabricate a new successful usage row")
	other := atomicBillingCommand(t, f)
	logs := usageLogRepository{sql: integrationDB}
	_, err = logs.createSingle(context.Background(), integrationDB, other.Usage)
	require.NoError(t, err)
	_, err = repo.Apply(context.Background(), other)
	require.ErrorIs(t, err, service.ErrUsageBillingRequestConflict)
	assertAtomicBillingState(t, f, 0.25, 1)
}

func TestAtomicBillingPostgresSimpleModeWindowsOnly(t *testing.T) {
	f := newBatchBillingFixture(t, testEntClient(t), 100)
	cmd := atomicBillingCommand(t, f)
	cmd.BalanceCost, cmd.APIKeyQuotaCost, cmd.AccountQuotaCost = 0, 0, 0
	result, err := NewUsageBillingRepository(nil, integrationDB).Apply(context.Background(), cmd)
	require.NoError(t, err)
	require.Positive(t, result.Usage.ID)
	var balance, quota, window float64
	require.NoError(t, integrationDB.QueryRow("SELECT balance FROM users WHERE id=$1", f.userID).Scan(&balance))
	require.NoError(t, integrationDB.QueryRow("SELECT quota_used,usage_5h FROM api_keys WHERE id=$1", f.keyA).Scan(&quota, &window))
	require.Equal(t, 100.0, balance)
	require.Zero(t, quota)
	require.Equal(t, 0.25, window)
}
