package repository

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

var _ service.AccountTokenGuardLoginStore = (*accountRepository)(nil)

const tokenGuardLoginAccountsSQL = `SELECT a.id,a.name,a.platform,a.type,
 COALESCE(a.credentials,'{}'::jsonb),COALESCE(a.extra,'{}'::jsonb),a.proxy_id,
 a.status,COALESCE(a.error_message,''),a.schedulable,a.updated_at,a.expires_at,
 a.auto_pause_on_expired,a.parent_account_id,a.proxy_fallback_origin_id
 FROM accounts a WHERE a.deleted_at IS NULL AND a.platform='openai' AND a.type='oauth'
 AND a.parent_account_id IS NULL
 AND (LOWER(TRIM(a.name))=$1 OR LOWER(TRIM(a.credentials->>'email'))=$1)
 ORDER BY a.id`

func (r *accountRepository) FindTokenGuardLoginAccounts(ctx context.Context, email string) ([]service.Account, error) {
	if _, restricted := service.ObserverGroupIDs(ctx); restricted {
		return nil, service.ErrObserverScope
	}
	rows, err := r.sql.QueryContext(ctx, tokenGuardLoginAccountsSQL, strings.ToLower(strings.TrimSpace(email)))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var accounts []service.Account
	for rows.Next() {
		var account service.Account
		var credentials, extra []byte
		if err := rows.Scan(&account.ID, &account.Name, &account.Platform, &account.Type,
			&credentials, &extra, &account.ProxyID, &account.Status, &account.ErrorMessage,
			&account.Schedulable, &account.UpdatedAt, &account.ExpiresAt, &account.AutoPauseOnExpired,
			&account.ParentAccountID, &account.ProxyFallbackOriginID); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(credentials, &account.Credentials); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(extra, &account.Extra); err != nil {
			return nil, err
		}
		accounts = append(accounts, account)
	}
	return accounts, rows.Err()
}

const tokenGuardLoginCredentialsSQL = `WITH updated AS (
 UPDATE accounts a SET credentials=$1::jsonb,
 status=CASE WHEN a.status='error' THEN 'active' ELSE a.status END,
 error_message=CASE WHEN a.status='error' THEN '' ELSE a.error_message END,
 updated_at=GREATEST(clock_timestamp(),a.updated_at+INTERVAL '1 microsecond')
 WHERE a.id=$2 AND a.deleted_at IS NULL AND a.platform='openai' AND a.type='oauth'
 AND a.parent_account_id IS NULL
 AND a.updated_at=$3 AND a.credentials=$4::jsonb AND a.status=$5 AND a.schedulable=$6
 AND a.proxy_id IS NOT DISTINCT FROM $7
 RETURNING a.id,a.updated_at), queued AS (
 INSERT INTO scheduler_outbox(event_type,account_id,group_id,payload)
 SELECT $8,updated.id,NULL,NULL FROM updated RETURNING account_id)
 SELECT updated.updated_at FROM updated JOIN queued ON queued.account_id=updated.id`

func (r *accountRepository) ApplyTokenGuardLoginCredentials(ctx context.Context, expected *service.Account, credentials map[string]any) (time.Time, error) {
	if _, restricted := service.ObserverGroupIDs(ctx); restricted {
		return time.Time{}, service.ErrObserverScope
	}
	if expected == nil || credentials == nil {
		return time.Time{}, service.ErrAccountTokenGuardStale
	}
	oldJSON, err := json.Marshal(normalizeJSONMap(expected.Credentials))
	if err != nil {
		return time.Time{}, err
	}
	replacement, err := json.Marshal(credentials)
	if err != nil {
		return time.Time{}, err
	}
	rows, err := r.sql.QueryContext(ctx, tokenGuardLoginCredentialsSQL, string(replacement), expected.ID,
		expected.UpdatedAt, string(oldJSON), expected.Status, expected.Schedulable, expected.ProxyID,
		service.SchedulerOutboxEventAccountChanged)
	if err != nil {
		return time.Time{}, err
	}
	version, err := readTokenGuardVersion(rows)
	if err == nil {
		r.syncSchedulerAccountSnapshotDetached(ctx, expected.ID)
	}
	return version, err
}
