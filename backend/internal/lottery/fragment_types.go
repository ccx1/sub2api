package lottery

import "strings"

const (
	DefaultFragmentID    = "default"
	DefaultFragmentName  = "通用碎片"
	LegacyFragmentRuleID = "legacy"
)

type FragmentType struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
}

type FragmentExchangeRule struct {
	ID                  string  `json:"id"`
	Name                string  `json:"name"`
	Version             int64   `json:"version"`
	Enabled             bool    `json:"enabled"`
	SourceFragmentID    string  `json:"source_fragment_id"`
	Required            int64   `json:"required"`
	RewardType          string  `json:"reward_type"`
	Balance             float64 `json:"balance"`
	TargetFragmentID    *string `json:"target_fragment_id"`
	TargetFragmentCount int64   `json:"target_fragment_count"`
}

type FragmentWallet struct {
	FragmentID   string `json:"fragment_id"`
	FragmentName string `json:"fragment_name"`
	Balance      int64  `json:"balance"`
	Enabled      bool   `json:"enabled"`
}

func legacyExchangeRule(r FragmentRule) FragmentExchangeRule {
	return FragmentExchangeRule{ID: LegacyFragmentRuleID, Name: "通用碎片兑换余额", Version: r.Version, Enabled: r.Enabled, SourceFragmentID: DefaultFragmentID, Required: r.Required, RewardType: PrizeBalance, Balance: r.Balance}
}

func fragmentTypeMap(types []FragmentType) map[string]FragmentType {
	out := make(map[string]FragmentType, len(types))
	for _, t := range types {
		out[t.ID] = t
	}
	return out
}

func fragmentIdentity(id, name string) (string, string) {
	if id == "" {
		id = DefaultFragmentID
	}
	if name == "" && id == DefaultFragmentID {
		name = DefaultFragmentName
	}
	return id, name
}

func normalizeFragments(cfg *Config) {
	if cfg.FragmentTypes == nil {
		cfg.FragmentTypes = []FragmentType{{ID: DefaultFragmentID, Name: DefaultFragmentName, Enabled: true}}
	}
	if cfg.FragmentRules == nil {
		cfg.FragmentRules = []FragmentExchangeRule{legacyExchangeRule(cfg.FragmentRule)}
		mirror := cfg.FragmentRule
		cfg.legacyFragmentMirror = &mirror
	}
	for i := range cfg.FragmentTypes {
		cfg.FragmentTypes[i].Name = strings.TrimSpace(cfg.FragmentTypes[i].Name)
		cfg.FragmentTypes[i].Description = strings.TrimSpace(cfg.FragmentTypes[i].Description)
	}
	for i := range cfg.FragmentRules {
		cfg.FragmentRules[i].Name = strings.TrimSpace(cfg.FragmentRules[i].Name)
	}
	types := fragmentTypeMap(cfg.FragmentTypes)
	for i, p := range cfg.Prizes {
		if p.Type == PrizeFragment {
			p.FragmentID, p.FragmentName = fragmentIdentity(p.FragmentID, p.FragmentName)
			if t, ok := types[p.FragmentID]; ok {
				p.FragmentName = t.Name
			}
			cfg.Prizes[i] = p
		}
	}
	syncLegacyRule(cfg)
	mirror := cfg.FragmentRule
	cfg.legacyFragmentMirror = &mirror
}

func prepareFragments(cfg *Config) {
	if mirror := cfg.legacyFragmentMirror; mirror != nil && cfg.FragmentRule != *mirror {
		for i, r := range cfg.FragmentRules {
			if r.ID == LegacyFragmentRuleID && r == legacyExchangeRule(*mirror) {
				cfg.FragmentRules[i] = legacyExchangeRule(cfg.FragmentRule)
			}
		}
	}
	normalizeFragments(cfg)
}

func syncLegacyRule(cfg *Config) {
	cfg.FragmentRule.Enabled = false
	for _, r := range cfg.FragmentRules {
		if r.ID == LegacyFragmentRuleID && r.SourceFragmentID == DefaultFragmentID && r.RewardType == PrizeBalance {
			cfg.FragmentRule = FragmentRule{Version: r.Version, Enabled: r.Enabled, Required: r.Required, Balance: r.Balance}
			return
		}
	}
}

func reconcileLegacyInput(input *Config, old Config, requested FragmentRule) {
	if requested == old.FragmentRule || len(input.FragmentRules) != len(old.FragmentRules) {
		return
	}
	for i, r := range input.FragmentRules {
		if r.Version != old.FragmentRules[i].Version || !sameFragmentRule(r, old.FragmentRules[i]) {
			return
		}
	}
	for i, r := range input.FragmentRules {
		if r.ID == LegacyFragmentRuleID && r.SourceFragmentID == DefaultFragmentID && r.RewardType == PrizeBalance {
			input.FragmentRules[i] = legacyExchangeRule(requested)
			syncLegacyRule(input)
			return
		}
	}
}
