package lottery

import (
	"context"
	"errors"
	"fmt"

	"github.com/Wei-Shaw/sub2api/ent"
	"github.com/lib/pq"
	"github.com/shopspring/decimal"
)

func validateInvitationConfig(cfg InvitationConfig) error {
	if !precise(cfg.MinRechargeCNY, 2) || cfg.MinRechargeCNY < 0 || cfg.MinRechargeCNY > 1e12 ||
		cfg.RequiredInvitees < 0 || cfg.RequiredInvitees > 10000 || cfg.RewardChances < 0 || cfg.RewardChances > 10000 {
		return invalid("邀请人数和奖励次数须为 1–10000，充值门槛最多两位小数且不超过 1000000000000 CNY")
	}
	if cfg.Enabled && (cfg.RequiredInvitees < 1 || cfg.RewardChances < 1 || cfg.MinRechargeCNY <= 0) {
		return invalid("启用邀请奖励时须设置正数人数、奖励次数和最低有效充值")
	}
	return nil
}

func (s *Service) syncInvitationRewards(ctx context.Context, userID int64) error {
	return s.withTx(ctx, func(txCtx context.Context) error {
		cfg, err := s.loadConfig(txCtx, true)
		if err != nil {
			return err
		}
		if !cfg.Invitation.Enabled || s.ready(*cfg) != nil {
			return nil
		}
		if _, err = s.user(txCtx, userID, true); err != nil {
			return err
		}
		return s.awardInvitationRewards(txCtx, userID, *cfg)
	})
}

func (s *Service) awardInvitationRewards(ctx context.Context, userID int64, cfg Config) error {
	if !cfg.Invitation.Enabled || s.ready(cfg) != nil {
		return nil
	}
	if ent.TxFromContext(ctx) == nil {
		return errors.New("lottery invitation reward requires the owning transaction")
	}
	if err := validateInvitationConfig(cfg.Invitation); err != nil {
		return err
	}
	a, err := s.account(ctx, userID, true)
	if err != nil {
		return err
	}
	qualified, err := s.qualifiedInvitees(ctx, userID, cfg)
	if err != nil {
		return err
	}
	groups := int64(len(qualified.Pending)) / cfg.Invitation.RequiredInvitees
	if groups == 0 {
		return nil
	}
	if groups > (9007199254740991-a.Granted)/cfg.Invitation.RewardChances {
		return invalid("邀请奖励次数超出安全整数范围")
	}
	count := groups * cfg.Invitation.RewardChances
	if err = s.validateInvitationAward(ctx, userID, cfg, a, count); err != nil {
		return err
	}
	consumed := groups * cfg.Invitation.RequiredInvitees
	return s.persistInvitationAward(ctx, userID, cfg, qualified.Pending[:int(consumed)], count)
}

func (s *Service) validateInvitationAward(ctx context.Context, userID int64, cfg Config, a account, count int64) error {
	cents, _, err := s.recharge(ctx, userID, cfg)
	if err != nil {
		return err
	}
	threshold := decimal.NewFromFloat(cfg.ThresholdCNY).Mul(decimal.NewFromInt(100)).IntPart()
	if threshold <= 0 {
		return invalid("活动充值门槛无效")
	}
	if cents/threshold > 9007199254740991-a.Granted-count {
		return invalid("邀请奖励与充值所得总次数超出安全整数范围")
	}
	return nil
}

func (s *Service) persistInvitationAward(ctx context.Context, userID int64, cfg Config, invitees []int64, count int64) error {
	var grantID int64
	err := one(ctx, s.conn(ctx), `INSERT INTO lottery_invitation_grants(user_id,config_version,required_invitees,qualified_invitees,count,min_recharge_cny)
		VALUES($1,$2,$3,$4,$5,$6::numeric) RETURNING id`,
		[]any{userID, cfg.Version, cfg.Invitation.RequiredInvitees, len(invitees), count, decimal.NewFromFloat(cfg.Invitation.MinRechargeCNY).String()}, &grantID)
	if err != nil {
		return err
	}
	result, err := s.conn(ctx).ExecContext(ctx, `INSERT INTO lottery_invitation_credits(invitee_id,grant_id,inviter_id)
		SELECT unnest($1::bigint[]),$2,$3`, pq.Array(invitees), grantID, userID)
	if err != nil {
		return err
	}
	if err = invitationAffected(result, int64(len(invitees))); err != nil {
		return err
	}
	result, err = s.conn(ctx).ExecContext(ctx, `UPDATE lottery_accounts SET granted_chances=granted_chances+$1,updated_at=NOW() WHERE user_id=$2`, count, userID)
	if err != nil {
		return err
	}
	return invitationAffected(result, 1)
}

type invitationSQLResult interface{ RowsAffected() (int64, error) }

func invitationAffected(result invitationSQLResult, expected int64) error {
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows != expected {
		return fmt.Errorf("lottery invitation award: expected %d rows, got %d", expected, rows)
	}
	return nil
}
