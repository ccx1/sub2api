package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestImageSizeImportDefaultsPersistAndRespectExplicitUnlimited(t *testing.T) {
	settings := DefaultAccountImportSettings()
	settings.Enabled = true
	settings.Extra[AccountExtraOpenAIImageSizeTiers] = []string{"2K"}
	for _, explicit := range []bool{false, true} {
		svc, repo := accountImportDefaultTestService(t, settings)
		input := accountImportDefaultTestInput()
		if explicit {
			input.Extra = map[string]any{AccountExtraOpenAIImageSizeTiers: []string{}}
		}
		account, err := svc.CreateAccount(context.Background(), input)
		require.NoError(t, err)
		require.Same(t, account, repo.created)
		require.True(t, repo.created.SupportsOpenAIImageSizeTier("2K"))
		require.Equal(t, explicit, repo.created.SupportsOpenAIImageSizeTier("4K"))
	}
}

func TestImageSizeImportSettingsRejectMalformedTiers(t *testing.T) {
	for _, raw := range []any{nil, "2K", []any{false}, []string{"8K"}} {
		require.Error(t, ValidateOpenAIImageSizeTiersExtra(map[string]any{AccountExtraOpenAIImageSizeTiers: raw}))
	}
}
