package repository

import (
	"context"
	"database/sql"
	"errors"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

type sharedPoolRepository struct {
	client   *dbent.Client
	db       *sql.DB
	accounts *accountRepository
}

func NewSharedPoolRepository(client *dbent.Client, db *sql.DB, cache service.SchedulerCache) service.SharedPoolRepository {
	return &sharedPoolRepository{client: client, db: db, accounts: newAccountRepositoryWithSQL(client, db, cache)}
}

func (r *sharedPoolRepository) GetSharedAccount(ctx context.Context, ownerID, id int64) (*service.SharedPoolAccountRecord, error) {
	var item service.SharedPoolAccountRecord
	err := r.db.QueryRowContext(ctx, `SELECT s.account_id,s.owner_user_id,u.email,s.enabled,s.admin_disabled,s.assigned,COALESCE(s.upstream_identity,'')='',COALESCE(s.upstream_identity_source,'')
        FROM shared_pool_accounts s JOIN accounts a ON a.id=s.account_id JOIN users u ON u.id=s.owner_user_id
        WHERE s.account_id=$1 AND ($2=0 OR s.owner_user_id=$2) AND a.deleted_at IS NULL`, id, ownerID).
		Scan(&item.AccountID, &item.OwnerUserID, &item.OwnerEmail, &item.Enabled, &item.AdminDisabled, &item.Assigned, &item.IdentityRequired, &item.IdentitySource)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrSharedPoolAccountNotFound
	}
	return &item, err
}

func (r *sharedPoolRepository) ListSharedAccounts(ctx context.Context, ownerID int64, page, size int) ([]service.SharedPoolAccountRecord, int64, error) {
	var total int64
	search := service.SharedPoolSearch(ctx)
	identityFilter := ""
	if service.SharedPoolIdentityMissing(ctx) {
		identityFilter = " AND COALESCE(s.upstream_identity,'')=''"
	}
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM shared_pool_accounts s JOIN accounts a ON a.id=s.account_id JOIN users u ON u.id=s.owner_user_id
        WHERE ($1=0 OR s.owner_user_id=$1) AND a.deleted_at IS NULL AND ($2='' OR a.name ILIKE '%'||$2||'%' OR u.email ILIKE '%'||$2||'%')`+identityFilter, ownerID, search).Scan(&total)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT s.account_id,s.owner_user_id,u.email,s.enabled,s.admin_disabled,COALESCE(s.upstream_identity,'')='',COALESCE(s.upstream_identity_source,'')
        FROM shared_pool_accounts s JOIN accounts a ON a.id=s.account_id JOIN users u ON u.id=s.owner_user_id
        WHERE ($1=0 OR s.owner_user_id=$1) AND a.deleted_at IS NULL AND ($4='' OR a.name ILIKE '%'||$4||'%' OR u.email ILIKE '%'||$4||'%')`+identityFilter+`
        ORDER BY s.account_id DESC LIMIT $2 OFFSET $3`, ownerID, size, (int64(page)-1)*int64(size), search)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := make([]service.SharedPoolAccountRecord, 0)
	for rows.Next() {
		var item service.SharedPoolAccountRecord
		if err = rows.Scan(&item.AccountID, &item.OwnerUserID, &item.OwnerEmail, &item.Enabled, &item.AdminDisabled, &item.IdentityRequired, &item.IdentitySource); err != nil {
			return nil, 0, err
		}
		items = append(items, item)
	}
	return items, total, rows.Err()
}

func (r *sharedPoolRepository) CreateSharedAccount(ctx context.Context, a *service.Account, ownerID int64, fingerprint string) error {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	admission, err := fenceAccountAdmission(ctx, tx.Client(), a, a.GroupIDs)
	if err != nil {
		return err
	}
	if err = validateSharedInitialGroups(ctx, tx.Client(), a); err != nil {
		return err
	}
	if err = prepareSharedAccountReimport(ctx, tx.Client(), fingerprint); err != nil {
		return err
	}
	if err = createAccountRecord(ctx, tx.Client(), a); err != nil {
		return err
	}
	_, err = tx.Client().ExecContext(ctx, `INSERT INTO shared_pool_accounts(account_id,owner_user_id,credential_fingerprint,enabled,assigned) VALUES($1,$2,$3,$4,$5)`, a.ID, ownerID, fingerprint, a.Extra[service.SharedPoolEnabledKey], len(a.GroupIDs) > 0)
	if dbent.IsConstraintError(err) || isSharedPoolUniqueConflict(err) {
		return serviceSharedConflict()
	}
	if err != nil {
		return err
	}
	if service.ExclusiveAccountSelected(a) {
		if _, err = tx.Client().ExecContext(ctx, `UPDATE shared_pool_accounts SET exclusive_mode=TRUE WHERE account_id=$1`, a.ID); err != nil {
			return err
		}
	}
	if err = RegisterExclusiveUpstreamIdentity(ctx, tx.Client(), a); err != nil {
		return err
	}
	for _, id := range a.GroupIDs {
		if _, err = tx.AccountGroup.Create().SetAccountID(a.ID).SetGroupID(id).SetPriority(a.Priority).Save(ctx); err != nil {
			return err
		}
	}
	if err = persistAdmissionPrecheckCandidate(ctx, tx.Client(), a.ID, admission); err != nil {
		return err
	}
	if err = enqueueSchedulerOutbox(ctx, tx.Client(), service.SchedulerOutboxEventAccountChanged, &a.ID, nil, buildSchedulerGroupPayload(a.GroupIDs)); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	r.accounts.syncSchedulerAccountSnapshot(ctx, a.ID)
	return nil
}

func (r *sharedPoolRepository) RemoveSharedAccount(ctx context.Context, ownerID, id int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = lockAdmissionRules(ctx, tx); err != nil {
		return err
	}
	if err = lockSharedAccount(ctx, tx, ownerID, id); err != nil {
		return err
	}
	if err = FinishExclusiveAccountDeletion(ctx, tx, id); err != nil {
		return err
	}
	groupIDs, err := sharedAccountGroupIDs(ctx, tx, id)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE accounts SET deleted_at=NOW(),schedulable=FALSE,updated_at=NOW() WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE shared_pool_accounts SET enabled=FALSE,updated_at=NOW() WHERE account_id=$1`, id); err != nil {
		return err
	}
	if err = enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountChanged, &id, nil, buildSchedulerGroupPayload(groupIDs)); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	r.accounts.syncSchedulerAccountSnapshot(ctx, id)
	return nil
}

func lockSharedAccount(ctx context.Context, tx *sql.Tx, ownerID, id int64) error {
	var exists int64
	err := tx.QueryRowContext(ctx, `SELECT a.id FROM accounts a JOIN shared_pool_accounts s ON s.account_id=a.id
        WHERE a.id=$1 AND ($2=0 OR s.owner_user_id=$2) AND a.deleted_at IS NULL FOR UPDATE OF a,s`, id, ownerID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrSharedPoolAccountNotFound
	}
	return err
}
