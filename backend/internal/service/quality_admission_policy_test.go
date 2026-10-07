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
	p.Enabled, p.TargetGroupID, p.ModelID = true, 7, "gpt-6-astra"
	p.Judge = &QualityJudgeConfig{GroupID: 8, ModelID: "gpt-6-sol", Prompt: "compare answers"}
	return p
}

func TestQualityAdmissionPolicyLimitsAndDisabledDraft(t *testing.T) {
	p := DefaultQualityAdmissionPolicy()
	require.NoError(t, normalizeQualityAdmissionPolicy(&p))
	for name, mutate := range map[string]func(*QualityAdmissionPolicy){
		"capacity":      func(p *QualityAdmissionPolicy) { p.MaxMembers = 65 },
		"passes":        func(p *QualityAdmissionPolicy) { p.RequiredPasses = 101 },
		"attempts":      func(p *QualityAdmissionPolicy) { p.MaxAttempts = 14 },
		"attempt limit": func(p *QualityAdmissionPolicy) { p.MaxAttempts = 1001 },
		"interval":      func(p *QualityAdmissionPolicy) { p.IntervalSeconds = 4 },
		"timeout":       func(p *QualityAdmissionPolicy) { p.TimeoutSeconds = 301 },
		"ttl":           func(p *QualityAdmissionPolicy) { p.StandbyTTLSeconds = 59 },
		"mode":          func(p *QualityAdmissionPolicy) { p.MembershipMode = "overwrite" },
		"judge":         func(p *QualityAdmissionPolicy) { p.Judge = nil },
		"model":         func(p *QualityAdmissionPolicy) { p.ModelID = "" },
		"target":        func(p *QualityAdmissionPolicy) { p.TargetGroupID = 0 },
		"effort":        func(p *QualityAdmissionPolicy) { p.ReasoningEffort = "unsupported" },
	} {
		t.Run(name, func(t *testing.T) {
			p := admissionTestPolicy()
			mutate(&p)
			require.Error(t, normalizeQualityAdmissionPolicy(&p))
		})
	}
}

func TestQualityAdmissionCriteriaOnlyInvalidateRelevantChanges(t *testing.T) {
	p, next := admissionTestPolicy(), admissionTestPolicy()
	next.MaxMembers, next.IntervalSeconds, next.TimeoutSeconds, next.MaxAttempts = 9, 40, 60, 70
	require.False(t, QualityAdmissionCriteriaChanged(p, next))
	for name, mutate := range map[string]func(*QualityAdmissionPolicy){
		"passes": func(p *QualityAdmissionPolicy) { p.RequiredPasses++ },
		"target": func(p *QualityAdmissionPolicy) { p.TargetGroupID++ },
		"model":  func(p *QualityAdmissionPolicy) { p.ModelID = "other" },
		"mode":   func(p *QualityAdmissionPolicy) { p.MembershipMode = "replace" },
		"prompt": func(p *QualityAdmissionPolicy) { p.Prompt = "other" },
		"answer": func(p *QualityAdmissionPolicy) { p.ExpectedAnswer = "other" },
		"effort": func(p *QualityAdmissionPolicy) { p.ReasoningEffort = "high" },
		"judge":  func(p *QualityAdmissionPolicy) { p.Judge.ModelID = "other" },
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
