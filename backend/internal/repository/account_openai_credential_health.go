package repository

import (
	"context"
	"encoding/json"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *accountRepository) SetOpenAICredentialHealthIfUnchanged(ctx context.Context, expected *service.Account, mutation service.OpenAICredentialHealthMutation) (bool, error) {
	if scoped := r.accountTransactionScope(ctx); scoped != r {
		return scoped.SetOpenAICredentialHealthIfUnchanged(ctx, expected, mutation)
	}
	if expected == nil || !expected.IsOpenAI() || expected.ID <= 0 || expected.UpdatedAt.IsZero() {
		return false, nil
	}
	credentials, err := json.Marshal(normalizeJSONMap(expected.Credentials))
	if err != nil {
		return false, err
	}
	var proxyID any
	if expected.ProxyID != nil && !expected.IsRandomProxy() {
		proxyID = *expected.ProxyID
	}
	result, err := r.sql.ExecContext(ctx, `
		WITH updated AS (
		UPDATE accounts AS a SET
			status = CASE WHEN $1 AND NOT (a.status = 'active' AND a.schedulable IS FALSE) THEN 'error' ELSE a.status END,
			error_message = CASE WHEN $1 THEN $2 ELSE a.error_message END,
			schedulable = CASE WHEN $1 AND a.type <> 'oauth' THEN FALSE ELSE a.schedulable END,
			temp_unschedulable_until = CASE WHEN NOT $1 THEN GREATEST(a.temp_unschedulable_until, NOW() + $3::bigint * INTERVAL '1 second') ELSE a.temp_unschedulable_until END,
			temp_unschedulable_reason = CASE WHEN NOT $1 THEN $2 ELSE a.temp_unschedulable_reason END,
			updated_at = NOW()
		WHERE a.id = $4 AND a.deleted_at IS NULL
			AND a.platform = $5 AND a.type = $6
			AND a.status = $7 AND a.schedulable = $8
			AND COALESCE(a.error_message, '') = $9
			AND a.credentials = $10::jsonb
			AND a.proxy_id IS NOT DISTINCT FROM $11
			AND a.updated_at = $12
		RETURNING a.id
		)
		INSERT INTO scheduler_outbox (event_type, account_id, group_id, payload)
		SELECT $13, updated.id, NULL, NULL FROM updated
	`, mutation.Permanent, mutation.Message, int64(mutation.Cooldown/time.Second), expected.ID,
		expected.Platform, expected.Type, expected.Status, expected.Schedulable, expected.ErrorMessage,
		string(credentials), proxyID, expected.UpdatedAt, service.SchedulerOutboxEventAccountChanged)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	if err != nil || affected == 0 {
		return false, err
	}
	r.syncSchedulerAccountSnapshotDetached(ctx, expected.ID)
	return true, nil
}

func (r *accountRepository) ClearOpenAICredentialCooldownIfUnchanged(ctx context.Context, expected *service.Account) (bool, error) {
	if scoped := r.accountTransactionScope(ctx); scoped != r {
		return scoped.ClearOpenAICredentialCooldownIfUnchanged(ctx, expected)
	}
	if expected == nil || !expected.IsOpenAIOAuth() || expected.UpdatedAt.IsZero() || expected.TempUnschedulableUntil == nil {
		return false, nil
	}
	credentials, err := json.Marshal(normalizeJSONMap(expected.Credentials))
	if err != nil {
		return false, err
	}
	var proxyID any
	if expected.ProxyID != nil && !expected.IsRandomProxy() {
		proxyID = *expected.ProxyID
	}
	result, err := r.sql.ExecContext(ctx, `
		WITH updated AS (
		UPDATE accounts AS a SET temp_unschedulable_until = NULL, temp_unschedulable_reason = NULL, updated_at = NOW()
		WHERE a.id = $1 AND a.deleted_at IS NULL AND a.platform = 'openai' AND a.type = 'oauth'
			AND a.status = 'active' AND a.schedulable IS TRUE
			AND a.credentials = $2::jsonb AND a.proxy_id IS NOT DISTINCT FROM $3
			AND a.updated_at = $4 AND COALESCE(a.error_message, '') = $5
			AND a.temp_unschedulable_until = $6 AND a.temp_unschedulable_reason = $7
		RETURNING a.id
		)
		INSERT INTO scheduler_outbox (event_type, account_id, group_id, payload)
		SELECT $8, updated.id, NULL, NULL FROM updated
	`, expected.ID, string(credentials), proxyID, expected.UpdatedAt, expected.ErrorMessage,
		expected.TempUnschedulableUntil, expected.TempUnschedulableReason, service.SchedulerOutboxEventAccountChanged)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	if err != nil || affected == 0 {
		return false, err
	}
	r.syncSchedulerAccountSnapshotDetached(ctx, expected.ID)
	return true, nil
}
