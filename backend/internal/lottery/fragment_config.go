package lottery

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"
)

var fragmentIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,99}$`)

func validateFragmentConfig(cfg Config) error {
	if cfg.FragmentTypes == nil && cfg.FragmentRules == nil {
		return nil
	}
	if len(cfg.FragmentTypes) > 100 || len(cfg.FragmentRules) > 200 {
		return invalid("碎片种类或兑换规则过多")
	}
	types := map[string]FragmentType{}
	for _, t := range cfg.FragmentTypes {
		if !fragmentIDPattern.MatchString(t.ID) || strings.TrimSpace(t.Name) == "" || utf8.RuneCountInString(t.Name) > 100 || utf8.RuneCountInString(t.Description) > 500 {
			return invalid("碎片种类编号、名称或描述无效")
		}
		if _, exists := types[t.ID]; exists {
			return invalid("碎片种类编号重复")
		}
		types[t.ID] = t
	}
	seen := map[string]bool{}
	for _, r := range cfg.FragmentRules {
		if !fragmentIDPattern.MatchString(r.ID) || strings.TrimSpace(r.Name) == "" || utf8.RuneCountInString(r.Name) > 100 {
			return invalid("兑换规则编号或名称无效")
		}
		if seen[r.ID] {
			return invalid("兑换规则编号重复")
		}
		seen[r.ID] = true
		if err := validateFragmentRule(r, types); err != nil {
			return err
		}
	}
	for _, p := range cfg.Prizes {
		if p.Type != PrizeFragment {
			continue
		}
		id, _ := fragmentIdentity(p.FragmentID, p.FragmentName)
		t, ok := types[id]
		if !fragmentIDPattern.MatchString(id) || p.Enabled && !p.DisplayOnly && (!ok || !t.Enabled) {
			return invalid("碎片奖品须引用有效且启用的碎片种类")
		}
	}
	return validateFragmentCycles(cfg.FragmentRules)
}

func validateFragmentRule(r FragmentExchangeRule, types map[string]FragmentType) error {
	source, ok := types[r.SourceFragmentID]
	if !fragmentIDPattern.MatchString(r.SourceFragmentID) || r.Enabled && (!ok || !source.Enabled) {
		return invalid("兑换来源碎片不存在或已停用")
	}
	if r.Required < 1 || r.Required > 1000000 {
		return invalid("兑换所需碎片须为 1–1000000")
	}
	switch r.RewardType {
	case PrizeBalance:
		if !precise(r.Balance, 8) || r.Balance <= 0 || r.Balance > 1e8 {
			return invalid("兑换余额须为正数，最多八位小数")
		}
		if r.TargetFragmentID != nil || r.TargetFragmentCount != 0 {
			return invalid("余额兑换不能同时发放目标碎片")
		}
	case PrizeFragment:
		if r.TargetFragmentID == nil || *r.TargetFragmentID == r.SourceFragmentID {
			return invalid("碎片兑换须选择不同的目标种类")
		}
		target, ok := types[*r.TargetFragmentID]
		if !fragmentIDPattern.MatchString(*r.TargetFragmentID) || r.Enabled && (!ok || !target.Enabled) {
			return invalid("目标碎片不存在或已停用")
		}
		if r.TargetFragmentCount < 1 || r.TargetFragmentCount > 1000000 || r.Balance != 0 {
			return invalid("目标碎片数量须为 1–1000000，且余额奖励为 0")
		}
	default:
		return invalid("不支持的碎片兑换奖励类型")
	}
	return nil
}

func validateFragmentCycles(rules []FragmentExchangeRule) error {
	edges := map[string][]string{}
	for _, r := range rules {
		if r.Enabled && r.RewardType == PrizeFragment && r.TargetFragmentID != nil {
			edges[r.SourceFragmentID] = append(edges[r.SourceFragmentID], *r.TargetFragmentID)
		}
	}
	state := map[string]int{}
	var visit func(string) bool
	visit = func(id string) bool {
		if state[id] == 1 {
			return false
		}
		if state[id] == 2 {
			return true
		}
		state[id] = 1
		for _, next := range edges[id] {
			if !visit(next) {
				return false
			}
		}
		state[id] = 2
		return true
	}
	for id := range edges {
		if !visit(id) {
			return invalid("启用的碎片兑换不能形成循环")
		}
	}
	return nil
}

func sameFragmentRule(a, b FragmentExchangeRule) bool {
	a.Version = 0
	b.Version = 0
	ar, _ := json.Marshal(a)
	br, _ := json.Marshal(b)
	return string(ar) == string(br)
}

func (s *Service) saveFragmentConfig(ctx context.Context, input *Config, old Config) error {
	for i := range input.FragmentTypes {
		input.FragmentTypes[i].Name = strings.TrimSpace(input.FragmentTypes[i].Name)
		input.FragmentTypes[i].Description = strings.TrimSpace(input.FragmentTypes[i].Description)
	}
	if err := s.saveFragmentRegistry(ctx, input.FragmentTypes); err != nil {
		return err
	}
	rows, err := s.conn(ctx).QueryContext(ctx, `SELECT rule_id,version,rule FROM lottery_fragment_rule_versions FOR UPDATE`)
	if err != nil {
		return err
	}
	stored := map[string]FragmentExchangeRule{}
	for rows.Next() {
		var id string
		var version int64
		var raw []byte
		if err = rows.Scan(&id, &version, &raw); err != nil {
			rows.Close()
			return err
		}
		r, err := decode[FragmentExchangeRule](raw)
		if err != nil {
			rows.Close()
			return err
		}
		r.Version = version
		stored[id] = r
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, r := range old.FragmentRules {
		if _, ok := stored[r.ID]; !ok {
			stored[r.ID] = r
		}
	}
	seen := map[string]bool{}
	for i, r := range input.FragmentRules {
		seen[r.ID] = true
		r.Name = strings.TrimSpace(r.Name)
		r.Version = 1
		if previous, ok := stored[r.ID]; ok {
			r.Version = previous.Version
			if !sameFragmentRule(r, previous) {
				r.Version++
			}
		}
		if err = s.saveFragmentRule(ctx, r); err != nil {
			return err
		}
		input.FragmentRules[i] = r
	}
	for id, r := range stored {
		if !seen[id] && r.Enabled {
			r.Enabled = false
			r.Version++
			if err = s.saveFragmentRule(ctx, r); err != nil {
				return err
			}
		}
	}
	syncLegacyRule(input)
	return nil
}

func (s *Service) saveFragmentRule(ctx context.Context, r FragmentExchangeRule) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = s.conn(ctx).ExecContext(ctx, `INSERT INTO lottery_fragment_rule_versions(rule_id,version,rule) VALUES($1,$2,$3)
		ON CONFLICT(rule_id) DO UPDATE SET version=EXCLUDED.version,rule=EXCLUDED.rule,updated_at=NOW()`, r.ID, r.Version, string(raw))
	return err
}

func (s *Service) saveFragmentRegistry(ctx context.Context, types []FragmentType) error {
	if _, err := s.conn(ctx).ExecContext(ctx, `UPDATE lottery_fragment_types SET enabled=FALSE,updated_at=NOW()`); err != nil {
		return err
	}
	for _, t := range types {
		_, err := s.conn(ctx).ExecContext(ctx, `INSERT INTO lottery_fragment_types(fragment_id,name,description,enabled) VALUES($1,$2,$3,$4)
			ON CONFLICT(fragment_id) DO UPDATE SET name=EXCLUDED.name,description=EXCLUDED.description,enabled=EXCLUDED.enabled,updated_at=NOW()`, t.ID, t.Name, t.Description, t.Enabled)
		if err != nil {
			return err
		}
	}
	return nil
}
