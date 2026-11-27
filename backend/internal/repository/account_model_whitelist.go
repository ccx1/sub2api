package repository

import (
	"context"
	"encoding/json"
	"fmt"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *accountRepository) ApplyAccountModelWhitelist(ctx context.Context, account *service.Account, mapping map[string]string) error {
	credentials, err := json.Marshal(account.Credentials)
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(mapping)
	if err != nil {
		return err
	}
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.Client().ExecContext(ctx, `UPDATE accounts SET
 credentials=jsonb_set(COALESCE(credentials,'{}'::jsonb),'{model_mapping}',$1::jsonb),updated_at=NOW()
 WHERE id=$2 AND deleted_at IS NULL AND platform=$3 AND type=$4 AND updated_at=$5 AND credentials=$6::jsonb`,
		string(encoded), account.ID, account.Platform, account.Type, account.UpdatedAt, string(credentials))
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return infraerrors.Conflict("ACCOUNT_MODEL_SYNC_STALE", "Account changed while its models were being read; retry")
	}
	if err := enqueueSchedulerOutbox(ctx, tx.Client(), service.SchedulerOutboxEventAccountChanged, &account.ID, nil, nil); err != nil {
		return fmt.Errorf("model sync outbox: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	r.syncSchedulerAccountSnapshot(ctx, account.ID)
	return nil
}
