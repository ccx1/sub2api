package service

import (
	"context"
	"time"
)

// QualityAdmissionPolicy applies to new OpenAI OAuth accounts after ActivatedAt.
// Revision fences in-flight results; Generation changes when the grading criteria change.
type QualityAdmissionPolicy struct {
	Revision          int64               `json:"revision"`
	Generation        int64               `json:"generation"`
	ActivatedAt       *time.Time          `json:"activated_at,omitempty"`
	Enabled           bool                `json:"enabled"`
	TargetGroupID     int64               `json:"target_group_id"`
	MembershipMode    string              `json:"membership_mode"`
	MaxMembers        int                 `json:"max_members"`
	RequiredPasses    int                 `json:"required_passes"`
	MaxAttempts       int                 `json:"max_attempts"`
	IntervalSeconds   int                 `json:"interval_seconds"`
	TimeoutSeconds    int                 `json:"timeout_seconds"`
	StandbyTTLSeconds int                 `json:"standby_ttl_seconds"`
	ModelID           string              `json:"model_id"`
	Prompt            string              `json:"prompt"`
	ExpectedAnswer    string              `json:"expected_answer"`
	ReasoningEffort   string              `json:"reasoning_effort"`
	Judge             *QualityJudgeConfig `json:"judge,omitempty"`
}

type QualityAdmissionCandidate struct {
	AccountID         int64      `json:"account_id"`
	AccountName       string     `json:"account_name"`
	Shared            bool       `json:"shared"`
	Status            string     `json:"status"`
	ConsecutivePasses int        `json:"consecutive_passes"`
	Attempts          int        `json:"attempts"`
	Reason            string     `json:"reason"`
	LastCheckedAt     *time.Time `json:"last_checked_at,omitempty"`
	NextCheckAt       *time.Time `json:"next_check_at,omitempty"`
	QualifiedAt       *time.Time `json:"qualified_at,omitempty"`
	AdmittedAt        *time.Time `json:"admitted_at,omitempty"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

type QualityAdmissionSummary struct {
	Members        int `json:"members"`
	ManagedMembers int `json:"managed_members"`
	Standby        int `json:"standby"`
	Checking       int `json:"checking"`
	Failed         int `json:"failed"`
}

type QualityAdmissionSnapshot struct {
	Policy   QualityAdmissionPolicy      `json:"policy"`
	Summary  QualityAdmissionSummary     `json:"summary"`
	Items    []QualityAdmissionCandidate `json:"items"`
	Total    int                         `json:"total"`
	Page     int                         `json:"page"`
	PageSize int                         `json:"page_size"`
}

type QualityAdmissionClaim struct {
	AccountID int64
	Lease     string
	Policy    QualityAdmissionPolicy
}

type QualityAdmissionResult struct {
	Verdict  string // correct, incorrect, unknown
	Reason   string
	Answer   string
	Judgment *QualityJudgment
}

// Repository methods serialize policy/capacity decisions before locking accounts.
// Complete must fence the lease, current policy revision, account eligibility and
// generation in one transaction; duplicate or stale results cannot advance a streak.
type QualityAdmissionRepository interface {
	GetPolicy(context.Context) (*QualityAdmissionPolicy, error)
	SavePolicy(context.Context, *QualityAdmissionPolicy) (*QualityAdmissionPolicy, error)
	Snapshot(context.Context, int, int) (*QualityAdmissionSnapshot, error)
	Reconcile(context.Context) error
	Claim(context.Context) (*QualityAdmissionClaim, error)
	Complete(context.Context, *QualityAdmissionClaim, *QualityAdmissionResult) error
}

type nativeQualityProbeKey struct{}

// WithNativeQualityProbe keeps admission checks on the tested account's own path.
func WithNativeQualityProbe(ctx context.Context) context.Context {
	return context.WithValue(WithQualityProbe(ctx), nativeQualityProbeKey{}, true)
}

func IsNativeQualityProbe(ctx context.Context) bool {
	return ctx != nil && ctx.Value(nativeQualityProbeKey{}) == true
}
