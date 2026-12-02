package service

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/lottery"
	"github.com/shopspring/decimal"
)

const lotteryDrawHistorySQL = `INSERT INTO redeem_codes (code,type,value,status,used_by,used_at,created_at,notes)
	SELECT 'LOTTERY-D-' || id::text,$4,(prize->>'amount')::numeric,'used',user_id,NOW(),NOW(),
		'幸运抽奖获得：' || COALESCE(prize->>'name','余额奖励')
	FROM lottery_draws WHERE id=$1 AND user_id=$2 AND status='pending' AND won
		AND prize->>'type'='balance' AND (prize->>'amount')::numeric=$3::numeric`

const lotteryExchangeHistorySQL = `INSERT INTO redeem_codes (code,type,value,status,used_by,used_at,created_at,notes)
	SELECT 'LOTTERY-E-' || id::text,$4,balance,'used',user_id,created_at,created_at,
		'幸运抽奖碎片兑换：' || fragments::text || ' 个' || source_fragment_name
	FROM lottery_exchanges WHERE id=$1 AND user_id=$2 AND status='fulfilled'
		AND reward_type='balance' AND balance=$3::numeric`

func recordLotteryBalanceHistory(ctx context.Context, grant lottery.RewardGrant) error {
	parts := strings.Split(grant.Source, ":")
	if len(parts) != 3 || parts[0] != "lottery" {
		return fmt.Errorf("invalid lottery balance source")
	}
	id, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != parts[2] {
		return fmt.Errorf("invalid lottery balance source identifier")
	}
	query, kind := lotteryDrawHistorySQL, RedeemTypeLotteryReward
	switch parts[1] {
	case "draw":
	case "exchange":
		query, kind = lotteryExchangeHistorySQL, RedeemTypeLotteryExchange
	default:
		return fmt.Errorf("unsupported lottery balance source")
	}
	// 与余额、发奖状态或扣碎片共用事务；只写已用记录，不能再次兑换或累计充值。
	result, err := ent.TxFromContext(ctx).Client().ExecContext(ctx, query,
		id, grant.UserID, decimal.NewFromFloat(grant.Prize.Amount).String(), kind)
	if err != nil {
		return fmt.Errorf("record lottery balance history: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("verify lottery balance history: %w", err)
	}
	if rows != 1 {
		return fmt.Errorf("record lottery balance history: expected one source, got %d", rows)
	}
	return nil
}
