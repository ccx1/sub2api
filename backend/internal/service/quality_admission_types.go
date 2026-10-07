package service

import (
	"context"
	"time"
)

// QualityAdmissionPolicy selects OAuth accounts from an explicit pending group.
// Revision fences in-flight results; Generation changes when the grading criteria change.
type QualityAdmissionPolicy struct {
	ID                             int64               `json:"id"`
	Name                           string              `json:"name"`
	SourceGroupID                  int64               `json:"source_group_id"`
	FailureGroupID                 int64               `json:"failure_group_id"`
	FailureMode                    string              `json:"failure_mode"`
	PrecheckEnabled                bool                `json:"precheck_enabled"`
	MatchGroupIDs                  []int64             `json:"match_group_ids"`
	Revision                       int64               `json:"revision"`
	Generation                     int64               `json:"generation"`
	ActivatedAt                    *time.Time          `json:"activated_at,omitempty"`
	Enabled                        bool                `json:"enabled"`
	TargetGroupID                  int64               `json:"target_group_id"`
	MembershipMode                 string              `json:"membership_mode"`
	MaxMembers                     int                 `json:"max_members"`
	RequiredPasses                 int                 `json:"required_passes"`
	MaxAttempts                    int                 `json:"max_attempts"`
	IntervalSeconds                int                 `json:"interval_seconds"`
	TimeoutSeconds                 int                 `json:"timeout_seconds"`
	StandbyTTLSeconds              int                 `json:"standby_ttl_seconds"`
	ContinuousCheckEnabled         bool                `json:"continuous_check_enabled"`
	ContinuousCheckIntervalSeconds int                 `json:"continuous_check_interval_seconds"`
	ContinuousMaxAttempts          int                 `json:"continuous_max_attempts"`
	ModelID                        string              `json:"model_id"`
	Prompt                         string              `json:"prompt"`
	ExpectedAnswer                 string              `json:"expected_answer"`
	ReasoningEffort                string              `json:"reasoning_effort"`
	Judge                          *QualityJudgeConfig `json:"judge,omitempty"`
}

type QualityAdmissionCandidate struct {
	RuleID             int64      `json:"rule_id"`
	AccountID          int64      `json:"account_id"`
	AccountName        string     `json:"account_name"`
	Shared             bool       `json:"shared"`
	Status             string     `json:"status"`
	ConsecutivePasses  int        `json:"consecutive_passes"`
	Attempts           int        `json:"attempts"`
	Reason             string     `json:"reason"`
	LastCheckedAt      *time.Time `json:"last_checked_at,omitempty"`
	NextCheckAt        *time.Time `json:"next_check_at,omitempty"`
	QualifiedAt        *time.Time `json:"qualified_at,omitempty"`
	AdmittedAt         *time.Time `json:"admitted_at,omitempty"`
	ContinuousChecking bool       `json:"continuous_checking"`
	ContinuousAttempts int        `json:"continuous_attempts"`
	UpdatedAt          time.Time  `json:"updated_at"`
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

// 保留旧单策略接口供旧客户端读取；新界面按规则 ID 管理分流策略。
type QualityAdmissionRuleRepository interface {
	ListRules(context.Context) ([]QualityAdmissionPolicy, error)
	GetRule(context.Context, int64) (*QualityAdmissionPolicy, error)
	SaveRule(context.Context, *QualityAdmissionPolicy) (*QualityAdmissionPolicy, error)
	DeleteRule(context.Context, int64, int64) error
	RuleSnapshot(context.Context, int64, int, int) (*QualityAdmissionSnapshot, error)
}

type QualityAdmissionRules struct {
	Items    []QualityAdmissionPolicy `json:"items"`
	Defaults QualityAdmissionPolicy   `json:"defaults"`
}

const QualityAdmissionPrecheckExtraKey = "quality_admission_precheck"

// OriginalGroupIDs is computed by the existing import/shared-pool policy before
// routing the account to a pending group. It never comes from the user's upload.
type QualityAdmissionPrecheck struct {
	RuleID           int64   `json:"rule_id"`
	Generation       int64   `json:"generation"`
	OriginalGroupIDs []int64 `json:"original_group_ids"`
}

type QualityAdmissionPreparer interface {
	PrepareQualityAdmission(context.Context, *Account) error
}

type nativeQualityProbeKey struct{}

// WithNativeQualityProbe keeps admission checks on the tested account's own path.
func WithNativeQualityProbe(ctx context.Context) context.Context {
	return context.WithValue(WithQualityProbe(ctx), nativeQualityProbeKey{}, true)
}

func IsNativeQualityProbe(ctx context.Context) bool {
	return ctx != nil && ctx.Value(nativeQualityProbeKey{}) == true
}
