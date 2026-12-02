package lottery

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func typedFragmentConfig() Config {
	b := "B"
	cfg := testConfig(Prize{ID: "none", Name: "谢谢参与", Type: PrizeNone, Probability: 100, Enabled: true})
	cfg.Enabled = false
	cfg.FragmentTypes = []FragmentType{{ID: "A", Name: "青铜碎片", Enabled: true}, {ID: "B", Name: "白银碎片", Enabled: true}}
	cfg.FragmentRules = []FragmentExchangeRule{
		{ID: "a-b", Name: "合成白银", Version: 1, Enabled: true, SourceFragmentID: "A", Required: 100, RewardType: PrizeFragment, TargetFragmentID: &b, TargetFragmentCount: 1},
		{ID: "b-usd", Name: "白银换余额", Version: 1, Enabled: true, SourceFragmentID: "B", Required: 10, RewardType: PrizeBalance, Balance: 2},
	}
	return cfg
}

func TestFragmentConfigMultiLevelValidationAndCycles(t *testing.T) {
	cfg := typedFragmentConfig()
	require.NoError(t, validateConfig(cfg))
	a := "A"
	reverse := FragmentExchangeRule{ID: "reverse", Name: "反向", Enabled: true, SourceFragmentID: "B", Required: 1, RewardType: PrizeFragment, TargetFragmentID: &a, TargetFragmentCount: 100}
	cfg.FragmentRules = append(cfg.FragmentRules, reverse)
	require.ErrorContains(t, validateConfig(cfg), "循环")
	cfg.FragmentRules[2].Enabled = false
	require.NoError(t, validateConfig(cfg))
	cfg.FragmentRules[2].SourceFragmentID = "removed"
	require.NoError(t, validateConfig(cfg), "disabled historical rules can reference removed types")
	cfg.FragmentRules[2].TargetFragmentID = stringPointer("removed")
	require.ErrorContains(t, validateConfig(cfg), "不同")
}

func stringPointer(s string) *string { return &s }

func TestFragmentConfigRejectsInvalidTypesRulesAndCounts(t *testing.T) {
	tests := []struct {
		name string
		edit func(*Config)
	}{
		{"duplicate type", func(c *Config) { c.FragmentTypes = append(c.FragmentTypes, c.FragmentTypes[0]) }},
		{"duplicate rule", func(c *Config) { c.FragmentRules = append(c.FragmentRules, c.FragmentRules[0]) }},
		{"missing source", func(c *Config) { c.FragmentRules[0].SourceFragmentID = "missing" }},
		{"disabled target", func(c *Config) { c.FragmentTypes[1].Enabled = false }},
		{"same target", func(c *Config) { c.FragmentRules[0].TargetFragmentID = stringPointer("A") }},
		{"zero required", func(c *Config) { c.FragmentRules[0].Required = 0 }},
		{"zero target", func(c *Config) { c.FragmentRules[0].TargetFragmentCount = 0 }},
		{"too many target", func(c *Config) { c.FragmentRules[0].TargetFragmentCount = 1000001 }},
		{"fragment and balance", func(c *Config) { c.FragmentRules[0].Balance = 1 }},
		{"balance precision", func(c *Config) { c.FragmentRules[1].Balance = .000000001 }},
		{"balance and target", func(c *Config) { c.FragmentRules[1].TargetFragmentID = stringPointer("A") }},
		{"enabled prize missing kind", func(c *Config) {
			c.Prizes[0] = Prize{ID: "f", Name: "碎片", Type: PrizeFragment, FragmentID: "missing", FragmentCount: 2, Probability: 100, Enabled: true}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { c := typedFragmentConfig(); tt.edit(&c); require.Error(t, validateConfig(c)) })
	}
}

func TestFragmentConfigLegacyNormalizationAndEmptyAuthority(t *testing.T) {
	cfg := testConfig(Prize{ID: "fragment", Name: "碎片", Type: PrizeFragment, FragmentCount: 2, Enabled: true, Probability: 100})
	normalizeFragments(&cfg)
	require.Len(t, cfg.FragmentTypes, 1)
	require.Equal(t, DefaultFragmentID, cfg.Prizes[0].FragmentID)
	require.Equal(t, DefaultFragmentName, cfg.Prizes[0].FragmentName)
	require.Equal(t, LegacyFragmentRuleID, cfg.FragmentRules[0].ID)
	old := cfg
	raw, err := json.Marshal(cfg)
	require.NoError(t, err)
	var request Config
	require.NoError(t, json.Unmarshal(raw, &request))
	request.FragmentRule.Enabled = true
	requested := request.FragmentRule
	prepareFragments(&request)
	reconcileLegacyInput(&request, old, requested)
	require.True(t, request.FragmentRules[0].Enabled)
	request.FragmentTypes = []FragmentType{}
	request.FragmentRules = []FragmentExchangeRule{}
	request.Prizes = []Prize{{ID: "none", Name: "未中奖", Type: PrizeNone, Probability: 100, Enabled: true}}
	prepareFragments(&request)
	reconcileLegacyInput(&request, old, requested)
	require.Empty(t, request.FragmentTypes)
	require.Empty(t, request.FragmentRules)
	require.False(t, request.FragmentRule.Enabled)
	require.NoError(t, validateConfig(request))
}
