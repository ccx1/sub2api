package service

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

type guardOrphanPruneRepo struct {
	guardMemoryRepo
	pruneCalls int
	pruneErr   error
	pruneCtx   context.Context
}

func (r *guardOrphanPruneRepo) PruneDeletedAccountStates(ctx context.Context) error {
	r.pruneCalls++
	r.pruneCtx = ctx
	return r.pruneErr
}

func TestAccountTokenGuardOrphansPrunedOnEmptyCycle(t *testing.T) {
	for _, fail := range []bool{false, true} {
		repo := &guardOrphanPruneRepo{}
		if fail {
			repo.pruneErr = errors.New("database unavailable")
		}
		svc := &AccountTokenGuardService{repo: repo}
		count := svc.persistStates(nil)
		require.Equal(t, 1, repo.pruneCalls)
		require.Equal(t, fail, count == 1)
		require.ErrorIs(t, repo.pruneCtx.Err(), context.Canceled)
	}
}

func TestAccountTokenGuardDeletedDuringProbeCannotRestoreState(t *testing.T) {
	account := guardTestAccount(1)
	accounts := &guardMemoryAccounts{items: []Account{account}}
	repo := &guardMemoryRepo{accounts: accounts}
	svc := &AccountTokenGuardService{repo: repo}
	state := AccountTokenGuardState{AccountID: 1, ProbeState: AccountTokenGuardProbeAuth, AccountVersion: guardAccountSnapshot(&account)}
	accounts.mu.Lock()
	accounts.items = nil
	accounts.mu.Unlock()
	require.ErrorIs(t, svc.storeGuardState(context.Background(), &state), ErrAccountTokenGuardStale)
	require.Zero(t, svc.persistStates([]AccountTokenGuardState{state}))
	require.Empty(t, repo.states)
	require.Zero(t, repo.upserts)
}
