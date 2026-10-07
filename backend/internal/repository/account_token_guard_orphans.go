package repository

import "context"

const tokenGuardPruneDeletedSQL = `DELETE FROM account_token_guard_states state
 WHERE NOT EXISTS (SELECT 1 FROM accounts a
 WHERE a.id = state.account_id AND a.deleted_at IS NULL)`

// 仅回收权威账号表中的孤儿；暂停、未选中及鉴权失败均不等于删除。
func (r *accountTokenGuardRepository) PruneDeletedAccountStates(ctx context.Context) error {
	_, err := r.db.ExecContext(ctx, tokenGuardPruneDeletedSQL)
	return err
}
