//go:build sharedpoolintegration

package repository

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestExclusiveSharedPostgresActualCreateActivateAndGuard(t *testing.T) {
	f := sharedAccountPostgresFixture(t)
	ctx := context.Background()
	a := f.account("exclusive-entry")
	a.Extra[service.ExclusiveModeKey] = true
	a.Credentials = map[string]any{"access_token": "fixture-exclusive", "chatgpt_account_id": "account-a", "chatgpt_user_id": "user-a"}
	require.NoError(t, f.repo.CreateSharedAccount(ctx, a, f.owner, "exclusive-fingerprint"))
	r := NewExclusiveHostingRepository(f.db)
	state, err := r.ExclusiveAccountState(ctx, a.ID)
	require.NoError(t, err)
	require.True(t, state.Selected)
	require.False(t, state.Active)
	require.NoError(t, r.SaveSettings(ctx, service.ExclusiveHostingSettings{Enabled: true}))
	codes, err := r.GenerateCodes(ctx, f.owner, service.ExclusiveGenerateInput{Count: 1, Platform: service.PlatformOpenAI, MaxActivations: 1, ValidityDays: 30, WithProxy: true})
	require.NoError(t, err)
	result, err := r.Activate(ctx, service.ExclusiveActivationInput{UserID: f.owner, AccountID: a.ID, Code: codes[0].Code, IdempotencyKey: "full-schema"})
	require.NoError(t, err)
	require.True(t, result.Exclusive.Active)
	require.True(t, result.Exclusive.Usable)
	require.False(t, result.Exclusive.BorrowReady)
	groupRepo := newGroupRepositoryWithSQL(f.client, f.db)
	group, err := groupRepo.GetByIDLite(ctx, result.Exclusive.GroupID)
	require.NoError(t, err)
	require.Equal(t, f.owner, *group.ExclusiveOwnerUserID)
	_, err = protectPrivateUserGroups(ctx, f.client, f.other, []int64{group.ID})
	require.Error(t, err)
	require.Error(t, f.repo.SetSharedAccountState(ctx, a.ID, service.SharedPoolAccountState{OwnerID: f.owner, Enabled: new(true), DispatchConsent: new(true)}))
	require.NoError(t, f.repo.RemoveSharedAccount(ctx, f.owner, a.ID))
	state, err = r.ExclusiveAccountState(ctx, a.ID)
	require.NoError(t, err)
	require.False(t, state.Active)
}
