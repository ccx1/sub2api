package lottery

import (
	"context"
	"database/sql"
	"errors"

	"github.com/shopspring/decimal"
)

type account struct {
	Granted, Used, Fragments int64
	Exchanged                float64
}

func (s *Service) account(ctx context.Context, userID int64, lock bool) (account, error) {
	var a account
	if lock {
		if _, err := s.conn(ctx).ExecContext(ctx, `INSERT INTO lottery_accounts(user_id) VALUES($1) ON CONFLICT DO NOTHING`, userID); err != nil {
			return a, err
		}
	}
	query := `SELECT granted_chances,used_chances,fragments,exchanged_balance FROM lottery_accounts WHERE user_id=$1`
	if lock {
		query += " FOR UPDATE"
	}
	err := one(ctx, s.conn(ctx), query, []any{userID}, &a.Granted, &a.Used, &a.Fragments, &a.Exchanged)
	if errors.Is(err, sql.ErrNoRows) && !lock {
		return a, nil
	}
	return a, err
}

func (s *Service) summary(ctx context.Context, userID int64, cfg Config, a account) (AccountSummary, error) {
	cents, pending, err := s.recharge(ctx, userID, cfg)
	if err != nil {
		return AccountSummary{}, err
	}
	threshold := decimal.NewFromFloat(cfg.ThresholdCNY).Mul(decimal.NewFromInt(100)).IntPart()
	if threshold <= 0 {
		return AccountSummary{}, invalid("活动充值门槛无效")
	}
	earned := cents / threshold
	if earned > 9007199254740991-a.Granted {
		return AccountSummary{}, invalid("抽奖次数超出安全整数范围")
	}
	available := earned + a.Granted - a.Used
	if available < 0 {
		available = 0
	}
	progress := cents % threshold
	nextTarget := earned + 1
	if debtTarget := a.Used - a.Granted + 1; debtTarget > nextTarget {
		nextTarget = debtTarget
	}
	next := decimal.NewFromInt(nextTarget).Mul(decimal.NewFromInt(threshold)).Sub(decimal.NewFromInt(cents)).Div(decimal.NewFromInt(100)).InexactFloat64()
	invitation, err := s.invitationProgress(ctx, userID, cfg)
	if err != nil {
		return AccountSummary{}, err
	}
	return AccountSummary{Invitation: invitation, EffectiveRechargeCNY: float64(cents) / 100, EarnedChances: earned, GrantedChances: a.Granted, UsedChances: a.Used, AvailableChances: available, RechargeProgressCNY: float64(progress) / 100, NextChanceCNY: next, Fragments: a.Fragments, ExchangedBalance: a.Exchanged, PendingRechargeOrders: pending}, nil
}

func (s *Service) Current(ctx context.Context, userID int64) (*UserState, error) {
	if _, err := s.user(ctx, userID, false); err != nil {
		return nil, err
	}
	cfg, err := s.loadConfig(ctx, false)
	if err != nil {
		return nil, err
	}
	if cfg.Invitation.Enabled {
		if err = s.syncInvitationRewards(ctx, userID); err != nil {
			return nil, err
		}
		cfg, err = s.loadConfig(ctx, false)
		if err != nil {
			return nil, err
		}
	}
	a, err := s.account(ctx, userID, false)
	if err != nil {
		return nil, err
	}
	summary, err := s.summary(ctx, userID, *cfg, a)
	if err != nil {
		return nil, err
	}
	public, err := s.publicConfig(ctx, *cfg)
	if err != nil {
		return nil, err
	}
	summary.FragmentWallets, err = s.fragmentWallets(ctx, userID, a.Fragments)
	if err != nil {
		return nil, err
	}
	return &UserState{Config: public, Account: summary, ServerTime: s.now().UTC()}, nil
}

func (s *Service) addFragments(ctx context.Context, userID, delta int64, entrySource string) error {
	return s.addTypedFragments(ctx, userID, DefaultFragmentID, DefaultFragmentName, delta, entrySource)
}
