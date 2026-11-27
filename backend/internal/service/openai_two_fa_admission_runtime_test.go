package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestTwoFAAdmissionCountsOnlyCompleteExactAnswers(t *testing.T) {
	for _, tc := range []struct{ answer, status, message, want string }{
		{"21", "success", "", "passed"}, {"29", "success", "", "answer_29"},
		{" 29\n", "success", "", "answer_29"}, {"129", "success", "", "inconclusive"},
		{"21 or 29", "success", "", "inconclusive"}, {"29", "failed", "incomplete", "inconclusive"},
		{"21", "failed", "incomplete", "inconclusive"}, {"", "failed", "timeout", "inconclusive"},
	} {
		t.Run(tc.answer+tc.message, func(t *testing.T) {
			p := DefaultOpenAITwoFAAdmissionConfig()
			p.Enabled, p.IsolationGroupID = true, 44
			plan := &ScheduledTestPlan{ModelID: p.ModelID, PelicanConfig: &PelicanTestConfig{QuestionKind: "candy", Prompt: CandyPrompt, ParallelCount: 1, ReasoningEffort: "low", Quality: &QualityPolicy{Action: QualityActionOpenAITwoFAAdmission, Admission: &p}}}
			runner := &ScheduledTestRunnerService{runPelican: func(context.Context, int64, string, *PelicanTestConfig) (*ScheduledTestResult, error) {
				return &ScheduledTestResult{Status: tc.status, ResponseText: tc.answer, ErrorMessage: tc.message, StartedAt: time.Now(), PelicanConfig: plan.PelicanConfig}, nil
			}, judgeQuality: func(context.Context, int64, *PelicanTestConfig, string) *QualityJudgment {
				t.Fatal("must not call external judge")
				return nil
			}}
			result := runner.runPelicanSample(t.Context(), plan)
			require.Equal(t, tc.want, qualityRoundOutcome([]*ScheduledTestResult{result}))
		})
	}
}
