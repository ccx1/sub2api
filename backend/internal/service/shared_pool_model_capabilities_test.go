//go:build unit

package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSharedModelCapabilitiesCreateUpdateAndOwner(t *testing.T) {
	svc, repo, input := sharedDailyCooldownFixture()
	input.Platform, input.Type = PlatformOpenAI, AccountTypeOAuth
	input.Credentials = map[string]any{"access_token": "fixture-only"}
	input.ImageInputModels = new([]string{" vision-a ", "VISION-A", ""})
	view, err := svc.Create(t.Context(), 7, input)
	require.NoError(t, err)
	require.Equal(t, []string{"vision-a"}, view.ImageInputModels)
	require.True(t, accountDeclaresImageInputModel(repo.accounts.account, "vision-a"))
	require.Equal(t, int64(7), repo.accounts.account.Extra[SharedPoolOwnerKey])
	account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Extra: map[string]any{imageInputModelsExtraKey: []string{"vision-a"}}}
	update, _ := newSharedTicketService(account)
	updateRepo := update.repo.(*sharedPoolRepoStub)
	in := SharedPoolAccountInput{Name: "mine", Platform: PlatformOpenAI, Type: AccountTypeOAuth, Concurrency: 2}
	_, err = update.Update(t.Context(), 7, 1, in)
	require.NoError(t, err)
	require.Nil(t, updateRepo.lastUpdate.ImageInputModels)
	in.ImageInputModels = new([]string{})
	_, err = update.Update(t.Context(), 7, 1, in)
	require.NoError(t, err)
	require.NotNil(t, updateRepo.lastUpdate.ImageInputModels)
	require.Empty(t, *updateRepo.lastUpdate.ImageInputModels)
	before := updateRepo.updateCalls
	_, err = update.Update(t.Context(), 8, 1, in)
	require.ErrorIs(t, err, ErrSharedPoolAccountNotFound)
	require.Equal(t, before, updateRepo.updateCalls)
}
