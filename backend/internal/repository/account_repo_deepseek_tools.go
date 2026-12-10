package repository

import (
	"context"
	"encoding/json"
	"errors"
	"maps"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// 探测结果仅能作用到发请求时的凭据及代理；与 outbox 同事务提交。
func (r *accountRepository) UpdateDeepseekToolsSupport(ctx context.Context, account *service.Account, supported *bool) error {
	if account == nil {
		return service.ErrAccountNilInput
	}
	if scoped := r.accountTransactionScope(ctx); scoped != r {
		return scoped.UpdateDeepseekToolsSupport(ctx, account, supported)
	}
	if dbent.TxFromContext(ctx) != nil {
		_, err := r.updateDeepseekToolsSupport(ctx, account, supported)
		return err
	}
	tx, err := r.client.Tx(ctx)
	if errors.Is(err, dbent.ErrTxStarted) {
		_, err = r.updateDeepseekToolsSupport(ctx, account, supported)
		return err
	}
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	applied, err := r.updateDeepseekToolsSupport(dbent.NewTxContext(ctx, tx), account, supported)
	if err != nil || !applied {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	r.syncSchedulerAccountSnapshot(ctx, account.ID)
	return nil
}

func (r *accountRepository) updateDeepseekToolsSupport(ctx context.Context, account *service.Account, supported *bool) (bool, error) {
	credentials, err := json.Marshal(normalizeJSONMap(account.Credentials))
	if err != nil {
		return false, err
	}
	extraIdentity := maps.Clone(account.Extra)
	delete(extraIdentity, "deepseek_tools_supported")
	identity, err := json.Marshal(normalizeJSONMap(extraIdentity))
	if err != nil {
		return false, err
	}
	client := clientFromContext(ctx, r.client)
	match, err := lockAndMatchProbeProxyIdentity(ctx, client, account)
	if err != nil || !match {
		return false, err
	}
	extra := "COALESCE(extra, '{}'::jsonb) - 'deepseek_tools_supported'"
	var marker any
	if supported != nil {
		marker = *supported
		extra = "COALESCE(extra, '{}'::jsonb) || jsonb_build_object('deepseek_tools_supported', $5::boolean)"
	}
	query := "UPDATE accounts SET extra = " + extra + ", updated_at = clock_timestamp() WHERE id = $1 AND deleted_at IS NULL AND platform = 'deepseek' AND type = 'apikey' AND credentials = $2::jsonb AND proxy_id IS NOT DISTINCT FROM $3 AND (COALESCE(extra, '{}'::jsonb) - 'deepseek_tools_supported') = $4::jsonb"
	args := []any{account.ID, string(credentials), account.ProxyID, string(identity)}
	if supported != nil {
		args = append(args, marker)
	}
	result, err := client.ExecContext(ctx, query, args...)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	if err != nil || affected == 0 {
		return false, err
	}
	err = enqueueSchedulerOutbox(ctx, client, service.SchedulerOutboxEventAccountChanged, &account.ID, nil, nil)
	return err == nil, err
}
