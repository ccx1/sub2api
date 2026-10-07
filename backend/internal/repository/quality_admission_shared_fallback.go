package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func admissionSharedOriginalGroups(ctx context.Context, tx *sql.Tx, a *admissionAccount, p *service.QualityAdmissionPolicy) ([]int64, error) {
	var defaultsRaw, tiersRaw []byte
	if err := tx.QueryRowContext(ctx, `SELECT default_group_ids,subscription_group_ids FROM shared_pool_settings WHERE id=1 FOR SHARE`).
		Scan(&defaultsRaw, &tiersRaw); err != nil {
		return nil, err
	}
	var defaults service.SharedPoolDefaultGroupIDs
	var tiers service.SharedPoolSubscriptionGroupIDs
	if err := json.Unmarshal(defaultsRaw, &defaults); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(tiersRaw, &tiers); err != nil {
		return nil, err
	}
	tier := service.SharedPoolOverviewTierForAccount(a.Account)
	ids, err := filterAdmissionFallback(ctx, tx, a, p, tiers[a.Platform][tier], true)
	if err != nil || len(ids) > 0 {
		return ids, err
	}
	return filterAdmissionFallback(ctx, tx, a, p, defaults[a.Platform], false)
}

func filterAdmissionFallback(ctx context.Context, tx *sql.Tx, a *admissionAccount, p *service.QualityAdmissionPolicy, ids []int64, allowTier bool) ([]int64, error) {
	result := []int64{}
	seen := map[int64]bool{}
	for _, id := range ids {
		if id <= 0 || id == p.SourceGroupID || seen[id] {
			continue
		}
		copy := *p
		copy.TargetGroupID = id
		copy.ModelID = ""
		g, err := admissionTarget(ctx, tx, &copy)
		if errors.Is(err, admissionInvalidGroup()) {
			continue
		}
		if err != nil {
			return nil, err
		}
		allowed := sharedAccountDefaultGroupAllowed(g, a.Platform, a.Type, service.SharedPoolDispatchConsented(a.Account))
		if !allowed && allowTier {
			allowed, err = sharedAccountTierGroupAllowed(ctx, tx, a.Account, g)
			if err != nil {
				return nil, err
			}
		}
		if allowed {
			result = append(result, id)
			seen[id] = true
		}
	}
	return result, nil
}
