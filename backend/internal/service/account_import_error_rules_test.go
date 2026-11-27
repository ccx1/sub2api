package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAccountImportErrorRulesSaveCreateAndExplicitOverride(t *testing.T) {
	settings := DefaultAccountImportSettings()
	settings.Enabled = true
	settings.ErrorRules = &AccountImportErrorRules{Enabled: true, Rules: []TempUnschedulableRule{{ErrorCode: 503, Keywords: []string{"overloaded"}, DurationMinutes: 5, Scope: TempUnschedScopeModel, StreamTiming: TempUnschedStreamAfter, TriggerCount: 3, TriggerWindow: 10}}}
	for _, explicit := range []bool{false, true} {
		svc, repo := accountImportDefaultTestService(t, settings)
		input := accountImportDefaultTestInput()
		if explicit {
			input.Credentials["temp_unschedulable_enabled"] = false
		}
		a, err := svc.CreateAccount(context.Background(), input)
		require.NoError(t, err)
		require.Same(t, a, repo.created)
		require.Equal(t, !explicit, a.IsTempUnschedulableEnabled())
		if !explicit {
			require.Equal(t, TempUnschedScopeModel, a.GetTempUnschedulableRules()[0].Scope)
			require.Equal(t, TempUnschedStreamAfter, a.GetTempUnschedulableRules()[0].StreamTiming)
			require.Equal(t, 3, a.GetTempUnschedulableRules()[0].NormalizedTriggerCount())
			require.Equal(t, 10, a.GetTempUnschedulableRules()[0].TriggerWindow)
		}
	}
	settings.ErrorRules.Rules[0].Scope = "unknown"
	require.Error(t, normalizeAccountImportSettings(&settings))
}
