package repository

import (
	"context"
	"encoding/json"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *accountRepository) ExclusiveAccountState(ctx context.Context, id int64) (*service.ExclusiveAccountState, error) {
	return readExclusiveAccountState(ctx, r.sql, id)
}
func (r *exclusiveHostingRepository) ExclusiveAccountState(ctx context.Context, id int64) (*service.ExclusiveAccountState, error) {
	return readExclusiveAccountState(ctx, r.db, id)
}
func readExclusiveAccountState(ctx context.Context, exec sqlExecutor, id int64) (*service.ExclusiveAccountState, error) {
	rows, err := exec.QueryContext(ctx, `SELECT a.id,s.owner_user_id,(u.status='active' AND u.deleted_at IS NULL),s.exclusive_mode,s.admin_disabled,a.deleted_at IS NOT NULL,
 COALESCE(g.group_id,0),COALESCE(g.event_id,0),COALESCE(g.version,0),COALESCE(s.upstream_identity,''),g.expires_at,g.revoked_at,
 COALESCE(e.revoke_reason,''),COALESCE(g.with_proxy,FALSE),CASE WHEN a.extra->>'exclusive_quality_status'='unconfigured' THEN 'unconfigured' ELSE COALESCE(q.status,'unconfigured') END,COALESCE(q.rule_id,0),COALESCE(q.generation,0),
 COALESCE((qr.config->>'target_group_id')::bigint,0),q.qualified_at,
 EXISTS(SELECT 1 FROM account_groups ag JOIN groups preferred ON preferred.id=ag.group_id WHERE ag.account_id=a.id AND ag.group_id=(qr.config->>'target_group_id')::bigint AND preferred.status='active' AND preferred.deleted_at IS NULL),
 COALESCE(g.upstream_identity,''),COALESCE(qr.config->>'generation','0')::bigint,
 q.admitted_at,COALESCE(q.membership->>'continuous_checking','false')::boolean,
 EXISTS(SELECT 1 FROM account_groups ag JOIN groups pg ON pg.id=ag.group_id WHERE ag.account_id=a.id AND ag.group_id=g.group_id AND pg.exclusive_owner_user_id=s.owner_user_id AND pg.deleted_at IS NULL AND pg.status='active'),COALESCE(g.finalized_at IS NULL AND g.owner_user_id=s.owner_user_id,FALSE),a.platform,a.credentials,COALESCE(s.upstream_identity_source,''),
 COALESCE(a.extra->>'execution_mode','local')='vm2api' OR COALESCE(g.with_proxy,FALSE)
 OR (COALESCE(a.extra->>'proxy_mode','')<>'random' AND EXISTS(SELECT 1 FROM shared_pool_proxies sp WHERE sp.proxy_id=a.proxy_id AND sp.owner_user_id=s.owner_user_id)),a.type,
 COALESCE(a.extra->>'execution_mode','local')='vm2api'
 FROM accounts a JOIN shared_pool_accounts s ON s.account_id=a.id JOIN users u ON u.id=s.owner_user_id
 LEFT JOIN exclusive_account_grants g ON g.account_id=a.id LEFT JOIN exclusive_grant_events e ON e.id=g.event_id
 LEFT JOIN quality_admission_candidates q ON q.account_id=a.id LEFT JOIN quality_admission_rules qr ON qr.id=q.rule_id AND qr.deleted_at IS NULL AND qr.config->'enabled'='true'::jsonb
 WHERE a.id=$1`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err = rows.Err(); err != nil {
			return nil, err
		}
		return nil, nil
	}
	s := &service.ExclusiveAccountState{}
	var qualified *time.Time
	var grantIdentity string
	var ruleGeneration int64
	var admittedAt *time.Time
	var continuous, privateMember, unfinished, vmExecution bool
	var platform, identitySource, kind string
	var credentials []byte
	err = rows.Scan(&s.AccountID, &s.OwnerUserID, &s.OwnerActive, &s.Selected, &s.AdminDisabled, &s.Deleted, &s.GroupID, &s.EventID, &s.Version, &s.UpstreamIdentity, &s.ExpiresAt, &s.RevokedAt, &s.RevokeReason, &s.WithProxy, &s.QualityStatus, &s.QualityRuleID, &s.QualityGeneration, &s.QualityGroupID, &qualified, &s.QualityGroupMember, &grantIdentity, &ruleGeneration, &admittedAt, &continuous, &privateMember, &unfinished, &platform, &credentials, &identitySource, &s.ProxyAllowed, &kind, &vmExecution)
	if err != nil {
		return nil, err
	}
	s.Active = s.Selected && unfinished && s.ExpiresAt != nil && time.Now().Before(*s.ExpiresAt) && s.RevokedAt == nil && !s.Deleted && grantIdentity != "" && grantIdentity == s.UpstreamIdentity
	var parsedCredentials map[string]any
	if err = json.Unmarshal(credentials, &parsedCredentials); err != nil {
		return nil, err
	}
	currentIdentity := service.ExclusiveUpstreamIdentity(platform, parsedCredentials, kind)
	if currentIdentity != s.UpstreamIdentity && !(currentIdentity == "" && identitySource == "admin") {
		s.Active = false
	}
	s.PrivateGroupActive = privateMember
	s.Usable = s.Active && s.OwnerActive && !s.AdminDisabled && privateMember && s.ProxyAllowed
	s.IdentityRequired = s.UpstreamIdentity == ""
	s.IdentitySource = identitySource
	s.QualityAdmittedAt = admittedAt
	s.QualityQualified = qualified != nil && s.QualityGeneration > 0 && s.QualityGeneration == ruleGeneration && (s.QualityStatus == "admitted" || s.QualityStatus == "checking" && continuous && admittedAt != nil || s.QualityStatus == "standby")
	s.BorrowReady = !vmExecution && s.Usable && s.QualityQualified && s.QualityGroupMember && (s.QualityStatus == "admitted" || s.QualityStatus == "checking")
	return s, rows.Err()
}
func (r *exclusiveHostingRepository) SetMode(ctx context.Context, userID, id int64, enabled bool) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = lockAdmissionRules(ctx, tx); err != nil {
		return err
	}
	if enabled {
		cfg, err := exclusiveSettings(ctx, tx)
		if err != nil {
			return err
		}
		if !cfg.Enabled {
			return exclusiveError("EXCLUSIVE_DISABLED", "独享托管尚未开放")
		}
	}
	if err = lockSharedAccount(ctx, tx, userID, id); err != nil {
		return err
	}
	var shared, active bool
	if err = tx.QueryRowContext(ctx, `SELECT s.enabled,EXISTS(SELECT 1 FROM exclusive_account_grants g WHERE g.account_id=s.account_id AND g.revoked_at IS NULL AND g.expires_at>NOW()) FROM shared_pool_accounts s WHERE s.account_id=$1`, id).Scan(&shared, &active); err != nil {
		return err
	}
	if active && !enabled {
		return exclusiveError("EXCLUSIVE_ALREADY_ACTIVE", "有效独享权益不可自行关闭，请联系管理员")
	}
	if enabled && shared {
		return exclusiveError("EXCLUSIVE_SHARING_ACTIVE", "请先关闭共享再选择独享")
	}
	if _, err = tx.ExecContext(ctx, `UPDATE shared_pool_accounts SET exclusive_mode=$2,updated_at=NOW() WHERE account_id=$1`, id, enabled); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE accounts SET extra=COALESCE(extra,'{}')||jsonb_build_object('exclusive_mode',$2::boolean)||CASE WHEN $2 THEN '{"shared_pool_dispatch_consent":false,"shared_pool_enabled":false}'::jsonb ELSE '{}'::jsonb END,updated_at=NOW() WHERE id=$1`, id, enabled); err != nil {
		return err
	}
	if err = enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountChanged, &id, nil, nil); err != nil {
		return err
	}
	return tx.Commit()
}
func (r *exclusiveHostingRepository) Groups(ctx context.Context, userID int64) ([]service.ExclusiveUserGroup, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT g.id,g.name,g.platform,g.exclusive_owner_user_id FROM groups g WHERE g.exclusive_owner_user_id=$1 AND g.deleted_at IS NULL ORDER BY g.id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []service.ExclusiveUserGroup{}
	for rows.Next() {
		var v service.ExclusiveUserGroup
		if err = rows.Scan(&v.ID, &v.Name, &v.Platform, &v.OwnerUserID); err != nil {
			return nil, err
		}
		items = append(items, v)
	}
	return items, rows.Err()
}

var _ service.ExclusiveAccessRepository = (*accountRepository)(nil)
