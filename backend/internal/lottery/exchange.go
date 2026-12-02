package lottery

import (
	"context"
	"errors"
)

func (s *Service) Exchange(ctx context.Context, userID int64, key string, ruleVersion int64) (*ExchangeRecord, error) {
	if ruleVersion < 1 {
		return nil, invalid("碎片兑换规则版本无效")
	}
	var record ExchangeRecord
	var prize Prize
	var newlyGranted bool
	err := s.withTx(ctx, func(txCtx context.Context) error {
		newlyGranted = false
		op, err := s.claim(txCtx, "exchange", userID, key, struct {
			Version int64 `json:"rule_version"`
		}{ruleVersion})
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
		// 钱包全局保留；兑换按独立开关，不因抽奖活动结束而清零或自动禁用。
		rule := cfg.FragmentRule
		if !rule.Enabled {
			return conflict("碎片兑换已暂停")
		}
		if rule.Version != ruleVersion {
			return conflict("兑换规则已变更，请确认新规则")
		}
		email, err := s.user(txCtx, userID, true)
		if err != nil {
			return err
		}
		a, err := s.account(txCtx, userID, true)
		if err != nil {
			return err
		}
		if a.Fragments < rule.Required {
			return conflict("碎片不足")
		}
		name := DefaultFragmentName
		for _, t := range cfg.FragmentTypes {
			if t.ID == DefaultFragmentID {
				if !t.Enabled {
					return conflict("通用碎片已暂停兑换")
				}
				name = t.Name
			}
		}
		record = ExchangeRecord{UserID: userID, MaskedAccount: maskAccount(email), Fragments: rule.Required, Balance: rule.Balance, RuleVersion: rule.Version, Status: "fulfilled", RuleID: LegacyFragmentRuleID, SourceFragmentID: DefaultFragmentID, SourceFragmentName: name, RewardType: PrizeBalance}
		err = one(txCtx, s.conn(txCtx), `INSERT INTO lottery_exchanges(operation_id,user_id,masked_account,fragments,balance,rule_version,status,source_fragment_name)
			VALUES($1,$2,$3,$4,$5,$6,'fulfilled',$7) RETURNING id,created_at`, []any{op.ID, userID, record.MaskedAccount, rule.Required, rule.Balance, rule.Version, name}, &record.ID, &record.CreatedAt)
		if err != nil {
			return err
		}
		if err = s.addTypedFragments(txCtx, userID, DefaultFragmentID, name, -rule.Required, source("exchange", record.ID)); err != nil {
			return err
		}
		if s.rewards == nil {
			return errors.New("lottery rewards adapter is unavailable")
		}
		prize = Prize{ID: "fragment-exchange", Name: "碎片兑换余额", Type: PrizeBalance, Amount: rule.Balance}
		if err = s.rewards.Grant(txCtx, RewardGrant{UserID: userID, Prize: prize, Source: source("exchange", record.ID)}); err != nil {
			return err
		}
		if _, err = s.conn(txCtx).ExecContext(txCtx, `UPDATE lottery_accounts SET exchanged_balance=exchanged_balance+$1,updated_at=NOW() WHERE user_id=$2`, rule.Balance, userID); err != nil {
			return err
		}
		newlyGranted = true
		return s.finish(txCtx, op.ID, record)
	})
	if err != nil {
		return nil, err
	}
	if newlyGranted && s.rewards != nil {
		s.rewards.AfterCommit(ctx, userID, []Prize{prize})
	}
	return &record, nil
}
