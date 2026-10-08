//go:build unit

package repository

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExclusivePostgresOverviewCountIgnoresQualityAndExcludesEnded(t *testing.T) {
	f := newExclusivePG(t)
	r := &sharedPoolRepository{db: f.db}
	ctx := context.Background()
	a, b, pending := f.shared(t, 1, "count-a"), f.shared(t, 1, "count-b"), f.shared(t, 1, "count-pending")
	_ = pending
	code := f.code(t, 4)
	first := f.activate(t, code, a, "count-first")
	f.activate(t, code, b, "count-second")
	check := func(expected int64) {
		t.Helper()
		actual, err := r.CountExclusiveAccounts(ctx)
		require.NoError(t, err)
		require.Equal(t, expected, actual)
	}
	check(2) // 没有质检规则也属于有效独享。
	f.exec(t, `UPDATE groups SET status='inactive' WHERE id=$1`, first.Exclusive.GroupID)
	check(2) // 暂停私有组不等于撤销权益。
	require.NoError(t, f.exclusive.Revoke(ctx, 1, first.Activation.ID, "count test"))
	check(1)
	f.exec(t, `UPDATE exclusive_account_grants SET expires_at=NOW()-INTERVAL '1 second' WHERE account_id=$1`, b)
	check(0)
}
