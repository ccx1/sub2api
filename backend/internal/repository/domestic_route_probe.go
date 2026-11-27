package repository

import (
	"context"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *accountRepository) ClaimDomesticRouteProbes(ctx context.Context) ([]service.DomesticRouteClaim, error) {
	rows, err := r.sql.QueryContext(ctx, `WITH due AS (
 SELECT id FROM accounts WHERE deleted_at IS NULL AND status='active' AND type='apikey' AND parent_account_id IS NULL
 AND platform IN ('deepseek','qwen','kimi','zhipu','minimax') AND extra @> '{"domestic_route_auto_schedule":true}'
 AND (schedulable OR extra->'domestic_route_probe'->'paused_at_version'=to_jsonb(updated_at))
 AND (extra->'domestic_route_probe_claim'->>'at' IS NULL OR (extra->'domestic_route_probe_claim'->>'at')::timestamptz <= NOW()-INTERVAL '1 hour')
 ORDER BY id LIMIT 16 FOR UPDATE SKIP LOCKED
 ) UPDATE accounts a SET extra=jsonb_set(COALESCE(extra,'{}'::jsonb),'{domestic_route_probe_claim}',jsonb_build_object('at',NOW()))
 FROM due WHERE a.id=due.id RETURNING a.id,NOW(),a.updated_at,a.schedulable`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var claims []service.DomesticRouteClaim
	for rows.Next() {
		var claim service.DomesticRouteClaim
		if err := rows.Scan(&claim.AccountID, &claim.ClaimedAt, &claim.Version, &claim.Schedulable); err != nil {
			return nil, err
		}
		claims = append(claims, claim)
	}
	return claims, rows.Err()
}

func (r *accountRepository) ApplyDomesticRouteProbe(ctx context.Context, claim service.DomesticRouteClaim, enable bool) error {
	changedAt := time.Now().UTC().Truncate(time.Microsecond)
	if !changedAt.After(claim.Version) {
		changedAt = claim.Version.Add(time.Microsecond)
	}
	result, err := r.sql.ExecContext(ctx, `WITH changed AS (
 UPDATE accounts SET schedulable=$3,updated_at=$4,extra=jsonb_set(COALESCE(extra,'{}'::jsonb),'{domestic_route_probe}',
 jsonb_build_object('at',$2::timestamptz,'enabled',$3::boolean,'paused_at_version',CASE WHEN $3 THEN NULL ELSE to_jsonb($4::timestamptz) END))
 WHERE id=$1 AND deleted_at IS NULL AND status='active' AND parent_account_id IS NULL
 AND extra @> '{"domestic_route_auto_schedule":true}' AND updated_at=$5 AND schedulable=$6
 AND extra->'domestic_route_probe_claim'->'at'=to_jsonb($2::timestamptz)
 RETURNING id
 ) INSERT INTO scheduler_outbox (event_type,account_id) SELECT $7,id FROM changed`, claim.AccountID, claim.ClaimedAt, enable, changedAt, claim.Version, claim.Schedulable, service.SchedulerOutboxEventAccountChanged)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n > 0 {
		r.syncSchedulerAccountSnapshot(ctx, claim.AccountID)
	}
	return nil
}
