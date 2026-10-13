package handler

import (
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestSharedImportVM2APIDefaultAndExplicitLocal(t *testing.T) {
	defaults := &sharedAccountImportDefaults{ExecutionMode: "vm2api", VM2APIConnectionID: "primary", CodexTicketEnabled: true}
	for _, platform := range []string{service.PlatformOpenAI, service.PlatformAnthropic} {
		input := service.SharedPoolAccountInput{Platform: platform, Type: service.AccountTypeOAuth}
		applySharedAccountImportDefaults(&input, defaults, sharedImportDefaults{})
		require.Equal(t, "vm2api", *input.ExecutionMode)
		require.Equal(t, "primary", *input.VM2APIConnectionID)
		if platform == service.PlatformOpenAI {
			require.NotNil(t, input.CodexTicketEnabled)
			require.False(t, *input.CodexTicketEnabled)
		} else {
			require.Nil(t, input.CodexTicketEnabled)
		}
		input = service.SharedPoolAccountInput{Platform: platform, Type: service.AccountTypeOAuth, ExecutionMode: new("local")}
		applySharedAccountImportDefaults(&input, defaults, sharedImportDefaults{})
		require.Equal(t, "local", *input.ExecutionMode)
		require.Nil(t, input.VM2APIConnectionID)
	}
}

func TestSharedImportVM2APIFileChoiceOverridesBatch(t *testing.T) {
	entry := normalizeSharedImportEntry(map[string]any{"platform": "openai", "type": "oauth", "name": "test", "credentials": map[string]any{"access_token": "fixture"}, "extra": map[string]any{"execution_mode": "local"}}, sharedImportDefaults{ExecutionMode: new("vm2api"), VM2APIConnectionID: new("primary")}, 1, "source")
	require.Empty(t, entry.item.Message)
	require.Equal(t, "local", *entry.input.ExecutionMode)
	applySharedAccountImportDefaults(&entry.input, &sharedAccountImportDefaults{ExecutionMode: "vm2api", VM2APIConnectionID: "primary"}, sharedImportDefaults{ExecutionMode: new("vm2api")})
	require.Equal(t, "local", *entry.input.ExecutionMode)
}
