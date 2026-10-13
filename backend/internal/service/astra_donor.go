package service

import (
	"context"
	"errors"
	"time"
)

type AstraDonorValidator interface {
	ValidateAstraDonor(context.Context, int64) error
}

type AstraDonorIdentitySource interface {
	AstraDonorIdentity(context.Context, int64) (string, error)
}

var ErrAstraDonorUnavailable = errors.New("astra_source_exclusive_ineligible")

// 借票只借路由信息；号主权益和优选资格必须同时有效，不等价于开放业务调度。
func ValidateExclusiveAstraDonor(ctx context.Context, repo any, a *Account) error {
	if a.IsVM2APIExecution() {
		return ErrAstraDonorUnavailable
	}
	if a == nil {
		return nil
	}
	selected := ExclusiveAccountSelected(a)
	_, shared := a.Extra[SharedPoolOwnerKey]
	if !selected && !shared {
		return nil
	}
	source, ok := repo.(ExclusiveAccessRepository)
	if !ok {
		return ErrAstraDonorUnavailable
	}
	state, err := source.ExclusiveAccountState(ctx, a.ID)
	if err == nil && state != nil && !state.Selected && !selected {
		return nil
	}
	if err != nil || !ExclusiveAstraDonorEligible(state, time.Now()) || !ExclusiveSystemProxyAllowed(a, state) {
		return ErrAstraDonorUnavailable
	}
	return nil
}

func ExclusiveSystemProxyAllowed(a *Account, state *ExclusiveAccountState) bool {
	if a != nil && a.IsVM2APIExecution() {
		return state != nil
	}
	return a != nil && state != nil && (state.WithProxy || !a.IsRandomProxy() && a.ProxyID != nil && *a.ProxyID > 0)
}

func ExclusiveAstraDonorEligible(state *ExclusiveAccountState, now time.Time) bool {
	return state != nil && state.Selected && state.Active && state.Usable && state.OwnerUserID > 0 && state.OwnerActive &&
		!state.AdminDisabled && !state.Deleted && state.RevokedAt == nil && state.ExpiresAt != nil && now.Before(*state.ExpiresAt) &&
		(state.QualityStatus == "admitted" || state.QualityStatus == "checking") && state.QualityQualified && state.QualityGroupMember && state.QualityGroupID > 0
}
