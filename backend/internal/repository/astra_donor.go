package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

const astraExclusiveDonorSQL = ` AND COALESCE(a.extra->>'execution_mode','local')<>'vm2api'
 AND (NOT EXISTS(SELECT 1 FROM shared_pool_accounts exclusive_owner WHERE exclusive_owner.account_id=a.id AND exclusive_owner.exclusive_mode) OR EXISTS(
	SELECT 1 FROM exclusive_account_grants e JOIN shared_pool_accounts s ON s.account_id=e.account_id
	JOIN users u ON u.id=e.owner_user_id JOIN groups private ON private.id=e.group_id
	JOIN quality_admission_candidates c ON c.account_id=e.account_id
	JOIN quality_admission_rules rule ON rule.id=c.rule_id
	JOIN account_groups admitted ON admitted.account_id=e.account_id AND admitted.group_id=(rule.config->>'target_group_id')::bigint
	JOIN groups preferred ON preferred.id=admitted.group_id
	WHERE e.account_id=a.id AND e.owner_user_id=s.owner_user_id AND s.exclusive_mode AND NOT s.admin_disabled
	AND e.upstream_identity=s.upstream_identity
	AND e.expires_at>NOW() AND e.revoked_at IS NULL AND e.finalized_at IS NULL
	AND u.status='active' AND u.deleted_at IS NULL AND private.exclusive_owner_user_id=e.owner_user_id
	AND private.deleted_at IS NULL AND private.status='active'
	AND EXISTS(SELECT 1 FROM account_groups own WHERE own.account_id=e.account_id AND own.group_id=e.group_id)
	AND c.qualified_at IS NOT NULL AND c.admitted_at IS NOT NULL
	AND (c.status='admitted' OR (c.status='checking' AND c.membership->'continuous_checking'='true'::jsonb))
	AND c.generation=(rule.config->>'generation')::bigint
	AND rule.deleted_at IS NULL AND rule.config->'enabled'='true'::jsonb
	AND preferred.deleted_at IS NULL AND preferred.status='active'))`

func (r *accountRepository) ValidateAstraDonor(ctx context.Context, id int64) error {
	_, err := r.AstraDonorIdentity(ctx, id)
	return err
}

func (r *accountRepository) AstraDonorIdentity(ctx context.Context, id int64) (string, error) {
	account, err := r.GetByID(ctx, id)
	if err != nil || account == nil || account.IsVM2APIExecution() || !account.IsOpenAIOAuthLike() || !account.IsActive() || account.IsShadow() ||
		account.ExpiresAt != nil && !time.Now().Before(*account.ExpiresAt) {
		return "", service.ErrAstraDonorUnavailable
	}
	_, shared := account.Extra[service.SharedPoolOwnerKey]
	if !service.ExclusiveAccountSelected(account) && !shared {
		return "", nil
	}
	state, err := r.ExclusiveAccountState(ctx, id)
	if err == nil && state != nil && !state.Selected && !service.ExclusiveAccountSelected(account) {
		return "", nil
	}
	if err != nil || !service.ExclusiveAstraDonorEligible(state, time.Now()) || !service.ExclusiveSystemProxyAllowed(account, state) {
		return "", service.ErrAstraDonorUnavailable
	}
	return fmt.Sprintf("%d:%d:%d:%d:%d:%v", state.OwnerUserID, state.Version, state.QualityRuleID, state.QualityGeneration, state.QualityGroupID, state.QualityAdmittedAt), nil
}

func astraDonorIdentity(ctx context.Context, resolver service.AstraSourceProxyResolver, id int64) (string, error) {
	if source, ok := resolver.(service.AstraDonorIdentitySource); ok {
		return source.AstraDonorIdentity(ctx, id)
	}
	return "", validateAstraDonor(ctx, resolver, id)
}

func validateAstraDonor(ctx context.Context, resolver service.AstraSourceProxyResolver, id int64) error {
	if validator, ok := resolver.(service.AstraDonorValidator); ok {
		return validator.ValidateAstraDonor(ctx, id)
	}
	return nil
}

func (p *codexGatewayPinUpstream) validateDonor(ctx context.Context, id int64) error {
	identity, err := astraDonorIdentity(ctx, p.proxyResolver, id)
	p.mu.Lock()
	route, exists := p.routes[id]
	p.mu.Unlock()
	if err == nil && exists && route.donorIdentity != identity {
		err = service.ErrAstraDonorUnavailable
	}
	if err != nil {
		p.mu.Lock()
		delete(p.routes, id)
		if p.activeSource == id {
			p.activeSource = 0
		}
		p.mu.Unlock()
		p.targetMu.Lock()
		for target, check := range p.targetChecks {
			if check.sourceID == id {
				delete(p.targetChecks, target)
			}
		}
		p.targetMu.Unlock()
		return err
	}
	return nil
}

func (p *codexGatewayPinUpstream) purgeInvalidDonors(ctx context.Context) {
	p.mu.Lock()
	ids := make([]int64, 0, len(p.routes))
	for id := range p.routes {
		ids = append(ids, id)
	}
	p.mu.Unlock()
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		_ = p.validateDonor(ctx, id)
	}
}
