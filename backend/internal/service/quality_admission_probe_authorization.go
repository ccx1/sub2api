package service

import "context"

type qualityAdmissionClaimAuthorization interface {
	QualityAdmissionClaimAuthorized(context.Context, *QualityAdmissionClaim) (bool, error)
}

type qualityAdmissionProbeLease struct {
	account, rule, generation int64
	lease                     string
}
type qualityAdmissionProbeLeaseKey struct{}

// 内部用途上下文只由持有数据库租约的 worker 签发，不读取请求头或账号 extra。
func authorizeExclusiveQualityProbe(ctx context.Context, repo any, account *Account, claim *QualityAdmissionClaim) (context.Context, bool) {
	if !ExclusiveAccountSelected(account) {
		return WithNativeQualityProbe(ctx), true
	}
	source, ok := repo.(qualityAdmissionClaimAuthorization)
	if !ok || claim == nil {
		return ctx, false
	}
	allowed, err := source.QualityAdmissionClaimAuthorized(ctx, claim)
	if err != nil || !allowed {
		return ctx, false
	}
	lease := qualityAdmissionProbeLease{account: claim.AccountID, rule: claim.Policy.ID, generation: claim.Policy.Generation, lease: claim.Lease}
	return context.WithValue(WithNativeQualityProbe(ctx), qualityAdmissionProbeLeaseKey{}, lease), true
}
