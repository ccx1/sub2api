package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// Before is the membership before this mode took ownership; After is the last
// membership written/observed by this mode. Nil means absent. Keep both across
// route expiry and recovery so leaving the mode can undo only owned changes.
type astraGroupMembership struct {
	GroupID int64         `json:"group_id"`
	Before  *qualityGroup `json:"before"`
	After   *qualityGroup `json:"after"`
}

func astraSchedulingGroups(ctx context.Context, tx *sql.Tx, id int64) ([]qualityGroup, error) {
	rows, err := tx.QueryContext(ctx, `SELECT account_id,group_id,priority,created_at,allowed_models
 FROM account_groups WHERE account_id=$1 ORDER BY group_id FOR UPDATE`, id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var groups []qualityGroup
	for rows.Next() {
		var g qualityGroup
		var allowed []byte
		if err = rows.Scan(&g.AccountID, &g.GroupID, &g.Priority, &g.CreatedAt, &allowed); err != nil {
			return nil, err
		}
		g.AllowedModels = allowed
		groups = append(groups, g)
	}
	return groups, rows.Err()
}

func astraMembershipEqual(a, b *qualityGroup) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.AccountID == b.AccountID && a.GroupID == b.GroupID && a.Priority == b.Priority &&
		a.CreatedAt.Equal(b.CreatedAt) && astraJSONEqual(a.AllowedModels, b.AllowedModels)
}

// Runs inside the settings/account transaction. A conflict rolls back the whole
// action, including earlier group writes, ownership and cache invalidation.
func reconcileAstraGroups(ctx context.Context, tx *sql.Tx, id int64, state *astraActionState, groups []qualityGroup, ready, restore bool) (changed, dirty bool, err error) {
	current := make(map[int64]*qualityGroup, len(groups))
	for i := range groups {
		current[groups[i].GroupID] = &groups[i]
	}
	if len(state.Memberships) == 0 {
		// Upgrade legacy removal-only ownership without losing original priority,
		// timestamps or per-membership model restrictions.
		removed := make(map[int64]*qualityGroup, len(state.Removed))
		for i := range state.Removed {
			removed[state.Removed[i].GroupID] = &state.Removed[i]
		}
		for _, gid := range state.GroupIDs {
			m := astraGroupMembership{GroupID: gid, Before: current[gid], After: current[gid]}
			if original, ok := removed[gid]; ok {
				m.Before, m.After = original, nil
			}
			state.Memberships = append(state.Memberships, m)
		}
		state.Removed = nil
		dirty = true
	}
	for _, m := range state.Memberships {
		if !astraMembershipEqual(current[m.GroupID], m.After) {
			return false, false, errors.New("astra_restore_conflict")
		}
	}
	// 先锁定并验证完整目标集合，不能在写过前几个组后才发现后续目标受保护。
	if err = validateAstraGroupTargets(ctx, tx, id, state); err != nil {
		return false, false, err
	}
	for i := range state.Memberships {
		m := &state.Memberships[i]
		var desired *qualityGroup
		if restore || ready {
			desired = m.Before
		}
		if !restore && ready && desired == nil {
			if m.After != nil {
				desired = m.After
			} else {
				// New memberships follow the normal group defaults. Existing
				// memberships retain their priority and model restrictions.
				desired = &qualityGroup{AccountID: id, GroupID: m.GroupID, Priority: 50}
			}
		}
		if astraMembershipEqual(m.After, desired) {
			continue
		}
		if desired == nil {
			if _, err = tx.ExecContext(ctx, `DELETE FROM account_groups WHERE account_id=$1 AND group_id=$2`, id, m.GroupID); err != nil {
				return false, false, err
			}
		} else {
			var created, allowed any
			if !desired.CreatedAt.IsZero() {
				created = desired.CreatedAt
			}
			if len(desired.AllowedModels) > 0 {
				allowed = string(desired.AllowedModels)
			}
			inserted := *desired
			err = tx.QueryRowContext(ctx, `INSERT INTO account_groups(account_id,group_id,priority,created_at,allowed_models)
 VALUES($1,$2,$3,COALESCE($4::timestamptz,clock_timestamp()),$5)
 ON CONFLICT (account_id,group_id) DO NOTHING RETURNING created_at`, id, m.GroupID, desired.Priority, created, allowed).Scan(&inserted.CreatedAt)
			if errors.Is(err, sql.ErrNoRows) {
				return false, false, errors.New("astra_restore_conflict")
			}
			if err != nil {
				return false, false, err
			}
			desired = &inserted
		}
		m.After = desired
		changed, dirty = true, true
	}
	return changed, dirty, nil
}

func validateAstraGroupOwnership(ctx context.Context, tx *sql.Tx, id int64, extra map[string]any, groupIDs []int64) error {
	if service.ExclusiveAccountSelected(&service.Account{Extra: extra}) || extra[service.QualityAdmissionPrecheckExtraKey] != nil {
		return errors.New("astra_group_ownership_protected")
	}
	var protected bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (
 SELECT 1 FROM quality_admission_rules rule
 WHERE rule.deleted_at IS NULL AND rule.config->'enabled'='true'::jsonb
 AND ((rule.config->>'source_group_id')::bigint=ANY($2)
 OR (rule.config->>'target_group_id')::bigint=ANY($2)
 OR (rule.config->>'failure_group_id')::bigint=ANY($2)
 OR EXISTS(SELECT 1 FROM quality_admission_candidates c WHERE c.account_id=$1 AND c.rule_id=rule.id)
 OR EXISTS(SELECT 1 FROM account_groups ag WHERE ag.account_id=$1 AND
 ag.group_id IN ((rule.config->>'source_group_id')::bigint,(rule.config->>'target_group_id')::bigint)))
 )`, id, pq.Array(groupIDs)).Scan(&protected)
	if err != nil {
		return err
	}
	if protected {
		return errors.New("astra_group_ownership_protected")
	}
	return nil
}

func validateAstraGroupTargets(ctx context.Context, tx *sql.Tx, id int64, state *astraActionState) error {
	var shared, consent, privacy, enabled, disabled, exclusive, ownerActive bool
	var kind string
	err := tx.QueryRowContext(ctx, `SELECT a.type,
 (s.account_id IS NOT NULL OR COALESCE(a.extra,'{}'::jsonb) ? 'shared_pool_owner_id'),
 COALESCE(a.extra->'shared_pool_dispatch_consent'='true'::jsonb,FALSE),
 COALESCE(a.extra->>'privacy_mode'='training_off',FALSE)
 FROM accounts a LEFT JOIN shared_pool_accounts s ON s.account_id=a.id WHERE a.id=$1`, id).
		Scan(&kind, &shared, &consent, &privacy)
	if err != nil {
		return err
	}
	if shared {
		err = tx.QueryRowContext(ctx, `SELECT s.enabled,s.admin_disabled,s.exclusive_mode,u.status='active' AND u.deleted_at IS NULL
 FROM shared_pool_accounts s JOIN users u ON u.id=s.owner_user_id WHERE s.account_id=$1
 FOR UPDATE OF s FOR SHARE OF u`, id).Scan(&enabled, &disabled, &exclusive, &ownerActive)
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("astra_group_ownership_protected")
		}
		if err != nil {
			return err
		}
		if !enabled || disabled || exclusive || !ownerActive {
			return errors.New("astra_group_ownership_protected")
		}
	}
	ids := make([]int64, 0, len(state.Memberships))
	for _, m := range state.Memberships {
		ids = append(ids, m.GroupID)
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,platform,status,subscription_type,is_exclusive,is_shared_pool,require_oauth_only,exclusive_owner_user_id,require_privacy_set
 FROM groups WHERE id=ANY($1) AND deleted_at IS NULL ORDER BY id FOR SHARE`, pq.Array(ids))
	if err != nil {
		return err
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var g service.Group
		if err = rows.Scan(&g.ID, &g.Platform, &g.Status, &g.SubscriptionType, &g.IsExclusive, &g.IsSharedPool, &g.RequireOAuthOnly, &g.ExclusiveOwnerUserID, &g.RequirePrivacySet); err != nil {
			return err
		}
		if !astraGroupTargetAllowed(&g, kind, shared, consent) || (g.RequirePrivacySet && !privacy) {
			return errors.New("astra_group_target_protected")
		}
		count++
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if count != len(ids) {
		return errors.New("astra_restore_conflict")
	}
	if shared {
		_, err = tx.ExecContext(ctx, `UPDATE shared_pool_accounts SET assigned=TRUE,updated_at=NOW() WHERE account_id=$1`, id)
	}
	return err
}

func astraGroupTargetAllowed(g *service.Group, kind string, shared, consent bool) bool {
	if g == nil || !g.IsActive() || g.ExclusiveOwnerUserID != nil || g.IsExclusive ||
		(g.Platform != service.PlatformOpenAI && g.Platform != service.PlatformComposite) ||
		(g.RequireOAuthOnly && kind != service.AccountTypeOAuth) {
		return false
	}
	if shared {
		return sharedAccountGroupAllowed(g, service.PlatformOpenAI, kind, consent)
	}
	return true
}
