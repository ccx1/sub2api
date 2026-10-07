//go:build unit

package service

import (
	"context"
	"strings"
	"testing"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

type admissionRuleRepoStub struct {
	admissionRepoStub
	rules                      map[int64]QualityAdmissionPolicy
	saved                      *QualityAdmissionPolicy
	deletedID, deletedRevision int64
	saveErr, deleteErr         error
	page, size                 int
}

func (r *admissionRuleRepoStub) ListRules(context.Context) ([]QualityAdmissionPolicy, error) {
	items := []QualityAdmissionPolicy{}
	for _, p := range r.rules {
		items = append(items, p)
	}
	return items, nil
}
func (r *admissionRuleRepoStub) GetRule(_ context.Context, id int64) (*QualityAdmissionPolicy, error) {
	p, found := r.rules[id]
	if !found {
		return nil, nil
	}
	return &p, nil
}
func (r *admissionRuleRepoStub) SaveRule(_ context.Context, p *QualityAdmissionPolicy) (*QualityAdmissionPolicy, error) {
	r.saved = p
	return p, r.saveErr
}
func (r *admissionRuleRepoStub) DeleteRule(_ context.Context, id, revision int64) error {
	r.deletedID, r.deletedRevision = id, revision
	return r.deleteErr
}
func (r *admissionRuleRepoStub) RuleSnapshot(_ context.Context, id int64, page, size int) (*QualityAdmissionSnapshot, error) {
	r.page, r.size = page, size
	p, found := r.rules[id]
	if !found {
		return nil, nil
	}
	return &QualityAdmissionSnapshot{Policy: p, Page: page, PageSize: size}, nil
}

func admissionRuleServiceFixture() (*QualityAdmissionService, *admissionRuleRepoStub) {
	p := admissionTestPolicy()
	p.ID, p.Revision = 1, 4
	repo := &admissionRuleRepoStub{rules: map[int64]QualityAdmissionPolicy{1: p}}
	groups := map[int64]*Group{}
	for _, id := range []int64{6, 7, 8, 9} {
		groups[id] = &Group{ID: id, Platform: PlatformOpenAI, Status: StatusActive, SubscriptionType: SubscriptionTypeStandard}
	}
	return &QualityAdmissionService{repo: repo, groups: admissionGroupsStub{groups}}, repo
}

func TestQualityAdmissionRulesListCreateAndSnapshot(t *testing.T) {
	s, repo := admissionRuleServiceFixture()
	list, err := s.ListRules(context.Background())
	require.NoError(t, err)
	require.Len(t, list.Items, 1)
	require.False(t, list.Defaults.Enabled)
	require.Equal(t, "original", list.Defaults.FailureMode)
	p := DefaultQualityAdmissionPolicy()
	p.Name, p.ReasoningEffort = "", ""
	p.Judge = &QualityJudgeConfig{Prompt: "draft rubric"}
	_, err = s.SaveRule(context.Background(), &p)
	require.NoError(t, err, "incomplete disabled draft is valid")
	require.Zero(t, repo.saved.ID)
	p.Revision = 4
	_, err = s.SaveRule(context.Background(), &p)
	require.Error(t, err, "creation cannot reuse another rule revision")
	snapshot, err := s.GetRule(context.Background(), 1, 3, 15)
	require.NoError(t, err)
	require.Equal(t, int64(1), snapshot.Policy.ID)
	require.Equal(t, 3, repo.page)
	require.Equal(t, 15, repo.size)
	_, err = s.GetRule(context.Background(), 9, 1, 20)
	require.Equal(t, "QUALITY_ADMISSION_NOT_FOUND", infraerrors.Reason(err))
}

func TestQualityAdmissionRulesUpdateMissingRevisionAndDelete(t *testing.T) {
	s, repo := admissionRuleServiceFixture()
	p := repo.rules[1]
	p.ID = 99
	_, err := s.SaveRule(context.Background(), &p)
	require.Equal(t, "QUALITY_ADMISSION_NOT_FOUND", infraerrors.Reason(err))
	p = repo.rules[1]
	repo.saveErr = infraerrors.Conflict("QUALITY_ADMISSION_REVISION", "refresh")
	_, err = s.SaveRule(context.Background(), &p)
	require.Equal(t, "QUALITY_ADMISSION_REVISION", infraerrors.Reason(err))
	repo.deleteErr = infraerrors.Conflict("QUALITY_ADMISSION_RULE_OWNED", "ownership remains")
	err = s.DeleteRule(context.Background(), 1, 4)
	require.Equal(t, "QUALITY_ADMISSION_RULE_OWNED", infraerrors.Reason(err))
	require.Equal(t, int64(1), repo.deletedID)
	require.Equal(t, int64(4), repo.deletedRevision)
	require.Error(t, s.DeleteRule(context.Background(), 0, 4))
}

func TestQualityAdmissionRulesEmergencyPauseAndCompatibility(t *testing.T) {
	s, repo := admissionRuleServiceFixture()
	p := repo.rules[1]
	p.FailureMode, p.FailureGroupID = "group", 9
	repo.rules[1] = p
	p.Enabled = false
	s.groups = admissionGroupsStub{}
	_, err := s.SaveRule(context.Background(), &p)
	require.NoError(t, err, "unchanged deleted source, target, failure and judge cannot prevent pausing")
	p.SourceGroupID = 10
	_, err = s.SaveRule(context.Background(), &p)
	require.Error(t, err, "new source in paused draft is still checked")
	s, repo = admissionRuleServiceFixture()
	p = repo.rules[1]
	p.ID, p.SourceGroupID = 0, 0
	_, err = s.Save(context.Background(), &p)
	require.Error(t, err, "legacy client cannot enable a rule that scans all accounts")
	p.SourceGroupID = 6
	_, err = s.Save(context.Background(), &p)
	require.NoError(t, err)
	require.Equal(t, int64(1), repo.saved.ID)
	snapshot, err := s.Get(context.Background(), 1, 20)
	require.NoError(t, err)
	require.Equal(t, int64(1), snapshot.Policy.ID)
}

func TestQualityAdmissionRoutingNormalizationAndCriteria(t *testing.T) {
	p := admissionTestPolicy()
	p.Name = strings.Repeat("中", 80)
	p.MatchGroupIDs = []int64{7, 9, 7}
	require.NoError(t, normalizeQualityAdmissionPolicy(&p))
	require.Equal(t, []int64{7, 9}, p.MatchGroupIDs)
	p.Name += "中"
	require.Error(t, normalizeQualityAdmissionPolicy(&p))
	p = admissionTestPolicy()
	p.MatchGroupIDs = []int64{0}
	require.Error(t, normalizeQualityAdmissionPolicy(&p))
	p = admissionTestPolicy()
	p.MatchGroupIDs = make([]int64, 51)
	require.Error(t, normalizeQualityAdmissionPolicy(&p))
	old, next := admissionTestPolicy(), admissionTestPolicy()
	next.Name, next.PrecheckEnabled, next.MatchGroupIDs = "changed", true, []int64{4}
	require.False(t, QualityAdmissionCriteriaChanged(old, next))
}

func TestQualityAdmissionRulesValidateRoutingGroupsIndependently(t *testing.T) {
	for _, kind := range []string{"source platform", "source disabled", "target subscription", "failure subscription", "target model"} {
		t.Run(kind, func(t *testing.T) {
			s, repo := admissionRuleServiceFixture()
			p := repo.rules[1]
			p.FailureMode, p.FailureGroupID = "group", 9
			groups := s.groups.(admissionGroupsStub).groups
			switch kind {
			case "source platform":
				groups[6].Platform = PlatformAnthropic
			case "source disabled":
				groups[6].Status = "disabled"
			case "target subscription":
				groups[7].SubscriptionType = SubscriptionTypeSubscription
			case "failure subscription":
				groups[9].SubscriptionType = SubscriptionTypeSubscription
			case "target model":
				groups[7].ModelAllowlist = GroupModelAllowlist{Enabled: true, Models: []string{"different"}}
			}
			_, err := s.SaveRule(context.Background(), &p)
			require.Error(t, err)
			require.Nil(t, repo.saved)
		})
	}
	s, repo := admissionRuleServiceFixture()
	p := repo.rules[1]
	p.FailureMode, p.FailureGroupID = "group", 9
	s.groups.(admissionGroupsStub).groups[9].ModelAllowlist = GroupModelAllowlist{Enabled: true, Models: []string{"fallback-model"}}
	_, err := s.SaveRule(context.Background(), &p)
	require.NoError(t, err, "failure group does not have to provide the model that failed")
}
