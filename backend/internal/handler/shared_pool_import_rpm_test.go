package handler

import (
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestSharedImportOpenAIRPMPriorityAndSpecialRouteDefaults(t *testing.T) {
	input := service.SharedPoolAccountInput{Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth}
	choices := sharedImportDefaults{OpenAIRPMLimit: new(50)}
	require.NoError(t, applySharedImportRPMLimit(&input, choices, map[string]any{"extra": map[string]any{"base_rpm": json.Number("0")}}))
	applySharedAccountImportDefaults(&input, &sharedAccountImportDefaults{OpenAIRPMLimit: new(25)}, choices)
	require.Zero(t, *input.OpenAIRPMLimit)
	input.OpenAIRPMLimit = nil
	applySharedAccountImportDefaults(&input, &sharedAccountImportDefaults{OpenAIRPMLimit: new(25)}, sharedImportDefaults{})
	require.Equal(t, 25, *input.OpenAIRPMLimit)
	input.OpenAIRPMLimit, input.ExcelBPSEnabled = nil, new(true)
	applySharedAccountImportDefaults(&input, &sharedAccountImportDefaults{OpenAIRPMLimit: new(25)}, sharedImportDefaults{})
	require.Nil(t, input.OpenAIRPMLimit, "特殊路由不继承原生RPM默认")
	for _, value := range []any{true, json.Number("-1"), json.Number("1.5")} {
		require.Error(t, applySharedImportRPMLimit(&input, choices, map[string]any{"extra": map[string]any{"base_rpm": value}}))
	}
}
