package repository

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// 复用既有去重账本：释放先到时保留终态，收款和释放不能同时消耗同一冻结额。
func guardBatchImageHoldTransition(ctx context.Context, tx *sql.Tx, cmd *service.BatchImageBalanceHoldCommand) error {
	hold := service.BatchImageHoldRequestID(cmd.BatchID)
	capture := service.BatchImageCaptureRequestID(cmd.BatchID)
	release := service.BatchImageReleaseRequestID(cmd.BatchID)
	if cmd.BatchID == "" || (cmd.RequestID != hold && cmd.RequestID != capture && cmd.RequestID != release) {
		return service.ErrUsageBillingRequestConflict
	}
	key := fmt.Sprintf("batch-image-money:%d:%s", cmd.APIKeyID, cmd.BatchID)
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, key); err != nil {
		return err
	}
	for _, terminal := range []string{capture, release} {
		if terminal == cmd.RequestID {
			continue
		}
		claimed, err := batchImageHoldClaimExists(ctx, tx, terminal, cmd.APIKeyID)
		if err != nil {
			return err
		}
		if claimed {
			return service.ErrUsageBillingRequestConflict
		}
	}
	if cmd.RequestID == capture && cmd.HoldAmount > 0 {
		claimed, err := batchImageHoldClaimExists(ctx, tx, hold, cmd.APIKeyID)
		if err != nil {
			return err
		}
		if !claimed {
			return service.ErrUsageBillingRequestConflict
		}
	}
	return nil
}
