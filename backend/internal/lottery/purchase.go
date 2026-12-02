package lottery

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/shopspring/decimal"
)

func validPurchaseCount(count int) bool {
	return count >= 1 && count <= 10000
}

func (s *Service) PurchaseChances(ctx context.Context, userID int64, key string, input PurchaseRequest) (*ChancePurchase, error) {
	if !validPurchaseCount(input.Count) || input.ConfigVersion < 1 {
		return nil, invalid("兑换次数须为 1–10000 的整数，请确认当前档位")
	}
	var record ChancePurchase
	var purchased bool
	err := s.withTx(ctx, func(txCtx context.Context) error {
		purchased = false
		op, err := s.claim(txCtx, "purchase", userID, key, input)
		if err != nil {
			return err
		}
		if len(op.Result) > 0 {
			record, err = decode[ChancePurchase](op.Result)
			record.Replayed = true
			return err
		}
		record, err = s.purchaseChances(txCtx, userID, op.ID, input)
		if err != nil {
			return err
		}
		if err = s.finish(txCtx, op.ID, record); err != nil {
			return err
		}
		purchased = true
		return nil
	})
	if err != nil {
		return nil, err
	}
	if purchased && s.rewards != nil {
		s.rewards.AfterCommit(ctx, userID, nil)
	}
	return &record, nil
}

func (s *Service) purchaseChances(ctx context.Context, userID int64, operationID string, input PurchaseRequest) (ChancePurchase, error) {
	cfg, err := s.loadConfig(ctx, true)
	if err != nil {
		return ChancePurchase{}, err
	}
	if err = s.ready(*cfg); err != nil {
		return ChancePurchase{}, err
	}
	if !cfg.BalancePurchase.Enabled {
		return ChancePurchase{}, conflict("余额兑换抽奖次数已关闭")
	}
	if err = validateBalancePurchase(cfg.BalancePurchase); err != nil {
		return ChancePurchase{}, err
	}
	if cfg.Version != input.ConfigVersion {
		return ChancePurchase{}, conflict("兑换配置已变更，请刷新并重新确认价格")
	}
	option, err := purchaseOption(cfg.BalancePurchase, input)
	if err != nil {
		return ChancePurchase{}, err
	}
	if _, err = s.user(ctx, userID, true); err != nil {
		return ChancePurchase{}, err
	}
	if err = s.awardInvitationRewards(ctx, userID, *cfg); err != nil {
		return ChancePurchase{}, err
	}
	a, err := s.account(ctx, userID, true)
	if err != nil {
		return ChancePurchase{}, err
	}
	summary, err := s.purchaseSummary(ctx, userID, *cfg, a, input.Count)
	if err != nil {
		return ChancePurchase{}, err
	}
	cost := decimal.NewFromFloat(option.Cost)
	record := ChancePurchase{OptionID: option.ID, Count: input.Count, Cost: option.Cost, ConfigVersion: cfg.Version, Account: summary}
	return s.persistPurchase(ctx, userID, operationID, record, cost)
}

func (s *Service) purchaseSummary(ctx context.Context, userID int64, cfg Config, a account, count int) (AccountSummary, error) {
	if a.Granted > 9007199254740991-int64(count) {
		return AccountSummary{}, invalid("额外抽奖次数超出安全整数范围")
	}
	a.Granted += int64(count)
	summary, err := s.summary(ctx, userID, cfg, a)
	if err != nil {
		return AccountSummary{}, err
	}
	// 退款资格欠额不能吞掉已付费次数；先补足欠额再开放购买。
	if summary.EarnedChances+a.Granted-int64(count) < a.Used {
		return AccountSummary{}, conflict("充值退款产生的次数差额尚未补足，请先补足后再兑换")
	}
	summary.FragmentWallets, err = s.fragmentWallets(ctx, userID, a.Fragments)
	return summary, err
}

func (s *Service) persistPurchase(ctx context.Context, userID int64, operationID string, record ChancePurchase, cost decimal.Decimal) (ChancePurchase, error) {
	var balance string
	err := one(ctx, s.conn(ctx), `UPDATE users SET balance=balance-$1::numeric
		WHERE id=$2 AND deleted_at IS NULL AND status='active' AND balance >= $1::numeric RETURNING balance::text`,
		[]any{cost.String(), userID}, &balance)
	if errors.Is(err, sql.ErrNoRows) {
		return record, conflict("账户余额不足")
	}
	if err != nil {
		return record, err
	}
	remaining, err := decimal.NewFromString(balance)
	if err != nil {
		return record, err
	}
	record.Balance = remaining.InexactFloat64()
	err = one(ctx, s.conn(ctx), `INSERT INTO lottery_chance_purchases(operation_id,user_id,option_id,count,unit_price,cost,balance_after,config_version)
		VALUES($1,$2,$3,$4,0,$5::numeric,$6::numeric,$7) RETURNING id,created_at`,
		[]any{operationID, userID, record.OptionID, record.Count, cost.String(), balance, record.ConfigVersion}, &record.ID, &record.CreatedAt)
	if err != nil {
		return record, err
	}
	if err = s.purchaseBalanceHistory(ctx, userID, record); err != nil {
		return record, err
	}
	_, err = s.conn(ctx).ExecContext(ctx, `UPDATE lottery_accounts SET granted_chances=granted_chances+$1,updated_at=NOW() WHERE user_id=$2`, record.Count, userID)
	return record, err
}

func (s *Service) purchaseBalanceHistory(ctx context.Context, userID int64, record ChancePurchase) error {
	result, err := s.conn(ctx).ExecContext(ctx, `INSERT INTO redeem_codes(code,type,value,status,used_by,used_at,created_at,notes)
		VALUES($1,$2,$3::numeric,'used',$4,$5,$5,$6)`,
		"LOTTERY-P-"+strconv.FormatInt(record.ID, 10), domain.RedeemTypeLotteryPurchase,
		decimal.NewFromFloat(record.Cost).Neg().String(), userID, record.CreatedAt,
		"余额兑换抽奖次数："+strconv.Itoa(record.Count)+" 次")
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows != 1 {
		return fmt.Errorf("record lottery chance purchase history: expected one entry, got %d", rows)
	}
	return nil
}
