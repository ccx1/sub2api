package service

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

type qualityClaimAuthorizerStub struct {
	allowed bool
	err     error
}

func (s qualityClaimAuthorizerStub) QualityAdmissionClaimAuthorized(context.Context, *QualityAdmissionClaim) (bool, error) {
	return s.allowed, s.err
}

func TestQualityAdmissionExclusiveProbeContextRequiresLiveWorkerLease(t *testing.T) {
	a := exclusiveQualityAccount()
	claim := &QualityAdmissionClaim{AccountID: a.ID, Lease: "server-lease", Policy: QualityAdmissionPolicy{ID: 3, Generation: 5}}
	ctx, allowed := authorizeExclusiveQualityProbe(t.Context(), qualityClaimAuthorizerStub{allowed: true}, a, claim)
	require.True(t, allowed)
	require.True(t, IsNativeQualityProbe(ctx))
	require.Equal(t, qualityAdmissionProbeLease{account: a.ID, rule: 3, generation: 5, lease: "server-lease"}, ctx.Value(qualityAdmissionProbeLeaseKey{}))
	for _, repo := range []any{nil, qualityClaimAuthorizerStub{}, qualityClaimAuthorizerStub{allowed: true, err: errors.New("database unavailable")}} {
		_, allowed = authorizeExclusiveQualityProbe(WithNativeQualityProbe(t.Context()), repo, a, claim)
		require.False(t, allowed, "已有原生标记不能代替当前数据库租约")
	}
}
