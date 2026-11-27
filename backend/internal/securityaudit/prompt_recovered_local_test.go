package securityaudit

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type privatePromptScanner struct {
	canary  string
	entered chan struct{}
	release <-chan struct{}
}

func (s *privatePromptScanner) Scan(ctx context.Context, endpoint ActiveEndpoint, text string, _ []string) (*NormalizedResult, error) {
	if !strings.Contains(text, s.canary) {
		return nil, &GuardError{Code: ErrorCodeInvalidResponse}
	}
	if s.entered != nil {
		close(s.entered)
	}
	if s.release != nil {
		select {
		case <-s.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return &NormalizedResult{Decision: EventCritical, RiskLevel: RiskCritical, Action: ActionBlock, Safety: "Unsafe", Categories: []string{"pii"}, ScannerScores: map[string]float64{"pii": 1}, ScannerEvidence: map[string]string{"pii": s.canary}, GuardEndpointID: endpoint.ID}, nil
}

func TestRecoveredPromptStillAuditsFullTextButRetainsOnlyMetadata(t *testing.T) {
	const canary = "private recovered paragraph 734829"
	req := Request{RequestID: "private-test", Protocol: "openai_responses", Body: []byte(`{"input":"` + canary + `"}`), NoBodyRetention: true}
	snapshot, err := ExtractPromptSnapshot(req)
	require.NoError(t, err)
	require.Contains(t, snapshot.ScanText, canary)
	repo := &fakeJobRepository{}
	evaluator := NewGuardEvaluator(&privatePromptScanner{canary: canary}, repo, NewAtomicMetrics())
	decision, err := evaluator.Evaluate(context.Background(), guardConfig(ActiveEndpoint{ID: "fixture", Enabled: true, TimeoutMS: 1000, InputLimit: 1000}), snapshot)
	require.NoError(t, err)
	require.False(t, decision.AllowNextStage)
	require.Equal(t, 1, repo.recordBlockingCalls)
	require.NotContains(t, repo.recordBlockingSnapshot.FullPrompt, canary)
	require.NotContains(t, repo.recordBlockingSnapshot.RedactedPreview, canary)
	require.Empty(t, repo.recordBlockingSnapshot.ScanText)
	require.Empty(t, repo.recordBlockingResult.ScannerEvidence)
	require.NotEmpty(t, decision.Result.ScannerEvidence, "in-memory result remains available for the decision")
}

func TestRecoveredPromptCannotEnterDurableEnqueuer(t *testing.T) {
	queue := &fakeJobRepository{}
	payload := &fakePayloadStore{}
	cfg := guardConfig(ActiveEndpoint{ID: "fixture", Enabled: true, TimeoutMS: 1000, InputLimit: 1000})
	cfg.BlockingEnabled = false
	enqueue := NewEnqueuer(&fakeConfigStore{cfg: cfg, active: true}, queue, payload)
	err := enqueue.Enqueue(context.Background(), Request{NoBodyRetention: true, Body: []byte(`{"input":"private text"}`)})
	require.Error(t, err)
	require.Nil(t, queue.createJob)
	require.Empty(t, payload.values)
}
