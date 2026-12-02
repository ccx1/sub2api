package lottery

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPostgresManualGrantConcurrentKeyIsAuditedOnce(t *testing.T) {
	s, db := postgresService(t)
	ctx := context.Background()
	input := GrantRequest{UserID: 2, Count: 10000, Reason: "  活动补偿  "}
	const n = 8
	records := make([]*GrantRecord, n)
	failures := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func(i int) { defer wg.Done(); records[i], failures[i] = s.GrantChances(ctx, 1, "manual", input) }(i)
	}
	wg.Wait()
	for i, err := range failures {
		require.NoError(t, err)
		require.Equal(t, records[0].ID, records[i].ID)
		require.Equal(t, "活动补偿", records[i].Reason)
	}
	var granted, entries, operations int64
	require.NoError(t, db.QueryRow(`SELECT granted_chances FROM lottery_accounts WHERE user_id=2`).Scan(&granted))
	require.Equal(t, int64(10000), granted)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_grants`).Scan(&entries))
	require.Equal(t, int64(1), entries)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM lottery_operations`).Scan(&operations))
	require.Equal(t, int64(1), operations)
	page, err := s.Grants(ctx, ListFilter{UserID: 2})
	require.NoError(t, err)
	require.Equal(t, int64(1), page.Total)
	require.Equal(t, int64(1), page.Items[0].OperatorID)
	var recharged float64
	require.NoError(t, db.QueryRow(`SELECT total_recharged FROM users WHERE id=2`).Scan(&recharged))
	require.Zero(t, recharged)
}

func TestPostgresGlobalFragmentsRemainExchangeableAfterActivityEnd(t *testing.T) {
	s, db := postgresService(t)
	ctx := context.Background()
	cfg, err := s.Config(ctx)
	require.NoError(t, err)
	ended := s.now().AddDate(0, 0, -1)
	cfg.EndsAt = &ended
	cfg.FragmentRule.Enabled = true
	cfg.FragmentRule.Balance = .00000001
	cfg, err = s.SaveConfig(ctx, 1, *cfg)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO lottery_accounts(user_id,fragments) VALUES(2,21)`)
	require.NoError(t, err)
	state, err := s.Current(ctx, 2)
	require.NoError(t, err)
	require.Equal(t, int64(21), state.Account.Fragments)
	record, err := s.Exchange(ctx, 2, "after-end", cfg.FragmentRule.Version)
	require.NoError(t, err)
	require.Equal(t, .00000001, record.Balance)
	state, err = s.Current(ctx, 2)
	require.NoError(t, err)
	require.Equal(t, int64(1), state.Account.Fragments)
	require.Equal(t, .00000001, state.Account.ExchangedBalance)
	page, err := s.Exchanges(ctx, 2, ListFilter{UserID: 3})
	require.NoError(t, err)
	require.Equal(t, int64(1), page.Total)
	require.Equal(t, record.ID, page.Items[0].ID)
	other, err := s.Exchanges(ctx, 3, ListFilter{UserID: 2})
	require.NoError(t, err)
	require.Empty(t, other.Items)
	var recharged float64
	require.NoError(t, db.QueryRow(`SELECT total_recharged FROM users WHERE id=2`).Scan(&recharged))
	require.Zero(t, recharged)
}
