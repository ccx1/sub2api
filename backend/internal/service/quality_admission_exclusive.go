package service

import (
	"context"
	"time"
)

// 质检授权与公共调度授权分离，独享账号不需要打开共享开关。
func QualityAdmissionExclusiveActive(a *Account) bool {
	return ExclusiveAccountActive(a) && QualityAdmissionPrivateGroupID(a) > 0
}

func QualityAdmissionPrivateGroupID(a *Account) int64 {
	if a == nil || a.Extra["exclusive_mode"] != true {
		return 0
	}
	return sharedPoolBillingOwnerID(a.Extra["exclusive_group_id"])
}

func qualityAdmissionSharingAuthorized(a *Account) bool {
	if a == nil {
		return false
	}
	if a.Extra["exclusive_mode"] == true {
		return QualityAdmissionExclusiveActive(a) && a.Extra[SharedPoolAdminDisabledKey] != true
	}
	_, shared := a.Extra[SharedPoolOwnerKey]
	return !shared || SharedPoolSharingAllowed(a) && SharedPoolDispatchConsented(a)
}

func qualityAdmissionSchedulable(a *Account) bool {
	return a != nil && a.IsSchedulable()
}

func qualityAdmissionExclusiveLatest(ctx context.Context, repo any, a *Account) bool {
	if !ExclusiveAccountSelected(a) {
		return true
	}
	source, ok := repo.(ExclusiveAccessRepository)
	if !ok {
		return false
	}
	state, err := source.ExclusiveAccountState(ctx, a.ID)
	return err == nil && state != nil && state.Selected && state.Active && state.Usable && state.OwnerActive && ExclusiveSystemProxyAllowed(a, state) &&
		!state.AdminDisabled && !state.Deleted && state.RevokedAt == nil && state.ExpiresAt != nil && time.Now().Before(*state.ExpiresAt)
}
