package repository

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *qualityAdmissionRepository) QualityAdmissionClaimAuthorized(ctx context.Context, claim *service.QualityAdmissionClaim) (bool, error) {
	if claim == nil || claim.AccountID <= 0 || claim.Lease == "" {
		return false, nil
	}
	var allowed bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS(
		SELECT 1 FROM quality_admission_candidates c JOIN quality_admission_rules rule ON rule.id=c.rule_id
		JOIN shared_pool_accounts s ON s.account_id=c.account_id JOIN users owner ON owner.id=s.owner_user_id
		JOIN exclusive_account_grants e ON e.account_id=c.account_id AND e.owner_user_id=s.owner_user_id
		WHERE c.account_id=$1 AND c.rule_id=$2 AND c.generation=$3 AND c.lease=$4 AND c.lease_revision=$5
		AND c.status='checking' AND c.lease_until>NOW() AND rule.deleted_at IS NULL
		AND rule.config->'enabled'='true'::jsonb AND (rule.config->>'generation')::bigint=$3
		AND (rule.config->>'revision')::bigint=$5 AND s.exclusive_mode AND NOT s.admin_disabled
		AND owner.status='active' AND owner.deleted_at IS NULL AND e.revoked_at IS NULL
		AND e.finalized_at IS NULL AND e.expires_at>NOW() AND e.upstream_identity=s.upstream_identity
		AND EXISTS(SELECT 1 FROM account_groups ag WHERE ag.account_id=c.account_id AND ag.group_id=
		CASE WHEN c.membership->'continuous_checking'='true'::jsonb THEN (rule.config->>'target_group_id')::bigint
		ELSE (rule.config->>'source_group_id')::bigint END))`, claim.AccountID, claim.Policy.ID, claim.Policy.Generation, claim.Lease, claim.Policy.Revision).Scan(&allowed)
	return allowed, err
}
