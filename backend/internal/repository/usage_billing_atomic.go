package repository

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *usageBillingRepository) AtomicUsageBilling() bool { return true }

func validateAtomicBillingUsage(cmd *service.UsageBillingCommand) error {
	if cmd.Usage == nil {
		return nil
	}
	u := cmd.Usage
	if strings.TrimSpace(u.RequestID) != cmd.RequestID || u.APIKeyID != cmd.APIKeyID ||
		u.UserID != cmd.UserID || u.AccountID != cmd.AccountID {
		return service.ErrUsageBillingRequestConflict
	}
	return nil
}

// 首次落账把用量写入同一事务；重放只读取首次记录，不补写或覆盖候选用量。
func settleAtomicBillingUsage(ctx context.Context, tx *sql.Tx, cmd *service.UsageBillingCommand, result *service.UsageBillingApplyResult) error {
	if cmd.Usage == nil {
		return nil
	}
	if result == nil {
		return errors.New("atomic billing returned no result")
	}
	if result.Applied {
		candidate := *cmd.Usage
		logs := usageLogRepository{sql: tx}
		inserted, err := logs.createSingle(ctx, tx, &candidate)
		if err != nil {
			return err
		}
		if !inserted {
			return service.ErrUsageBillingRequestConflict
		}
	}
	u, err := scanUsageLog(tx.QueryRowContext(ctx, "SELECT "+usageLogSelectColumns+
		" FROM usage_logs WHERE request_id=$1 AND api_key_id=$2 AND user_id=$3 AND account_id=$4",
		cmd.RequestID, cmd.APIKeyID, cmd.UserID, cmd.AccountID))
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("charged request has no canonical usage record")
	}
	if err != nil {
		return err
	}
	result.Usage = u
	return nil
}
