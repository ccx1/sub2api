//go:build sharedpoolintegration

package repository

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestExclusiveSharedPostgresIdentityFilterBeforePagination(t *testing.T) {
	f := sharedAccountPostgresFixture(t)
	ctx := context.Background()
	missing := f.account("missing-first")
	other := f.account("missing-other")
	present := f.account("identified")
	deleted := f.account("missing-deleted")
	for _, account := range []*service.Account{missing, other, present, deleted} {
		owner := f.owner
		if account == other {
			owner = f.other
			account.Extra[service.SharedPoolOwnerKey] = owner
		}
		require.NoError(t, f.repo.CreateSharedAccount(ctx, account, owner, account.Name))
	}
	_, err := f.db.Exec(`UPDATE shared_pool_accounts SET upstream_identity=$2 WHERE account_id=$1`, present.ID, "fixture-identified")
	require.NoError(t, err)
	_, err = f.db.Exec(`UPDATE shared_pool_accounts SET upstream_identity='' WHERE account_id=$1`, other.ID)
	require.NoError(t, err)
	require.NoError(t, f.repo.RemoveSharedAccount(ctx, f.owner, deleted.ID))
	_, total, err := f.repo.ListSharedAccounts(ctx, 0, 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 3, total)

	filtered := service.WithSharedPoolIdentityMissing(ctx, true)
	for page, id := range []int64{other.ID, missing.ID} {
		items, total, err := f.repo.ListSharedAccounts(filtered, 0, page+1, 1)
		require.NoError(t, err)
		require.EqualValues(t, 2, total)
		require.Len(t, items, 1)
		require.Equal(t, id, items[0].AccountID)
	}
	items, total, err := f.repo.ListSharedAccounts(filtered, f.owner, 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Equal(t, missing.ID, items[0].AccountID)
	items, total, err = f.repo.ListSharedAccounts(service.WithSharedPoolSearch(filtered, "other"), 0, 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Equal(t, other.ID, items[0].AccountID)
}
