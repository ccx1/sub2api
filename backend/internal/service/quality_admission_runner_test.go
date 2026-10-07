//go:build unit

package service

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type admissionRepoStub struct {
	mu          sync.Mutex
	claim       *QualityAdmissionClaim
	completed   []*QualityAdmissionResult
	onReconcile func(context.Context) error
	complete    chan struct{}
	policy      *QualityAdmissionPolicy
}

func (r *admissionRepoStub) GetPolicy(context.Context) (*QualityAdmissionPolicy, error) {
	if r.policy != nil {
		return r.policy, nil
	}
	p := DefaultQualityAdmissionPolicy()
	return &p, nil
}
func (*admissionRepoStub) SavePolicy(_ context.Context, p *QualityAdmissionPolicy) (*QualityAdmissionPolicy, error) {
	return p, nil
}
func (*admissionRepoStub) Snapshot(context.Context, int, int) (*QualityAdmissionSnapshot, error) {
	return &QualityAdmissionSnapshot{}, nil
}
func (r *admissionRepoStub) Reconcile(ctx context.Context) error {
	if r.onReconcile != nil {
		return r.onReconcile(ctx)
	}
	return nil
}
func (r *admissionRepoStub) Claim(context.Context) (*QualityAdmissionClaim, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := r.claim
	r.claim = nil
	return c, nil
}
func (r *admissionRepoStub) Complete(_ context.Context, _ *QualityAdmissionClaim, result *QualityAdmissionResult) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.completed = append(r.completed, result)
	if r.complete != nil {
		close(r.complete)
		r.complete = nil
	}
	return nil
}

type admissionAccountsStub struct{ account *Account }

func (s admissionAccountsStub) GetByID(context.Context, int64) (*Account, error) {
	return s.account, nil
}

type admissionSlotsStub struct {
	released atomic.Int32
	busy     bool
}

func (s *admissionSlotsStub) AcquireAccountSlot(context.Context, int64, int) (*AcquireResult, error) {
	return &AcquireResult{Acquired: !s.busy, ReleaseFunc: func() { s.released.Add(1) }}, nil
}

func admissionRunnerFixture() (*QualityAdmissionService, *QualityAdmissionClaim, *admissionSlotsStub) {
	slots := &admissionSlotsStub{}
	s := &QualityAdmissionService{repo: &admissionRepoStub{}, slots: slots, accounts: admissionAccountsStub{&Account{
		ID: 3, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, Concurrency: 2,
	}}}
	s.runProbe = func(context.Context, int64, string, *PelicanTestConfig) (*ScheduledTestResult, error) {
		return &ScheduledTestResult{Status: "success", ResponseText: "21"}, nil
	}
	s.judgeProbe = func(context.Context, int64, *PelicanTestConfig, string) *QualityJudgment {
		return &QualityJudgment{Verdict: "correct", Reason: "same"}
	}
	return s, &QualityAdmissionClaim{AccountID: 3, Lease: "lease", Policy: admissionTestPolicy()}, slots
}

func TestQualityAdmissionNativeProbeAndIndependentJudge(t *testing.T) {
	s, claim, slots := admissionRunnerFixture()
	s.runProbe = func(ctx context.Context, id int64, model string, cfg *PelicanTestConfig) (*ScheduledTestResult, error) {
		require.True(t, IsNativeQualityProbe(ctx))
		require.Equal(t, int64(3), id)
		require.Equal(t, claim.Policy.ModelID, model)
		require.Equal(t, 1, cfg.ParallelCount)
		_, deadline := ctx.Deadline()
		require.True(t, deadline)
		return &ScheduledTestResult{Status: "success", ResponseText: "21"}, nil
	}
	s.judgeProbe = func(ctx context.Context, id int64, cfg *PelicanTestConfig, answer string) *QualityJudgment {
		require.False(t, IsNativeQualityProbe(ctx))
		require.NotNil(t, ctx.Value(qualityProbeContextKey{}))
		require.Equal(t, int64(3), id, "judge excludes this account")
		return &QualityJudgment{Verdict: "correct", Reason: "same"}
	}
	result := s.executeClaim(WithNativeQualityProbe(context.Background()), claim)
	require.Equal(t, "correct", result.Verdict)
	require.Equal(t, int32(1), slots.released.Load())
}

func TestQualityAdmissionUncertainFailuresReleaseSlots(t *testing.T) {
	for _, kind := range []string{"request", "panic", "judge", "unknown", "capacity", "cancel"} {
		t.Run(kind, func(t *testing.T) {
			s, claim, slots := admissionRunnerFixture()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch kind {
			case "request":
				s.runProbe = func(context.Context, int64, string, *PelicanTestConfig) (*ScheduledTestResult, error) {
					return nil, errors.New("transport")
				}
			case "panic":
				s.runProbe = func(context.Context, int64, string, *PelicanTestConfig) (*ScheduledTestResult, error) {
					panic("private data")
				}
			case "judge":
				s.judgeProbe = func(context.Context, int64, *PelicanTestConfig, string) *QualityJudgment { return nil }
			case "unknown":
				s.judgeProbe = func(context.Context, int64, *PelicanTestConfig, string) *QualityJudgment {
					return &QualityJudgment{Verdict: "unknown"}
				}
			case "capacity":
				slots.busy = true
			case "cancel":
				cancel()
			}
			require.Equal(t, "unknown", s.executeClaim(ctx, claim).Verdict)
			if kind == "capacity" {
				require.Zero(t, slots.released.Load())
			} else {
				require.Equal(t, int32(1), slots.released.Load())
			}
		})
	}
}

func TestQualityAdmissionAccountEligibility(t *testing.T) {
	for name, mutate := range map[string]func(*Account){
		"disabled":  func(a *Account) { a.Schedulable = false },
		"expired":   func(a *Account) { value := time.Now().Add(-time.Second); a.ExpiresAt = &value },
		"shadow":    func(a *Account) { value := int64(9); a.ParentAccountID = &value },
		"platform":  func(a *Account) { a.Platform = PlatformAnthropic },
		"apikey":    func(a *Account) { a.Type = AccountTypeAPIKey },
		"synthetic": func(a *Account) { a.Extra = map[string]any{"synthetic_ui_test": true} },
		"agent identity": func(a *Account) {
			a.Credentials = map[string]any{openAIAuthModeCredentialKey: OpenAIAuthModeAgentIdentity}
		},
		"bps":         func(a *Account) { a.Extra = map[string]any{excelBPSExtraKey: true} },
		"unconsented": func(a *Account) { a.Extra = map[string]any{SharedPoolOwnerKey: 5, SharedPoolEnabledKey: true} },
		"mapped": func(a *Account) {
			a.Credentials = map[string]any{"model_mapping": map[string]any{"gpt-6-astra": "other"}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, claim, _ := admissionRunnerFixture()
			a := s.accounts.(admissionAccountsStub).account
			mutate(a)
			require.False(t, QualityAdmissionAccountEligible(a, claim.Policy))
			s.runProbe = func(context.Context, int64, string, *PelicanTestConfig) (*ScheduledTestResult, error) {
				t.Fatal("ineligible account sent request")
				return nil, nil
			}
			require.Equal(t, "unknown", s.executeClaim(context.Background(), claim).Verdict)
		})
	}
}

func TestQualityAdmissionRefusesPrismAndPreservesSharedConsent(t *testing.T) {
	s, claim, _ := admissionRunnerFixture()
	a := s.accounts.(admissionAccountsStub).account
	a.Extra = map[string]any{PrismBrowserEnabledKey: true}
	claim.Policy.ModelID = "gpt-6.1-sol"
	require.False(t, QualityAdmissionAccountEligible(a, claim.Policy))
	a.Extra = map[string]any{SharedPoolOwnerKey: 9, SharedPoolEnabledKey: true, SharedPoolDispatchConsentKey: true}
	require.True(t, QualityAdmissionAccountEligible(a, claim.Policy))
	a.Extra[SharedPoolAdminDisabledKey] = true
	require.False(t, QualityAdmissionAccountEligible(a, claim.Policy))
}

func TestQualityAdmissionIncorrectJudgmentIsPreserved(t *testing.T) {
	s, claim, _ := admissionRunnerFixture()
	s.judgeProbe = func(context.Context, int64, *PelicanTestConfig, string) *QualityJudgment {
		return &QualityJudgment{Verdict: "incorrect", Reason: "does not match", ModelID: "judge"}
	}
	result := s.executeClaim(context.Background(), claim)
	require.Equal(t, "incorrect", result.Verdict)
	require.Equal(t, "does not match", result.Reason)
	require.Equal(t, "judge", result.Judgment.ModelID)
}

func TestQualityAdmissionUnknownRetainsProbeFailureReason(t *testing.T) {
	for _, message := range []string{"native_quality_model_mismatch", "upstream HTTP 503", "context deadline exceeded"} {
		t.Run(message, func(t *testing.T) {
			s, claim, _ := admissionRunnerFixture()
			s.runProbe = func(context.Context, int64, string, *PelicanTestConfig) (*ScheduledTestResult, error) {
				return &ScheduledTestResult{Status: "failed", ErrorMessage: message}, nil
			}
			result := s.executeClaim(context.Background(), claim)
			require.Equal(t, "unknown", result.Verdict)
			require.Equal(t, message, result.Reason)
		})
	}
}

func TestQualityAdmissionWorkersClaimOnceAndStopCancels(t *testing.T) {
	s, claim, slots := admissionRunnerFixture()
	started := make(chan struct{})
	repo := &admissionRepoStub{claim: claim}
	s.repo, s.tickInterval = repo, time.Hour
	var calls atomic.Int32
	s.runProbe = func(ctx context.Context, _ int64, _ string, _ *PelicanTestConfig) (*ScheduledTestResult, error) {
		if calls.Add(1) == 1 {
			close(started)
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	s.Start()
	s.Start()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("runner did not start")
	}
	stopped := make(chan struct{})
	go func() { s.Stop(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("Stop did not cancel and wait")
	}
	require.Equal(t, int32(1), calls.Load())
	require.Equal(t, int32(1), slots.released.Load())
	require.Len(t, repo.completed, 1)
	require.Equal(t, "unknown", repo.completed[0].Verdict)
	s.Stop()
}
