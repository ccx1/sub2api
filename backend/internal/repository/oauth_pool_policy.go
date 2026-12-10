package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/lib/pq"
)

func (r *accountRepository) GetOAuthPoolPolicy(ctx context.Context) (service.OAuthPoolPolicyConfig, *service.OAuthPoolState, error) {
	c := service.DefaultOAuthPoolPolicyConfig()
	var raw string
	row, err := r.sql.QueryContext(ctx, "SELECT value FROM settings WHERE key=$1", service.OAuthPoolPolicySettingKey)
	if err != nil {
		return c, nil, err
	}
	defer row.Close()
	if row.Next() {
		if err = row.Scan(&raw); err != nil {
			return c, nil, err
		}
		c, err = service.DecodeOAuthPoolPolicy(raw)
		if err != nil {
			return c, nil, err
		}
	}
	if err = row.Err(); err != nil {
		return c, nil, err
	}
	state := &service.OAuthPoolState{}
	rows, err := r.sql.QueryContext(ctx, "SELECT value FROM settings WHERE key=$1", service.OAuthPoolRuntimeSettingKey)
	if err != nil {
		return c, nil, err
	}
	defer rows.Close()
	if rows.Next() {
		if err = rows.Scan(&raw); err == nil {
			err = json.Unmarshal([]byte(raw), state)
		}
	}
	return c, state, err
}

func (r *accountRepository) SaveOAuthPoolPolicy(ctx context.Context, c service.OAuthPoolPolicyConfig) (service.OAuthPoolPolicyConfig, error) {
	if err := c.Validate(); err != nil {
		return c, err
	}
	accounts, err := r.GetByIDs(ctx, c.TargetAccountIDs)
	if err != nil {
		return c, err
	}
	if len(accounts) != len(c.TargetAccountIDs) {
		return c, service.ErrAccountNotFound
	}
	versions := map[int64]time.Time{}
	for _, a := range accounts {
		if !service.ValidOAuthPoolTarget(a) {
			return c, errors.New("pool targets must be active local non-private OpenAI API keys")
		}
		versions[a.ID] = a.UpdatedAt
	}
	db, ok := r.sql.(*sql.DB)
	if !ok {
		return c, errors.New("OAuth policy requires transactional repository")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return c, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "INSERT INTO settings(key,value) VALUES($1,'{}') ON CONFLICT(key) DO NOTHING", service.OAuthPoolPolicySettingKey); err != nil {
		return c, err
	}
	var old string
	if err = tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE key=$1 FOR UPDATE", service.OAuthPoolPolicySettingKey).Scan(&old); err != nil {
		return c, err
	}
	previous, _ := service.DecodeOAuthPoolPolicy(old)
	if previous.Revision != c.Revision {
		return c, errors.New("OAuth pool policy changed; reload before saving")
	}
	c.Revision = uuid.NewString()
	c.TargetVersions = versions
	raw, err := json.Marshal(service.OAuthPoolPolicyStored{OAuthPoolPolicyConfig: c, Versions: versions})
	if err != nil {
		return c, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE settings SET value=$2 WHERE key=$1", service.OAuthPoolPolicySettingKey, string(raw)); err != nil {
		return c, err
	}
	return c, tx.Commit()
}

func (r *accountRepository) RunOAuthPoolCycle(ctx context.Context, c service.OAuthPoolPolicyConfig, o service.OAuthPoolObservation, targets []*service.Account) (*service.OAuthPoolState, error) {
	db, ok := r.sql.(*sql.DB)
	if !ok {
		return nil, errors.New("OAuth policy requires transactional repository")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var raw string
	if err = tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE key=$1 FOR SHARE", service.OAuthPoolPolicySettingKey).Scan(&raw); err != nil {
		return nil, err
	}
	current, err := service.DecodeOAuthPoolPolicy(raw)
	if err != nil {
		return nil, err
	}
	if current.Revision != c.Revision {
		return nil, errors.New("OAuth pool policy changed")
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO settings(key,value) VALUES($1,'{}') ON CONFLICT(key) DO NOTHING", service.OAuthPoolRuntimeSettingKey); err != nil {
		return nil, err
	}
	if err = tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE key=$1 FOR UPDATE", service.OAuthPoolRuntimeSettingKey).Scan(&raw); err != nil {
		return nil, err
	}
	state := &service.OAuthPoolState{}
	if err = json.Unmarshal([]byte(raw), state); err != nil {
		return nil, err
	}
	actions := service.PlanOAuthPoolCycle(state, current, o, targets)
	if current.Enabled && !current.ObserveOnly && state.RecoveryReady {
		for id, due := range state.ResumeAt {
			if !o.At.Before(due) {
				actions = append(actions, service.OAuthPoolAction{AccountID: id, Action: "resume", Expected: state.Owned[id]})
			}
		}
	}
	sort.Slice(actions, func(i, j int) bool { return actions[i].AccountID < actions[j].AccountID })
	changed := []int64{}
	for _, action := range actions {
		at := o.At.UTC().Truncate(time.Microsecond)
		open := action.Action == "open" || action.Action == "resume"
		// Timer save also takes this account lock before writing its pending task.
		// Lock in a separate statement so the following snapshot observes a timer
		// committed while this transaction was waiting for the account row.
		var lockedID int64
		if err = tx.QueryRowContext(ctx, "SELECT id FROM accounts WHERE id=$1 FOR UPDATE", action.AccountID).Scan(&lockedID); errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		row := tx.QueryRowContext(ctx, `UPDATE accounts SET schedulable=$3,updated_at=$4 WHERE id=$1 AND updated_at=$2
 AND deleted_at IS NULL AND platform='openai' AND type='apikey' AND status='active' AND parent_account_id IS NULL
 AND (expires_at IS NULL OR expires_at>$4) AND COALESCE(extra->>'exclusive_mode','false')<>'true'
 AND COALESCE(extra->>'execution_mode','local')<>'vm2api' AND NOT COALESCE(extra,'{}'::jsonb)?'shared_pool_owner_id'
 AND NOT EXISTS(SELECT 1 FROM account_schedulable_timers timer WHERE timer.account_id=accounts.id AND timer.status='pending')
 AND ($3=false OR COALESCE(extra#>>'{upstream_cost_guard_state,held}','false')<>'true') RETURNING updated_at`, action.AccountID, action.Expected, open, at)
		var stamp time.Time
		if err = row.Scan(&stamp); errors.Is(err, sql.ErrNoRows) {
			delete(state.Owned, action.AccountID)
			delete(state.ResumeAt, action.AccountID)
			continue
		}
		if err != nil {
			return nil, err
		}
		if state.Owned == nil {
			state.Owned = map[int64]time.Time{}
		}
		state.Owned[action.AccountID] = stamp
		if action.Action == "pause" {
			if state.ResumeAt == nil {
				state.ResumeAt = map[int64]time.Time{}
			}
			state.ResumeAt[action.AccountID] = o.At.Add(time.Duration(c.PauseMinutes) * time.Minute)
		}
		if action.Action == "resume" {
			delete(state.ResumeAt, action.AccountID)
		}
		if err = enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountChanged, &action.AccountID, nil, nil); err != nil {
			return nil, err
		}
		changed = append(changed, action.AccountID)
		state.LastAction = &at
	}
	rawState, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE settings SET value=$2 WHERE key=$1", service.OAuthPoolRuntimeSettingKey, string(rawState)); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	for _, id := range changed {
		r.syncSchedulerAccountSnapshotDetached(ctx, id)
	}
	return state, nil
}

// Read final attributed outcomes; recovered attempt rows and local admission errors are excluded.
func (r *accountRepository) OAuthPoolMetric(ctx context.Context, ids []int64, start, end time.Time) (float64, int64, error) {
	if len(ids) == 0 {
		return 0, 0, nil
	}
	query := `WITH successes AS (SELECT DISTINCT api_key_id,request_id FROM usage_logs WHERE created_at >= $1 AND created_at < $2 AND account_id=ANY($3::bigint[]) AND NOT stream),
 failures AS (SELECT DISTINCT ON (COALESCE(api_key_id,0),COALESCE(NULLIF(request_id,''),'error:'||id::text)) api_key_id,request_id
 FROM ops_error_logs WHERE created_at >= $1 AND created_at < $2 AND account_id=ANY($3::bigint[])
 AND (status_code>=400 OR error_type='transport_error' OR report_metadata->>'stream_error'='true')
 AND error_phase IN ('upstream','account_auth','network') AND NOT is_business_limited ORDER BY COALESCE(api_key_id,0),COALESCE(NULLIF(request_id,''),'error:'||id::text),created_at DESC,id DESC)
 SELECT (SELECT COUNT(*) FROM successes),(SELECT COUNT(*) FROM failures f WHERE NOT EXISTS(SELECT 1 FROM successes s WHERE s.api_key_id=f.api_key_id AND s.request_id=f.request_id))`
	rows, err := r.sql.QueryContext(ctx, query, start, end, pq.Array(ids))
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()
	var success, failed int64
	if !rows.Next() {
		return 0, 0, rows.Err()
	}
	if err = rows.Scan(&success, &failed); err != nil {
		return 0, 0, err
	}
	total := success + failed
	if total == 0 {
		return 0, 0, nil
	}
	return 100 * float64(success) / float64(total), total, rows.Err()
}
