//go:build unit

package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGPT63AliasesTakePrecedenceOverGenericGPT6(t *testing.T) {
	for _, model := range []string{
		"gpt-6.3-astra",
		"openai/GPT-6.3-ASTRA",
		"gpt-6.3-astra-2026-12-11",
		"openai/gpt-6.3-astra-high",
		"gpt-6.3-astra-max",
		"gpt-6.3-astra-openai-compact",
	} {
		t.Run(model, func(t *testing.T) {
			require.Equal(t, "gpt-6.3-astra", normalizeKnownOpenAICodexModel(model))
		})
	}
	for _, model := range []string{"gpt-6.2-astra-pro", "openai/GPT-6.2-ASTRA-PRO-max"} {
		require.Equal(t, "gpt-6.2-astra-pro", normalizeKnownOpenAICodexModel(model))
	}
}

func TestGPT63AliasesKeepUnknownNamesUnclassified(t *testing.T) {
	for _, model := range []string{
		"gpt-6.3-astra-preview",
		"gpt-6.3-astra-ultra",
		"gpt-6.3-astra-persistent",
		"gpt-6.3-foo",
	} {
		t.Run(model, func(t *testing.T) {
			require.Empty(t, normalizeKnownOpenAICodexModel(model))
		})
	}
}
