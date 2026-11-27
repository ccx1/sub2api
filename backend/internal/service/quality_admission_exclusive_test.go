package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func exclusiveQualityAccount() *Account {
	return &Account{ID: 7, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true,
		Credentials: map[string]any{"access_token": "fixture", "plan_type": "pro"}, Extra: map[string]any{
			SharedPoolOwnerKey: int64(8), SharedPoolEnabledKey: false, SharedPoolDispatchConsentKey: false,
			ExclusiveModeKey: true, ExclusiveActiveKey: true, ExclusiveGroupIDKey: int64(9),
			ExclusiveExpiresAtKey: time.Now().Add(time.Hour).Format(time.RFC3339)}}
}

func TestQualityAdmissionExclusiveNeedsGrantNotPublicConsent(t *testing.T) {
	policy := QualityAdmissionPolicy{ModelID: "gpt-6.2-sol"}
	a := exclusiveQualityAccount()
	require.True(t, QualityAdmissionAccountEligible(a, policy))
	for _, status := range []string{"failed", "pending", "unconfigured"} {
		a.Extra["exclusive_quality_status"] = status
		require.True(t, QualityAdmissionAccountEligible(a, policy), "质检结果不能阻断后续本号检测")
	}
	for _, key := range []string{ExclusiveActiveKey, SharedPoolAdminDisabledKey} {
		copy := exclusiveQualityAccount()
		copy.Extra[key] = key == SharedPoolAdminDisabledKey
		require.False(t, QualityAdmissionAccountEligible(copy, policy))
	}
	a.Extra[ExclusiveExpiresAtKey] = time.Now().Add(-time.Second).Format(time.RFC3339)
	require.False(t, QualityAdmissionAccountEligible(a, policy))
}

type exclusiveDonorStateStub struct {
	state *ExclusiveAccountState
	err   error
}

func (s exclusiveDonorStateStub) ExclusiveAccountState(context.Context, int64) (*ExclusiveAccountState, error) {
	return s.state, s.err
}

func TestExclusiveAstraDonorRequiresCurrentAdmission(t *testing.T) {
	now, later := time.Now(), time.Now().Add(time.Hour)
	base := ExclusiveAccountState{Selected: true, Active: true, Usable: true, WithProxy: true, OwnerUserID: 8, OwnerActive: true, ExpiresAt: &later,
		QualityStatus: "admitted", QualityQualified: true, QualityGroupMember: true, QualityGroupID: 2}
	require.True(t, ExclusiveAstraDonorEligible(&base, now))
	for _, change := range []struct {
		name  string
		apply func(*ExclusiveAccountState)
	}{
		{"revoked", func(s *ExclusiveAccountState) { s.RevokedAt = &now }},
		{"expired", func(s *ExclusiveAccountState) { s.ExpiresAt = &now }},
		{"owner disabled", func(s *ExclusiveAccountState) { s.OwnerActive = false }},
		{"admin disabled", func(s *ExclusiveAccountState) { s.AdminDisabled = true }},
		{"private group disabled", func(s *ExclusiveAccountState) { s.Usable = false }},
		{"quality failed", func(s *ExclusiveAccountState) { s.QualityStatus = "failed" }},
		{"standby", func(s *ExclusiveAccountState) { s.QualityStatus = "standby" }},
		{"removed", func(s *ExclusiveAccountState) { s.QualityGroupMember = false }},
		{"generation changed", func(s *ExclusiveAccountState) { s.QualityQualified = false }},
	} {
		t.Run(change.name, func(t *testing.T) {
			copy := base
			change.apply(&copy)
			require.False(t, ExclusiveAstraDonorEligible(&copy, now))
		})
	}
	a := exclusiveQualityAccount()
	require.NoError(t, ValidateExclusiveAstraDonor(t.Context(), exclusiveDonorStateStub{state: &base}, a))
	require.ErrorIs(t, ValidateExclusiveAstraDonor(t.Context(), exclusiveDonorStateStub{err: errors.New("db unavailable")}, a), ErrAstraDonorUnavailable)
	require.ErrorIs(t, ValidateExclusiveAstraDonor(t.Context(), nil, a), ErrAstraDonorUnavailable)
	require.NoError(t, ValidateExclusiveAstraDonor(t.Context(), nil, &Account{}), "普通来源保持现有行为")
}

func TestExclusiveSystemProbeRequiresPurchasedOrFixedProxy(t *testing.T) {
	a := exclusiveQualityAccount()
	state := &ExclusiveAccountState{WithProxy: false}
	require.False(t, ExclusiveSystemProxyAllowed(a, state))
	id := int64(3)
	a.ProxyID = &id
	require.True(t, ExclusiveSystemProxyAllowed(a, state))
	a.Extra[ProxyModeExtraKey] = ProxyModeRandom
	require.False(t, ExclusiveSystemProxyAllowed(a, state))
	state.WithProxy = true
	require.True(t, ExclusiveSystemProxyAllowed(a, state))
}
