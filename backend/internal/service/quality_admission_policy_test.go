//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func admissionTestPolicy() QualityAdmissionPolicy {
	p := DefaultQualityAdmissionPolicy()
	p.Enabled, p.SourceGroupID, p.TargetGroupID, p.ModelID = true, 6, 7, "gpt-6-astra"
	p.Judge = &QualityJudgeConfig{GroupID: 8, ModelID: "gpt-6-sol", Prompt: "compare answers"}
	return p
}

func TestQualityAdmissionPolicyLimitsAndDisabledDraft(t *testing.T) {
	p := DefaultQualityAdmissionPolicy()
	require.NoError(t, normalizeQualityAdmissionPolicy(&p))
	for name, mutate := range map[string]func(*QualityAdmissionPolicy){
		"capacity":                func(p *QualityAdmissionPolicy) { p.MaxMembers = 65 },
		"passes":                  func(p *QualityAdmissionPolicy) { p.RequiredPasses = 101 },
		"attempts":                func(p *QualityAdmissionPolicy) { p.MaxAttempts = 14 },
		"attempt limit":           func(p *QualityAdmissionPolicy) { p.MaxAttempts = 1001 },
		"interval":                func(p *QualityAdmissionPolicy) { p.IntervalSeconds = 4 },
		"timeout":                 func(p *QualityAdmissionPolicy) { p.TimeoutSeconds = 301 },
		"ttl":                     func(p *QualityAdmissionPolicy) { p.StandbyTTLSeconds = 59 },
		"mode":                    func(p *QualityAdmissionPolicy) { p.MembershipMode = "overwrite" },
		"judge":                   func(p *QualityAdmissionPolicy) { p.Judge = nil },
		"model":                   func(p *QualityAdmissionPolicy) { p.ModelID = "" },
		"target":                  func(p *QualityAdmissionPolicy) { p.TargetGroupID = 0 },
		"source":                  func(p *QualityAdmissionPolicy) { p.SourceGroupID = 0 },
		"source target collision": func(p *QualityAdmissionPolicy) { p.SourceGroupID = p.TargetGroupID },
		"failure group missing":   func(p *QualityAdmissionPolicy) { p.FailureMode = "group" },
		"failure collision":       func(p *QualityAdmissionPolicy) { p.FailureMode = "group"; p.FailureGroupID = p.SourceGroupID },
		"effort":                  func(p *QualityAdmissionPolicy) { p.ReasoningEffort = "unsupported" },
	} {
		t.Run(name, func(t *testing.T) {
			p := admissionTestPolicy()
			mutate(&p)
			require.Error(t, normalizeQualityAdmissionPolicy(&p))
		})
	}
}

func TestQualityAdmissionContinuousDefaultsAndLimits(t *testing.T) {
	p := DefaultQualityAdmissionPolicy()
	require.Equal(t, 3600, p.ContinuousCheckIntervalSeconds)
	require.Zero(t, p.ContinuousMaxAttempts)
	p.ContinuousCheckEnabled = true
	p.ContinuousCheckIntervalSeconds = 59
	require.Error(t, normalizeQualityAdmissionPolicy(&p))
	p.ContinuousCheckIntervalSeconds = 60
	p.ContinuousMaxAttempts = -1
	require.Error(t, normalizeQualityAdmissionPolicy(&p))
}

func TestQualityAdmissionCriteriaOnlyInvalidateRelevantChanges(t *testing.T) {
	p, next := admissionTestPolicy(), admissionTestPolicy()
	next.MaxMembers, next.IntervalSeconds, next.TimeoutSeconds, next.MaxAttempts = 9, 40, 60, 70
	require.False(t, QualityAdmissionCriteriaChanged(p, next))
	for name, mutate := range map[string]func(*QualityAdmissionPolicy){
		"passes":  func(p *QualityAdmissionPolicy) { p.RequiredPasses++ },
		"target":  func(p *QualityAdmissionPolicy) { p.TargetGroupID++ },
		"source":  func(p *QualityAdmissionPolicy) { p.SourceGroupID++ },
		"failure": func(p *QualityAdmissionPolicy) { p.FailureMode = "group"; p.FailureGroupID = 9 },
		"model":   func(p *QualityAdmissionPolicy) { p.ModelID = "other" },
		"mode":    func(p *QualityAdmissionPolicy) { p.MembershipMode = "replace" },
		"prompt":  func(p *QualityAdmissionPolicy) { p.Prompt = "other" },
		"answer":  func(p *QualityAdmissionPolicy) { p.ExpectedAnswer = "other" },
		"effort":  func(p *QualityAdmissionPolicy) { p.ReasoningEffort = "high" },
		"judge":   func(p *QualityAdmissionPolicy) { p.Judge.ModelID = "other" },
	} {
		t.Run(name, func(t *testing.T) {
			next := admissionTestPolicy()
			mutate(&next)
			require.True(t, QualityAdmissionCriteriaChanged(p, next))
		})
	}
}

type admissionGroupsStub struct{ groups map[int64]*Group }

func (s admissionGroupsStub) GetByID(_ context.Context, id int64) (*Group, error) {
	return s.groups[id], nil
}

func TestQualityAdmissionSaveFencesServerFieldsAndRejectsGroups(t *testing.T) {
	repo := &admissionRepoStub{}
	s := &QualityAdmissionService{repo: repo, groups: admissionGroupsStub{groups: map[int64]*Group{
		6: {ID: 6, Platform: PlatformOpenAI, Status: StatusActive, SubscriptionType: SubscriptionTypeStandard},
		7: {ID: 7, Platform: PlatformOpenAI, Status: StatusActive, SubscriptionType: SubscriptionTypeStandard},
		8: {ID: 8, Platform: PlatformAnthropic, Status: StatusActive, SubscriptionType: SubscriptionTypeStandard},
	}}}
	p := admissionTestPolicy()
	now := time.Now()
	p.Revision, p.Generation, p.ActivatedAt = 3, 999, &now
	saved, err := s.Save(context.Background(), &p)
	require.NoError(t, err)
	require.Equal(t, int64(3), saved.Revision)
	require.Zero(t, saved.Generation)
	require.Nil(t, saved.ActivatedAt)
	require.Equal(t, int64(999), p.Generation)
	s.groups = admissionGroupsStub{groups: map[int64]*Group{7: {ID: 7, Platform: PlatformOpenAI, Status: StatusActive, SubscriptionType: SubscriptionTypeSubscription}}}
	_, err = s.Save(context.Background(), &p)
	require.Error(t, err)
	p.Enabled = false
	_, err = s.Save(context.Background(), &p)
	require.Error(t, err, "a new target must still be validated in a disabled draft")
	repo.policy = &p
	s.groups = admissionGroupsStub{}
	_, err = s.Save(context.Background(), &p)
	require.NoError(t, err, "deleting a configured target or judge group must not prevent emergency pause")
}

func TestQualityAdmissionNativeSupportRejectsPermanentIncompatibility(t *testing.T) {
	for name, mutate := range map[string]func(*Account){
		"api key":        func(a *Account) { a.Type = AccountTypeAPIKey },
		"other provider": func(a *Account) { a.Platform = PlatformAnthropic },
		"shadow":         func(a *Account) { a.ParentAccountID = new(int64(9)) },
		"synthetic":      func(a *Account) { a.Extra = map[string]any{"synthetic_ui_test": true} },
		"agent identity": func(a *Account) {
			a.Credentials = map[string]any{openAIAuthModeCredentialKey: OpenAIAuthModeAgentIdentity}
		},
		"personal access token": func(a *Account) {
			a.Credentials = map[string]any{openAIAuthModeCredentialKey: OpenAIAuthModePersonalAccessToken}
		},
		"prism":             func(a *Account) { a.Extra = map[string]any{PrismBrowserEnabledKey: true} },
		"bps":               func(a *Account) { a.Extra = map[string]any{excelBPSExtraKey: true} },
		"unsupported model": func(a *Account) { a.Credentials = map[string]any{"model_mapping": map[string]any{"other": "other"}} },
		"mapped model": func(a *Account) {
			a.Credentials = map[string]any{"model_mapping": map[string]any{"gpt-6.1-sol": "other"}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			a := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true}
			mutate(a)
			require.False(t, QualityAdmissionSupportsNativeProbe(a, "gpt-6.1-sol"), "cannot be moved to pending for a probe it can never run")
			require.NotEmpty(t, qualityAdmissionAccountReason(a, QualityAdmissionPolicy{ModelID: "gpt-6.1-sol"}))
		})
	}
	require.False(t, QualityAdmissionSupportsNativeProbe(nil, "gpt-6.1-sol"))
	require.False(t, QualityAdmissionSupportsNativeProbe(&Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth}, ""))
}

func TestQualityAdmissionNativeSupportKeepsTemporaryAvailabilitySeparate(t *testing.T) {
	for name, mutate := range map[string]func(*Account){
		"paused":             func(a *Account) { a.Schedulable = false },
		"inactive":           func(a *Account) { a.Status = "disabled" },
		"rate limited":       func(a *Account) { until := time.Now().Add(time.Hour); a.RateLimitResetAt = &until },
		"overloaded":         func(a *Account) { until := time.Now().Add(time.Hour); a.OverloadUntil = &until },
		"temporary cooldown": func(a *Account) { until := time.Now().Add(time.Hour); a.TempUnschedulableUntil = &until },
		"expired":            func(a *Account) { until := time.Now().Add(-time.Hour); a.ExpiresAt = &until },
		"sharing paused":     func(a *Account) { a.Extra = map[string]any{SharedPoolOwnerKey: 1, SharedPoolEnabledKey: false} },
		"sharing unconsented": func(a *Account) {
			a.Extra = map[string]any{SharedPoolOwnerKey: 1, SharedPoolEnabledKey: true, SharedPoolDispatchConsentKey: false}
		},
	} {
		t.Run(name, func(t *testing.T) {
			a := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true}
			mutate(a)
			require.True(t, QualityAdmissionSupportsNativeProbe(a, "gpt-6-astra"))
			require.False(t, QualityAdmissionAccountEligible(a, QualityAdmissionPolicy{ModelID: "gpt-6-astra"}), "runtime availability still prevents requests")
		})
	}
	a := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Extra: map[string]any{
		PrismBrowserEnabledKey: true, excelBPSExtraKey: true, "openai_excel_bps_models": []string{"gpt-5.6-sol"},
	}}
	require.True(t, QualityAdmissionSupportsNativeProbe(a, "gpt-6-astra"), "other model channel toggles cannot reject a native model")
}
