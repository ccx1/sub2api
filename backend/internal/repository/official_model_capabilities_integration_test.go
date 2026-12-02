//go:build integration

package repository

import (
	"fmt"
	"testing"

	dbaccountgroup "github.com/Wei-Shaw/sub2api/ent/accountgroup"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestOfficialSharedModelCapabilitiesPostgresPersistence(t *testing.T) {
	ctx := t.Context()
	client := testEntClient(t)
	owner := mustCreateUser(t, client, &service.User{Email: uuid.NewString() + "@example.com"})
	group, err := client.Group.Create().SetName(uuid.NewString()).SetPlatform(service.PlatformOpenAI).SetIsSharedPool(true).Save(ctx)
	require.NoError(t, err)
	a := &service.Account{Name: "vision-shared", Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth,
		Credentials: map[string]any{"access_token": "fixture-only"}, Concurrency: 3, Priority: 50, Status: service.StatusActive, Schedulable: true,
		GroupIDs: []int64{group.ID}, Extra: map[string]any{service.SharedPoolOwnerKey: owner.ID, service.SharedPoolEnabledKey: true,
			service.SharedPoolAdminDisabledKey: false, service.SharedPoolDispatchConsentKey: true, service.ImageInputModelsExtraKey: []string{"vision-a"}}}
	repo := NewSharedPoolRepository(client, integrationDB, nil)
	require.NoError(t, repo.CreateSharedAccount(ctx, a, owner.ID, uuid.NewString()))
	saved, err := client.Account.Get(ctx, a.ID)
	require.NoError(t, err)
	require.Equal(t, []string{"vision-a"}, service.AccountDeclaredImageInputModels(&service.Account{Extra: saved.Extra}))
	links, err := client.AccountGroup.Query().Where(dbaccountgroup.AccountIDEQ(a.ID)).Count(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, links)
	record, err := repo.GetSharedAccount(ctx, owner.ID, a.ID)
	require.NoError(t, err)
	require.Equal(t, owner.ID, record.OwnerUserID)
	input := service.SharedPoolAccountUpdate{Name: "updated", Concurrency: 3, ImageInputModels: new([]string{})}
	t.Run("late_write_rollback", func(t *testing.T) {
		atomicBillingRejectTrigger(t, "accounts", fmt.Sprintf("NEW.id=%d AND NEW.extra->'image_input_models'='[]'::jsonb", a.ID))
		require.Error(t, repo.UpdateSharedAccount(ctx, owner.ID, a.ID, input))
		saved, err := client.Account.Get(ctx, a.ID)
		require.NoError(t, err)
		require.Equal(t, "vision-shared", saved.Name)
		require.Equal(t, []string{"vision-a"}, service.AccountDeclaredImageInputModels(&service.Account{Extra: saved.Extra}))
	})
	require.NoError(t, repo.UpdateSharedAccount(ctx, owner.ID, a.ID, input))
	saved, err = client.Account.Get(ctx, a.ID)
	require.NoError(t, err)
	require.Equal(t, "updated", saved.Name)
	require.Empty(t, service.AccountDeclaredImageInputModels(&service.Account{Extra: saved.Extra}))
	_, err = repo.GetSharedAccount(ctx, owner.ID+1, a.ID)
	require.ErrorIs(t, err, service.ErrSharedPoolAccountNotFound)
}
