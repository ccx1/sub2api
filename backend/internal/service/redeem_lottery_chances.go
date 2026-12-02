package service

import (
	"context"
	"errors"
	"fmt"
	"math"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/lottery"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// ValidateLotteryChanceRedeemValue 统一校验生成、固定码创建和兑换入口的次数。
func ValidateLotteryChanceRedeemValue(codeType string, value float64) error {
	if codeType != RedeemTypeLotteryChances {
		return nil
	}
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 1 || value > 10000 || math.Trunc(value) != value {
		return infraerrors.BadRequest("REDEEM_CODE_LOTTERY_CHANCES_INVALID", "抽奖次数须为 1–10000 的整数")
	}
	return nil
}

func grantRedeemLotteryChances(ctx context.Context, userID int64, count int64) error {
	tx := dbent.TxFromContext(ctx)
	if tx == nil {
		return fmt.Errorf("lottery chance redemption requires a transaction")
	}
	// 与抽奖/余额购次使用同一用户锁顺序，且不升级外键 KEY SHARE 为 FOR UPDATE。
	rows, err := tx.Client().QueryContext(ctx, `SELECT id FROM users WHERE id=$1 AND deleted_at IS NULL AND status='active' FOR NO KEY UPDATE`, userID)
	if err != nil {
		return fmt.Errorf("lock lottery redeem user: %w", err)
	}
	found := rows.Next()
	readErr := rows.Err()
	closeErr := rows.Close()
	if readErr != nil || closeErr != nil {
		return fmt.Errorf("read lottery redeem user: %w", errors.Join(readErr, closeErr))
	}
	if !found {
		return infraerrors.NotFound("LOTTERY_USER_NOT_FOUND", "用户不存在或已停用")
	}
	if err := lottery.NewService(tx.Client(), nil, nil).ValidateRedeemChances(ctx, userID, count); err != nil {
		return err
	}
	result, err := tx.Client().ExecContext(ctx, `INSERT INTO lottery_accounts(user_id,granted_chances) VALUES($1,$2)
		ON CONFLICT(user_id) DO UPDATE SET granted_chances=lottery_accounts.granted_chances+EXCLUDED.granted_chances,updated_at=NOW()
		WHERE lottery_accounts.granted_chances <= $3`, userID, count, int64(9007199254740991)-count)
	if err != nil {
		return fmt.Errorf("grant redeem lottery chances: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("verify redeemed lottery chances: %w", err)
	}
	if affected != 1 {
		return infraerrors.BadRequest("REDEEM_CODE_LOTTERY_CHANCES_OVERFLOW", "额外抽奖次数超出安全整数范围")
	}
	return nil
}
