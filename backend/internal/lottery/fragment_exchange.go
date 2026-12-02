package lottery

import (
	"context"
	"errors"
)

func (s *Service) ExchangeByRule(ctx context.Context, userID int64, key, ruleID string, version int64) (*ExchangeRecord, error) {
	if !fragmentIDPattern.MatchString(ruleID) || version < 1 {
		return nil, invalid("碎片兑换规则无效")
	}
	var record ExchangeRecord
	var prize Prize
	var granted bool
	err := s.withTx(ctx, func(txCtx context.Context) error {
		granted = false
		op, err := s.claim(txCtx, "exchange", userID, key, struct {
			RuleID  string `json:"rule_id"`
			Version int64  `json:"rule_version"`
		}{ruleID, version})
		if err != nil {
			return err
		}
		if len(op.Result) > 0 {
			record, err = decode[ExchangeRecord](op.Result)
			normalizeExchangeRecord(&record)
			record.Replayed = true
			return err
		}
		cfg, err := s.loadConfig(txCtx, true)
		if err != nil {
			return err
		}
		rule, err := enabledFragmentRule(*cfg, ruleID, version)
		if err != nil {
			return err
		}
		types := fragmentTypeMap(cfg.FragmentTypes)
		email, err := s.user(txCtx, userID, true)
		if err != nil {
			return err
		}
		if _, err = s.account(txCtx, userID, true); err != nil {
			return err
		}
		ids := []string{rule.SourceFragmentID}
		if rule.TargetFragmentID != nil {
			ids = append(ids, *rule.TargetFragmentID)
		}
		wallets, err := s.lockFragmentWallets(txCtx, userID, ids...)
		if err != nil {
			return err
		}
		if wallets[rule.SourceFragmentID] < rule.Required {
			return conflict("指定种类碎片不足")
		}
		record = ExchangeRecord{UserID: userID, MaskedAccount: maskAccount(email), Fragments: rule.Required, Balance: rule.Balance, RuleVersion: rule.Version, Status: "fulfilled", RuleID: rule.ID, SourceFragmentID: rule.SourceFragmentID, SourceFragmentName: types[rule.SourceFragmentID].Name, RewardType: rule.RewardType, TargetFragmentID: rule.TargetFragmentID, TargetFragmentCount: rule.TargetFragmentCount}
		if rule.TargetFragmentID != nil {
			record.TargetFragmentName = types[*rule.TargetFragmentID].Name
		}
		if err = s.insertTypedExchange(txCtx, op.ID, &record); err != nil {
			return err
		}
		if err = s.addTypedFragments(txCtx, userID, record.SourceFragmentID, record.SourceFragmentName, -record.Fragments, source("exchange-debit", record.ID)); err != nil {
			return err
		}
		if rule.RewardType == PrizeFragment {
			if err = s.addTypedFragments(txCtx, userID, *record.TargetFragmentID, record.TargetFragmentName, record.TargetFragmentCount, source("exchange-credit", record.ID)); err != nil {
				return err
			}
		} else {
			if s.rewards == nil {
				return errors.New("lottery rewards adapter is unavailable")
			}
			prize = Prize{ID: "fragment-exchange", Name: rule.Name, Type: PrizeBalance, Amount: rule.Balance}
			if err = s.rewards.Grant(txCtx, RewardGrant{UserID: userID, Prize: prize, Source: source("exchange", record.ID)}); err != nil {
				return err
			}
			if _, err = s.conn(txCtx).ExecContext(txCtx, `UPDATE lottery_accounts SET exchanged_balance=exchanged_balance+$1,updated_at=NOW() WHERE user_id=$2`, rule.Balance, userID); err != nil {
				return err
			}
			granted = true
		}
		return s.finish(txCtx, op.ID, record)
	})
	if err != nil {
		return nil, err
	}
	if granted {
		s.rewards.AfterCommit(ctx, userID, []Prize{prize})
	}
	return &record, nil
}

func enabledFragmentRule(cfg Config, id string, version int64) (FragmentExchangeRule, error) {
	for _, r := range cfg.FragmentRules {
		if r.ID == id {
			if !r.Enabled {
				return r, conflict("该碎片兑换已暂停")
			}
			if r.Version != version {
				return r, conflict("兑换规则已变更，请确认新规则")
			}
			if err := validateFragmentRule(r, fragmentTypeMap(cfg.FragmentTypes)); err != nil {
				return r, err
			}
			return r, nil
		}
	}
	return FragmentExchangeRule{}, conflict("兑换规则不存在或已移除")
}

func (s *Service) insertTypedExchange(ctx context.Context, operationID string, r *ExchangeRecord) error {
	return one(ctx, s.conn(ctx), `INSERT INTO lottery_exchanges(operation_id,user_id,masked_account,fragments,balance,rule_version,status,rule_id,source_fragment_id,source_fragment_name,reward_type,target_fragment_id,target_fragment_name,target_fragment_count)
		VALUES($1,$2,$3,$4,$5,$6,'fulfilled',$7,$8,$9,$10,$11,$12,$13) RETURNING id,created_at`, []any{operationID, r.UserID, r.MaskedAccount, r.Fragments, r.Balance, r.RuleVersion, r.RuleID, r.SourceFragmentID, r.SourceFragmentName, r.RewardType, r.TargetFragmentID, r.TargetFragmentName, r.TargetFragmentCount}, &r.ID, &r.CreatedAt)
}

func normalizeExchangeRecord(r *ExchangeRecord) {
	if r.RuleID == "" {
		r.RuleID = LegacyFragmentRuleID
	}
	r.SourceFragmentID, r.SourceFragmentName = fragmentIdentity(r.SourceFragmentID, r.SourceFragmentName)
	if r.RewardType == "" {
		r.RewardType = PrizeBalance
	}
}
