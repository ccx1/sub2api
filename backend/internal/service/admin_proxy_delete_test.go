package service

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

type accountCleanupProxyRepo struct {
	ProxyRepository
	deletedIDs []int64
}

func (r *accountCleanupProxyRepo) CountAccountsByProxyID(_ context.Context, id int64) (int64, error) {
	if id == 2 {
		return 1, nil
	}
	if id == 3 {
		return 0, errors.New("lookup failed")
	}
	return 0, nil
}

func (r *accountCleanupProxyRepo) Delete(_ context.Context, id int64) error {
	if id == 4 {
		return errors.New("delete failed")
	}
	r.deletedIDs = append(r.deletedIDs, id)
	return nil
}

func TestAdminProxyAccountCleanupPreservesInUseAndLookupFailures(t *testing.T) {
	repo := &accountCleanupProxyRepo{}
	svc := &adminServiceImpl{proxyRepo: repo}
	result, err := svc.BatchDeleteProxies(context.Background(), []int64{1, 2, 3, 4})
	require.NoError(t, err)
	require.Equal(t, []int64{1}, result.DeletedIDs)
	require.Equal(t, []int64{1}, repo.deletedIDs)
	require.Equal(t, []ProxyBatchDeleteSkipped{
		{ID: 2, Reason: ErrProxyInUse.Error()},
		{ID: 3, Reason: "lookup failed"},
		{ID: 4, Reason: "delete failed"},
	}, result.Skipped)
}
