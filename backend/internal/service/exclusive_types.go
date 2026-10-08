package service

import (
	"context"
	"time"
)

const (
	RedeemTypeExclusiveAccount = "exclusive_account"
	ExclusiveModeKey           = "exclusive_mode"
	ExclusiveActiveKey         = "exclusive_active"
	ExclusiveExpiresAtKey      = "exclusive_expires_at"
	ExclusiveGroupIDKey        = "exclusive_group_id"
	ExclusiveWithProxyKey      = "exclusive_with_proxy"
)

type ExclusiveHostingSettings struct {
	Enabled        bool                        `json:"enabled"`
	QualityRuleIDs map[string]map[string]int64 `json:"quality_rule_ids"`
}

type ExclusiveGenerateInput struct {
	Count          int        `json:"count"`
	Platform       string     `json:"platform"`
	Tiers          []string   `json:"tiers"`
	MaxActivations int        `json:"max_activations"`
	ValidityDays   int        `json:"validity_days"`
	WithProxy      bool       `json:"with_proxy"`
	ExpiresAt      *time.Time `json:"expires_at"`
	Notes          string     `json:"notes"`
}

type ExclusiveCode struct {
	ID                   int64      `json:"id"`
	Code                 string     `json:"code"`
	Platform             string     `json:"platform"`
	Tiers                []string   `json:"tiers"`
	MaxActivations       int        `json:"max_activations"`
	UsedActivations      int        `json:"used_activations"`
	RemainingActivations int        `json:"remaining_activations"`
	ValidityDays         int        `json:"validity_days"`
	WithProxy            bool       `json:"with_proxy"`
	Status               string     `json:"status"`
	Disabled             bool       `json:"disabled"`
	BoundUserID          *int64     `json:"bound_user_id"`
	ExpiresAt            *time.Time `json:"expires_at"`
	ServiceStartedAt     *time.Time `json:"service_started_at"`
	ServiceExpiresAt     *time.Time `json:"service_expires_at"`
	CreatedAt            time.Time  `json:"created_at"`
	Notes                string     `json:"notes"`
}

type ExclusiveCodeFilter struct {
	Page          int
	PageSize      int
	Status        string
	Search        string
	Platform      string
	RemainingOnly bool
}
type ExclusiveCodePage struct {
	Items    []ExclusiveCode `json:"items"`
	Total    int64           `json:"total"`
	Page     int             `json:"page"`
	PageSize int             `json:"page_size"`
}
type ExclusiveCodeAdjustment struct {
	MaxActivations *int      `json:"max_activations"`
	Delta          *int      `json:"delta"`
	VoidRemaining  bool      `json:"void_remaining"`
	ClearBinding   bool      `json:"clear_binding"`
	Disabled       *bool     `json:"disabled"`
	Tiers          *[]string `json:"tiers"`
	ValidityDays   *int      `json:"validity_days"`
	WithProxy      *bool     `json:"with_proxy"`
	Reason         string    `json:"reason"`
}
type ExclusiveIdentityInput struct {
	Fields map[string]string `json:"fields"`
	Reason string            `json:"reason"`
}
type ExclusiveActivation struct {
	ID               int64      `json:"id"`
	AccountID        int64      `json:"account_id"`
	OwnerUserID      int64      `json:"owner_user_id"`
	RedeemCodeID     int64      `json:"redeem_code_id"`
	UpstreamIdentity string     `json:"upstream_identity"`
	AccountTier      string     `json:"account_tier"`
	WithProxy        bool       `json:"with_proxy"`
	ActivatedAt      time.Time  `json:"activated_at"`
	ExpiresAt        time.Time  `json:"expires_at"`
	Status           string     `json:"status"`
	RevokedAt        *time.Time `json:"revoked_at"`
	RevokedBy        *int64     `json:"revoked_by"`
	RevokeReason     string     `json:"revoke_reason"`
}
type ExclusiveActivationPage struct {
	Items    []ExclusiveActivation `json:"items"`
	Total    int64                 `json:"total"`
	Page     int                   `json:"page"`
	PageSize int                   `json:"page_size"`
}
type ExclusiveAccountState struct {
	AccountID          int64      `json:"account_id"`
	OwnerUserID        int64      `json:"owner_user_id"`
	OwnerActive        bool       `json:"-"`
	Selected           bool       `json:"selected"`
	Active             bool       `json:"active"`
	Usable             bool       `json:"usable"`
	PrivateGroupActive bool       `json:"private_group_active"`
	ProxyAllowed       bool       `json:"-"`
	AdminDisabled      bool       `json:"-"`
	Deleted            bool       `json:"-"`
	GroupID            int64      `json:"group_id"`
	EventID            int64      `json:"event_id"`
	Version            int64      `json:"-"`
	UpstreamIdentity   string     `json:"-"`
	ExpiresAt          *time.Time `json:"expires_at"`
	RevokedAt          *time.Time `json:"revoked_at"`
	RevokeReason       string     `json:"revoke_reason"`
	WithProxy          bool       `json:"with_proxy"`
	IdentityRequired   bool       `json:"identity_required"`
	IdentitySource     string     `json:"identity_source"`
	QualityStatus      string     `json:"quality_status"`
	QualityRuleID      int64      `json:"-"`
	QualityGeneration  int64      `json:"-"`
	QualityAdmittedAt  *time.Time `json:"-"`
	QualityGroupID     int64      `json:"-"`
	QualityQualified   bool       `json:"-"`
	QualityGroupMember bool       `json:"-"`
	BorrowReady        bool       `json:"borrow_ready"`
}
type ExclusiveActivationInput struct {
	UserID         int64
	AccountID      int64
	Code           string
	IdempotencyKey string
}
type ExclusiveActivationResult struct {
	Exclusive  *ExclusiveAccountState `json:"exclusive"`
	Activation *ExclusiveActivation   `json:"activation"`
	Warning    string                 `json:"warning,omitempty"`
}
type ExclusiveUserGroup struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Platform    string `json:"platform"`
	OwnerUserID int64  `json:"exclusive_owner_user_id"`
}

type ExclusiveAccessRepository interface {
	ExclusiveAccountState(context.Context, int64) (*ExclusiveAccountState, error)
}
type ExclusiveHostingRepository interface {
	ExclusiveAccessRepository
	Settings(context.Context) (*ExclusiveHostingSettings, error)
	SaveSettings(context.Context, ExclusiveHostingSettings) error
	GenerateCodes(context.Context, int64, ExclusiveGenerateInput) ([]ExclusiveCode, error)
	ListCodes(context.Context, ExclusiveCodeFilter) (*ExclusiveCodePage, error)
	PreviewCode(context.Context, int64, string) (*ExclusiveCode, error)
	Activate(context.Context, ExclusiveActivationInput) (*ExclusiveActivationResult, error)
	AdjustCode(context.Context, int64, int64, ExclusiveCodeAdjustment) (*ExclusiveCode, error)
	ListActivations(context.Context, int64, int, int) (*ExclusiveActivationPage, error)
	Revoke(context.Context, int64, int64, string) error
	SetIdentity(context.Context, int64, int64, ExclusiveIdentityInput) error
	Groups(context.Context, int64) ([]ExclusiveUserGroup, error)
	FinalizeExpired(context.Context, int) (int, error)
	SetMode(context.Context, int64, int64, bool) error
}

func ExclusiveAccountSelected(a *Account) bool {
	if a == nil {
		return false
	}
	selected, _ := a.Extra[ExclusiveModeKey].(bool)
	return selected
}
func ExclusiveAccountActive(a *Account) bool {
	if !ExclusiveAccountSelected(a) {
		return false
	}
	active, _ := a.Extra[ExclusiveActiveKey].(bool)
	raw, _ := a.Extra[ExclusiveExpiresAtKey].(string)
	expires, err := time.Parse(time.RFC3339Nano, raw)
	return active && err == nil && time.Now().Before(expires)
}
func ExclusiveOwnerGroupAllowed(group *Group, userID int64) bool {
	return group != nil && (group.ExclusiveOwnerUserID == nil || *group.ExclusiveOwnerUserID == userID && userID > 0)
}
