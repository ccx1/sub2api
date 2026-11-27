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

func receiptIntegrationCommand(t *testing.T, fixture batchBillingFixture) service.UsageBillingCommand {
	t.Helper()
	return service.UsageBillingCommand{
		RequestID: "settlement-" + uuid.NewString(), APIKeyID: fixture.keyA, UserID: fixture.userID,
		AccountID: fixture.accountP, AccountType: service.AccountTypeAPIKey,
		BalanceCost: 0.25, APIKeyQuotaCost: 0.25,
		SettlementReceipt: json.RawMessage(`{"version":1,"image":{"actual_cost":0.25,"image_count":1}}`),
	}
}

func TestSettlementReceiptPostgresConcurrentChargeOnceAndArchiveReplay(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	fixture := newBatchBillingFixture(t, client, 100)
	cmd := receiptIntegrationCommand(t, fixture)
	cmd.Normalize()
	canonical := string(cmd.SettlementReceipt)
	repo := NewUsageBillingRepository(client, integrationDB)
	var wg sync.WaitGroup
	type outcome struct {
		result *service.UsageBillingApplyResult
		err    error
	}
	results := make(chan outcome, 12)
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			copy := cmd
			result, err := repo.Apply(ctx, &copy)
			results <- outcome{result, err}
		}()
	}
	wg.Wait()
	close(results)
	applied := 0
	for result := range results {
		require.NoError(t, result.err)
		require.JSONEq(t, string(cmd.SettlementReceipt), string(result.result.SettlementReceipt))
		if result.result.Applied {
			applied++
		}
	}
	require.Equal(t, 1, applied)
	var balance, quota float64
	require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT balance FROM users WHERE id=$1", fixture.userID).Scan(&balance))
	require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT quota_used FROM api_keys WHERE id=$1", fixture.keyA).Scan(&quota))
	require.InDelta(t, 99.75, balance, 1e-9)
	require.InDelta(t, 0.25, quota, 1e-9)
	_, err := integrationDB.ExecContext(ctx, `INSERT INTO usage_billing_dedup_archive (request_id,api_key_id,request_fingerprint,created_at)
		SELECT request_id,api_key_id,request_fingerprint,created_at FROM usage_billing_dedup WHERE request_id=$1 AND api_key_id=$2`, cmd.RequestID, cmd.APIKeyID)
	require.NoError(t, err)
	_, err = integrationDB.ExecContext(ctx, "DELETE FROM usage_billing_dedup WHERE request_id=$1 AND api_key_id=$2", cmd.RequestID, cmd.APIKeyID)
	require.NoError(t, err)
	cmd.SettlementReceipt = json.RawMessage(`{"version":1,"image":{"actual_cost":999}}`)
	replay, err := repo.Apply(ctx, &cmd)
	require.NoError(t, err)
	require.False(t, replay.Applied)
	require.JSONEq(t, canonical, string(replay.SettlementReceipt))
	require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT balance FROM users WHERE id=$1", fixture.userID).Scan(&balance))
	require.InDelta(t, 99.75, balance, 1e-9)
}

func TestSettlementReceiptPostgresReceiptFailureRollsBackCharge(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	fixture := newBatchBillingFixture(t, client, 100)
	_, err := integrationDB.ExecContext(ctx, `CREATE OR REPLACE FUNCTION reject_test_settlement_receipt() RETURNS trigger AS $$
	BEGIN IF NEW.receipt ? 'force_error' THEN RAISE EXCEPTION 'receipt fixture failure'; END IF; RETURN NEW; END;
	$$ LANGUAGE plpgsql;
	CREATE TRIGGER reject_test_settlement_receipt BEFORE INSERT ON usage_billing_settlement_receipts
	FOR EACH ROW EXECUTE FUNCTION reject_test_settlement_receipt();`)
	require.NoError(t, err)
	defer func() {
		_, cleanupErr := integrationDB.ExecContext(ctx, `DROP TRIGGER reject_test_settlement_receipt ON usage_billing_settlement_receipts;
		DROP FUNCTION reject_test_settlement_receipt();`)
		require.NoError(t, cleanupErr)
	}()
	cmd := receiptIntegrationCommand(t, fixture)
	cmd.SettlementReceipt = json.RawMessage(`{"force_error":true}`)
	repo := NewUsageBillingRepository(client, integrationDB)
	result, err := repo.Apply(ctx, &cmd)
	require.ErrorContains(t, err, "receipt fixture failure")
	require.Nil(t, result)
	var balance, quota float64
	require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT balance FROM users WHERE id=$1", fixture.userID).Scan(&balance))
	require.NoError(t, integrationDB.QueryRowContext(ctx, "SELECT quota_used FROM api_keys WHERE id=$1", fixture.keyA).Scan(&quota))
	require.InDelta(t, 100, balance, 1e-9)
	require.Zero(t, quota)
	cmd.SettlementReceipt = json.RawMessage(`{"version":1,"image":{"actual_cost":0.25,"image_count":1}}`)
	result, err = repo.Apply(ctx, &cmd)
	require.NoError(t, err)
	require.True(t, result.Applied)
}
