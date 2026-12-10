//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/poolguard"
	"github.com/stretchr/testify/require"
)

func poolGuardTestPolicy() map[string]any {
	return map[string]any{"enabled": true, "threshold_percent": 90, "window_minutes": 5, "min_samples": 20}
}

func TestPoolErrorGuardImportDefaultsRoundTripAndCreate(t *testing.T) {
	settings := DefaultAccountImportSettings()
	settings.Enabled, settings.CodexTicketEnabled, settings.ProtectionEnabled = true, false, false
	settings.Credentials = map[string]any{"pool_mode": true, poolguard.CredentialKey: poolGuardTestPolicy()}
	svc, repo := accountImportSettingsService(t, settings)
	saved, err := svc.UpdateAccountImportSettings(context.Background(), settings)
	require.NoError(t, err)
	require.NotEmpty(t, repo.raw)
	loaded, err := svc.GetAccountImportSettings(context.Background())
	require.NoError(t, err)
	savedPolicy, err := poolguard.Parse(saved.Credentials[poolguard.CredentialKey])
	require.NoError(t, err)
	loadedPolicy, err := poolguard.Parse(loaded.Credentials[poolguard.CredentialKey])
	require.NoError(t, err)
	require.Equal(t, savedPolicy, loadedPolicy)
	require.Equal(t, saved.Credentials["pool_mode"], loaded.Credentials["pool_mode"])
	admin, accounts := accountImportDefaultTestService(t, *loaded)
	input := accountImportDefaultTestInput()
	input.Platform, input.Type = PlatformAnthropic, AccountTypeAPIKey
	input.Credentials = map[string]any{"api_key": "fixture-key"}
	created, err := admin.CreateAccount(context.Background(), input)
	require.NoError(t, err)
	require.Same(t, created, accounts.created)
	p, err := poolguard.Parse(created.Credentials[poolguard.CredentialKey])
	require.NoError(t, err)
	require.True(t, p.Enabled)
	require.Equal(t, true, created.Credentials["pool_mode"])
}

func TestPoolErrorGuardImportExplicitOffAndUnsupportedAccount(t *testing.T) {
	settings := DefaultAccountImportSettings()
	settings.Credentials = map[string]any{"pool_mode": true, poolguard.CredentialKey: poolGuardTestPolicy()}
	input := &CreateAccountInput{Type: AccountTypeAPIKey, Credentials: map[string]any{"pool_mode": false, poolguard.CredentialKey: map[string]any{"enabled": false}}}
	applyAccountImportPoolGuardDefaults(input, &settings)
	require.Equal(t, false, input.Credentials["pool_mode"])
	p, err := poolguard.Parse(input.Credentials[poolguard.CredentialKey])
	require.NoError(t, err)
	require.False(t, p.Enabled)
	for _, kind := range []string{AccountTypeOAuth, AccountTypeBedrock} {
		input = &CreateAccountInput{Type: kind}
		applyAccountImportPoolGuardDefaults(input, &settings)
		require.Empty(t, input.Credentials)
		require.Error(t, validateAccountPoolErrorGuard(&Account{Type: kind, Credentials: settings.Credentials}))
	}
}

func TestPoolErrorGuardValidationBoundaries(t *testing.T) {
	require.NoError(t, ValidatePoolErrorGuard(nil))
	for _, raw := range []any{true, map[string]any{"enabled": true}, map[string]any{"enabled": true, "threshold_percent": 90.001, "window_minutes": 5, "min_samples": 20}} {
		require.Error(t, ValidatePoolErrorGuard(map[string]any{poolguard.CredentialKey: raw}))
	}
	require.Error(t, ValidatePoolErrorGuard(map[string]any{"pool_mode": "true"}))
}
