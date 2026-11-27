//go:build unit

package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestGrokSearchUsageRejectsMalformedSuccessCounters(t *testing.T) {
	maxInt := int(^uint(0) >> 1)
	for _, field := range []string{`-1`, `0.5`, `"3"`, `true`, `null`, `1e1000000`, fmt.Sprint(uint64(maxInt) + 1)} {
		t.Run(field, func(t *testing.T) {
			usage := gjson.Parse(`{"server_side_tool_usage_details":{"web_search_calls":2,"x_search_calls":` + field + `}}`)
			_, ok := grokSearchCountFromUsage(usage)
			require.False(t, ok, "malformed counters cannot authorize a charge")
			body := `{"output":[{"type":"web_search_call","id":"search-valid","status":"completed"}],"usage":` + usage.Raw + `}`
			require.Equal(t, 1, countGrokNativeSearchCallsFromJSONBytes([]byte(body)), "retain the original completed-item fallback")
		})
	}
	_, ok := grokSearchCountFromUsage(gjson.Parse(fmt.Sprintf(`{"server_side_tool_usage_details":{"web_search_calls":%d,"x_search_calls":1}}`, maxInt)))
	require.False(t, ok, "summing individually valid values cannot overflow")
	count, ok := grokSearchCountFromUsage(gjson.Parse(`{"server_side_tool_usage_details":{"web_search_calls":2e0,"x_search_calls":0}}`))
	require.True(t, ok)
	require.Equal(t, 2, count)
	count, ok = grokSearchCountFromUsage(gjson.Parse(`{"server_side_tool_usage_details":{"x_search_calls":0}}`))
	require.True(t, ok)
	require.Zero(t, count, "explicit zero must override item estimates")
}

type anthropicMetadataBoundaryRepo struct {
	AccountRepository
	accounts []Account
	err      error
}

func (r anthropicMetadataBoundaryRepo) ListSchedulableByGroupID(context.Context, int64) ([]Account, error) {
	return r.accounts, r.err
}

func TestAnthropicMetadataLongContextExpansionHonorsLocalGroupLimits(t *testing.T) {
	const model = "claude-sonnet-4-5"
	account := Account{ID: 17, Platform: PlatformAnthropic, Type: AccountTypeAPIKey}
	account.SetUpstreamModelMetadataSnapshot(UpstreamModelMetadataSnapshot{Models: map[string]UpstreamModelMetadata{
		model: {ID: model, ContextWindow: 1_000_000},
	}})
	group := &Group{ID: 9}
	for _, tc := range []struct {
		name    string
		allowed []string
		routed  []int64
		want    bool
	}{
		{name: "allowed metadata model", want: true},
		{name: "group-scoped account model is restricted", allowed: []string{"claude-other"}},
		{name: "route chooses another account", routed: []int64{18}},
		{name: "route chooses this account", routed: []int64{17}, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate := account
			candidate.AccountGroups = []AccountGroup{{GroupID: group.ID, AllowedModels: tc.allowed}}
			g := *group
			g.ModelRoutingEnabled, g.ModelRouting = len(tc.routed) > 0, map[string][]int64{model: tc.routed}
			svc := &GatewayService{accountRepo: anthropicMetadataBoundaryRepo{accounts: []Account{candidate}}}
			models := svc.ExpandAnthropicLongContextModels(context.Background(), &g, []string{model})
			require.Equal(t, tc.want, slices.Contains(models, model+claudeCodeLongContextModelSuffix))
		})
	}
	svc := &GatewayService{accountRepo: anthropicMetadataBoundaryRepo{err: errors.New("lookup unavailable")}}
	require.Equal(t, []string{model}, svc.ExpandAnthropicLongContextModels(context.Background(), group, []string{model}))
}
