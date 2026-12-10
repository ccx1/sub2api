package service

import (
	"context"
	"fmt"
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAccountImportSchedulingThresholdPersistenceAndPrecedence(t *testing.T) {
	for _, value := range []any{1, 80, 100, nil} {
		t.Run(fmt.Sprint(value), func(t *testing.T) {
			settings := DefaultAccountImportSettings()
			settings.Enabled = true
			settings.Credentials = map[string]any{accountSchedulingThresholdCredentialKey: value}
			svc, repo := accountImportDefaultTestService(t, settings)
			got, err := svc.settingService.GetAccountImportSettings(context.Background())
			require.NoError(t, err)
			require.Contains(t, got.Credentials, accountSchedulingThresholdCredentialKey)
			input := accountImportDefaultTestInput()
			account, err := svc.CreateAccount(context.Background(), input)
			require.NoError(t, err)
			require.Same(t, account, repo.created)
			require.Contains(t, account.Credentials, accountSchedulingThresholdCredentialKey)
			threshold, overridden := accountSchedulingThresholdOverride(account)
			if value == nil {
				require.False(t, overridden)
			} else {
				require.True(t, overridden)
				require.Equal(t, value, threshold)
			}
			input.Credentials[accountSchedulingThresholdCredentialKey] = nil
			prepared, err := svc.applyAccountImportDefaults(context.Background(), input)
			require.NoError(t, err)
			require.Contains(t, prepared.Credentials, accountSchedulingThresholdCredentialKey)
			require.Nil(t, prepared.Credentials[accountSchedulingThresholdCredentialKey])
		})
	}
}

func TestAccountSchedulingThresholdValidation(t *testing.T) {
	for _, value := range []any{0, 101, 1.5, true, math.NaN(), math.Inf(1), []any{80}, "invalid"} {
		require.Error(t, validateAccountSchedulingThresholdCredentials(nil, map[string]any{accountSchedulingThresholdCredentialKey: value}))
	}
	for _, platform := range AllowedSchedulingThresholdPlatforms {
		require.NoError(t, validateAccountSchedulingThresholdCredentials(&Account{Platform: platform}, map[string]any{accountSchedulingThresholdCredentialKey: 100}))
	}
	require.Error(t, validateAccountSchedulingThresholdCredentials(&Account{Platform: PlatformGemini}, map[string]any{accountSchedulingThresholdCredentialKey: 80}))
	require.NoError(t, validateAccountSchedulingThresholdCredentials(&Account{Platform: PlatformGemini}, nil))
}

func TestAccountImportSchedulingThresholdOmittedDisabledAndUnsupported(t *testing.T) {
	settings := DefaultAccountImportSettings()
	settings.Credentials = map[string]any{accountSchedulingThresholdCredentialKey: 80}
	input := &CreateAccountInput{Platform: PlatformGemini}
	applyAccountImportSchedulingThreshold(input, &settings)
	require.Nil(t, input.Credentials)
	svc, _ := accountImportDefaultTestService(t, settings)
	prepared, err := svc.applyAccountImportDefaults(context.Background(), accountImportDefaultTestInput())
	require.NoError(t, err)
	require.NotContains(t, prepared.Credentials, accountSchedulingThresholdCredentialKey)
}
