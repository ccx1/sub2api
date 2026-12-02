package handler

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestSharedImportModelCapabilitiesPriorityAndValidation(t *testing.T) {
	for _, file := range []bool{false, true} {
		input := service.SharedPoolAccountInput{Platform: service.PlatformOpenAI}
		choices := sharedImportDefaults{ImageInputModels: new([]string{"chosen-model"})}
		object := map[string]any{}
		if file {
			object["extra"] = map[string]any{service.ImageInputModelsExtraKey: []any{}}
		}
		require.NoError(t, applySharedImportImageInputModels(&input, choices, object))
		applySharedAccountImportDefaults(&input, &sharedAccountImportDefaults{ImageInputModels: []string{"global-model"}}, choices)
		if file {
			require.Empty(t, *input.ImageInputModels)
		} else {
			require.Equal(t, []string{"chosen-model"}, *input.ImageInputModels)
		}
	}
	input := service.SharedPoolAccountInput{Platform: service.PlatformOpenAI}
	applySharedAccountImportDefaults(&input, &sharedAccountImportDefaults{ImageInputModels: []string{"global-model"}}, sharedImportDefaults{})
	require.Equal(t, []string{"global-model"}, *input.ImageInputModels)
	for _, raw := range []any{nil, "wrong", []any{7}} {
		require.Error(t, applySharedImportImageInputModels(&input, sharedImportDefaults{}, map[string]any{"extra": map[string]any{service.ImageInputModelsExtraKey: raw}}))
	}
	input.Platform = service.PlatformGemini
	require.Error(t, applySharedImportImageInputModels(&input, sharedImportDefaults{}, map[string]any{"extra": map[string]any{service.ImageInputModelsExtraKey: []any{}}}))
}
