package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type pelicanBankFixture struct {
	bank       *PelicanQuestionBank
	err        error
	publishErr error
	writes     int
	due        time.Time
}

func (r *pelicanBankFixture) BankAt(_ context.Context, due time.Time) (*PelicanQuestionBank, error) {
	r.due = due
	if r.bank == nil {
		return nil, r.err
	}
	return clonePelicanQuestionBank(r.bank), r.err
}

func (r *pelicanBankFixture) Publish(_ context.Context, bank *PelicanQuestionBank) error {
	r.writes++
	if r.publishErr != nil {
		return r.publishErr
	}
	r.bank = clonePelicanQuestionBank(bank)
	return nil
}

func TestPelicanQuestionBankBuiltinNoopAndPublish(t *testing.T) {
	repo := &pelicanBankFixture{}
	svc := &AccountTestService{pelicanBank: repo}
	bank, err := svc.PelicanQuestionBank(context.Background(), time.Time{})
	require.NoError(t, err)
	require.Zero(t, bank.Revision)
	require.Len(t, bank.Questions, 4)
	_, err = svc.UpdatePelicanQuestionBank(context.Background(), *bank)
	require.NoError(t, err)
	require.Zero(t, repo.writes)
	input := PelicanQuestionBank{Questions: []PelicanQuestionEntry{{Prompt: "  draw SVG wheels  ", Criteria: []string{" wheel motion ", "wheel motion", ""}}}}
	published, err := svc.UpdatePelicanQuestionBank(context.Background(), input)
	require.NoError(t, err)
	require.EqualValues(t, 1, published.Revision)
	require.NotEmpty(t, published.Questions[0].ID)
	require.Empty(t, input.Questions[0].ID)
	require.Equal(t, "draw SVG wheels", published.Questions[0].Prompt)
	require.Equal(t, []string{"wheel motion"}, published.Questions[0].Criteria)
	published.Questions[0].Criteria[0] = "changed"
	require.Equal(t, "wheel motion", repo.bank.Questions[0].Criteria[0])
}

func TestPelicanQuestionBankValidationAndConflict(t *testing.T) {
	for _, change := range []func(*PelicanQuestionBank){
		func(b *PelicanQuestionBank) { b.Questions = nil },
		func(b *PelicanQuestionBank) { b.Questions = append(b.Questions, b.Questions[0]) },
		func(b *PelicanQuestionBank) { b.Questions[0].ID = "unknown" },
		func(b *PelicanQuestionBank) { b.Questions[0].Prompt = " " },
		func(b *PelicanQuestionBank) { b.Questions[0].Prompt = strings.Repeat("a", 32001) },
		func(b *PelicanQuestionBank) { b.Questions[0].Prompt = "bad\x00prompt" },
		func(b *PelicanQuestionBank) { b.Questions[0].Prompt = CandyPrompt },
		func(b *PelicanQuestionBank) { b.Questions[0].Prompt = b.Questions[1].Prompt },
		func(b *PelicanQuestionBank) { b.Questions[0].Criteria = []string{"line\nline"} },
		func(b *PelicanQuestionBank) { b.Questions[0].Criteria = []string{strings.Repeat("a", 513)} },
		func(b *PelicanQuestionBank) { b.Revision = 99 },
	} {
		repo := &pelicanBankFixture{}
		svc := &AccountTestService{pelicanBank: repo}
		input := builtinPelicanQuestionBank()
		change(input)
		_, err := svc.UpdatePelicanQuestionBank(context.Background(), *input)
		require.Error(t, err)
		require.Zero(t, repo.writes)
	}
	repo := &pelicanBankFixture{publishErr: ErrPelicanBankConflict}
	svc := &AccountTestService{pelicanBank: repo}
	_, err := svc.UpdatePelicanQuestionBank(context.Background(), PelicanQuestionBank{Questions: []PelicanQuestionEntry{{Prompt: "new drawing"}}})
	require.ErrorIs(t, err, ErrPelicanBankConflict)
	require.Nil(t, repo.bank)
}

func TestPelicanQuestionBankManualIdentityAndStaleRevision(t *testing.T) {
	repo := &pelicanBankFixture{}
	svc := &AccountTestService{pelicanBank: repo}
	issued, err := svc.NewPelicanQuestion(context.Background())
	require.NoError(t, err)
	require.Contains(t, issued.ActualPrompt, PelicanDeliveryContract)
	question := *issued.PelicanQuestion
	question.Prompt, question.Criteria = "untrusted prompt", []string{"untrusted rubric"}
	resolved, err := svc.ResolveManualPelicanQuestion(context.Background(), &question)
	require.NoError(t, err)
	require.Equal(t, issued.Prompt, resolved.Prompt)
	require.NotEqual(t, question.Criteria, resolved.PelicanQuestion.Criteria)
	repo.bank = &PelicanQuestionBank{Revision: 1, Questions: []PelicanQuestionEntry{{ID: "admin-id", Prompt: "admin drawing"}}}
	_, err = svc.ResolveManualPelicanQuestion(context.Background(), &question)
	require.Error(t, err)
	for _, invalid := range []*PelicanQuestion{nil, {RoundID: "scheduled:2026"}, {RoundID: "manual:" + strings.Repeat("x", 32)}} {
		_, err := svc.ResolveManualPelicanQuestion(context.Background(), invalid)
		require.Error(t, err)
	}
}

func TestPelicanQuestionBankScheduleFreezesOriginalDueBeforeClaim(t *testing.T) {
	due := time.Now().Add(-time.Hour).UTC().Truncate(time.Microsecond)
	repo := &pelicanBankFixture{bank: &PelicanQuestionBank{Revision: 3, Questions: []PelicanQuestionEntry{{ID: "q", Prompt: "same drawing", Criteria: []string{"two wheels"}}}}}
	plans, results := &pelicanPlanRepo{}, &pelicanResults{}
	runner := &ScheduledTestRunnerService{planRepo: plans, scheduledSvc: NewScheduledTestService(plans, results), accountTestSvc: &AccountTestService{pelicanBank: repo}}
	var mu sync.Mutex
	var issued []*PelicanTestConfig
	runner.runPelican = func(_ context.Context, _ int64, _ string, cfg *PelicanTestConfig) (*ScheduledTestResult, error) {
		mu.Lock()
		defer mu.Unlock()
		issued = append(issued, cfg)
		return &ScheduledTestResult{Status: "success", ResponseText: "<html></html>"}, nil
	}
	plan := pelicanPlan()
	plan.NextRunAt = &due
	plan.PelicanConfig.PromptMode = PelicanPromptModeRandom
	runner.runOnePlan(context.Background(), plan)
	require.Equal(t, due, repo.due)
	require.Len(t, issued, 2)
	for _, cfg := range issued {
		require.Equal(t, "same drawing", cfg.Prompt)
		require.Equal(t, "scheduled:"+due.Format(time.RFC3339Nano), cfg.PelicanQuestion.RoundID)
		require.Equal(t, "svg-motion-admin-v3", cfg.PelicanQuestion.Version)
	}
	require.Equal(t, issued[0].PelicanQuestion, results.results[0].PelicanConfig.PelicanQuestion)
}

func TestPelicanQuestionBankFailureDoesNotClaimOrChangeLegacyPlans(t *testing.T) {
	plans := &pelicanPlanRepo{}
	runner := &ScheduledTestRunnerService{planRepo: plans, accountTestSvc: &AccountTestService{pelicanBank: &pelicanBankFixture{err: errors.New("offline")}}}
	plan := pelicanPlan()
	plan.PelicanConfig.PromptMode = PelicanPromptModeRandom
	runner.runOnePlan(context.Background(), plan)
	require.False(t, plans.claimed)
	legacy := pelicanPlan()
	_, err := nextPlanRun(legacy, time.Now())
	require.NoError(t, err)
	require.Equal(t, "draw a pelican", legacy.PelicanConfig.Prompt)
	for _, kind := range []string{"candy", QualityRandomQuestionKind} {
		cfg := &PelicanTestConfig{PromptMode: PelicanPromptModeRandom, QuestionKind: kind}
		require.Error(t, validatePelicanPromptMode(cfg))
	}
	cfg := &PelicanTestConfig{PromptMode: PelicanPromptModeRandom, Quality: &QualityPolicy{}}
	require.Error(t, validatePelicanPromptMode(cfg))
}
