package handler

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestSharedImportImageSizesPriorityAndPlatform(t *testing.T) {
	for _, file := range []bool{false, true} {
		input := service.SharedPoolAccountInput{Platform: service.PlatformOpenAI}
		defaults := sharedImportDefaults{OpenAIImageSizeTiers: new([]string{"2K"})}
		object := map[string]any{}
		if file {
			object["extra"] = map[string]any{service.AccountExtraOpenAIImageSizeTiers: []any{}}
		}
		require.NoError(t, applySharedImportImageSizes(&input, defaults, object))
		applySharedAccountImportDefaults(&input, &sharedAccountImportDefaults{OpenAIImageSizeTiers: []string{"4K"}}, defaults)
		if file {
			require.Empty(t, *input.OpenAIImageSizeTiers)
		} else {
			require.Equal(t, []string{"2K"}, *input.OpenAIImageSizeTiers)
		}
	}
	input := service.SharedPoolAccountInput{Platform: service.PlatformGemini}
	require.Error(t, applySharedImportImageSizes(&input, sharedImportDefaults{}, map[string]any{"extra": map[string]any{service.AccountExtraOpenAIImageSizeTiers: []string{"2K"}}}))
}
