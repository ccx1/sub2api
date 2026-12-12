//go:build unit

package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMaxUsageEffortKeepsProviderScopesSeparate(t *testing.T) {
	for _, tc := range []struct {
		model string
		want  string
	}{
		{model: "mistral-small-latest", want: "xhigh"},
		{model: "provider/MISTRAL_SMALL_LATEST", want: "xhigh"},
		{model: "zai-glm-5-3-flash-latest", want: "xhigh"},
		{model: "provider/zai_glm_5_3_flash_latest", want: "xhigh"},
		{model: "zai-glm-5-3", want: "max"},
		{model: "provider/zai_glm_5_3_flash", want: "max"},
		{model: "deepseek-v4-1-flash-1017", want: "max"},
		{model: "gpt-6.3-astra", want: "max"},
		{model: "provider/gpt-7-next", want: "max"},
		{model: "gpt-6.20-astra", want: "max"},
		{model: "glm-5.3-flash", want: "max"},
		{model: "kimi-k2", want: "max"},
	} {
		t.Run(tc.model, func(t *testing.T) {
			got := extractOpenAIReasoningEffortFromBody([]byte(`{"reasoning_effort":"max"}`), tc.model)
			require.NotNil(t, got)
			require.Equal(t, tc.want, *got)
			got = extractOpenAIReasoningEffortFromBody([]byte(`{"reasoning":{"effort":"high"}}`), tc.model)
			require.NotNil(t, got)
			require.Equal(t, "high", *got)
		})
	}
}
