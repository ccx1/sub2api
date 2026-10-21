package handler

import (
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestSharedImportTimezonePriorityAndValidation(t *testing.T) {
	for _, value := range []string{"UTC", ""} {
		input := service.SharedPoolAccountInput{Platform: service.PlatformOpenAI}
		defaults := sharedImportDefaults{OpenAIRequestTimezone: new("Asia/Shanghai")}
		err := applySharedImportTimezone(&input, defaults, map[string]any{"extra": map[string]any{"openai_request_timezone": value}})
		require.NoError(t, err)
		require.NotNil(t, input.OpenAIRequestTimezone)
		require.Equal(t, value, *input.OpenAIRequestTimezone)
		applySharedAccountImportDefaults(&input, &sharedAccountImportDefaults{OpenAIRequestTimezone: "Europe/London"}, defaults)
		require.Equal(t, value, *input.OpenAIRequestTimezone)
	}
	input := service.SharedPoolAccountInput{Platform: service.PlatformAnthropic}
	require.Error(t, applySharedImportTimezone(&input, sharedImportDefaults{}, map[string]any{"extra": map[string]any{"openai_request_timezone": "UTC"}}))
	input.Platform = service.PlatformOpenAI
	require.Error(t, applySharedImportTimezone(&input, sharedImportDefaults{}, map[string]any{"extra": map[string]any{"openai_request_timezone": false}}))
}
