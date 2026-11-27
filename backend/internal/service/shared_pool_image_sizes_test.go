//go:build unit

package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSharedImageSizesCreatePersistsAndUpdateRequiresOwnership(t *testing.T) {
	svc, repo, input := sharedDailyCooldownFixture()
	input.Platform, input.Type = PlatformOpenAI, AccountTypeOAuth
	input.Credentials = map[string]any{"access_token": "fixture-only"}
	input.OpenAIImageSizeTiers = new([]string{"2K"})
	view, err := svc.Create(t.Context(), 7, input)
	require.NoError(t, err)
	require.Equal(t, []string{"2K"}, view.OpenAIImageSizeTiers)
	require.False(t, repo.accounts.account.SupportsOpenAIImageSizeTier("4K"))
	input.Credentials = nil
	_, err = svc.Update(t.Context(), 8, 1, input)
	require.ErrorIs(t, err, ErrSharedPoolAccountNotFound)
	require.Zero(t, repo.updateCalls)
	input.OpenAIImageSizeTiers = new([]string{})
	_, err = svc.Update(t.Context(), 7, 1, input)
	require.NoError(t, err)
	require.NotNil(t, repo.last.OpenAIImageSizeTiers)
	require.Empty(t, *repo.last.OpenAIImageSizeTiers)
}
