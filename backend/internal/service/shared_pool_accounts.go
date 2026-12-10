package service

import (
	"context"
	"encoding/json"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	SharedPoolOwnerKey                = "shared_pool_owner_id"
	SharedPoolEnabledKey              = "shared_pool_enabled"
	SharedPoolAdminDisabledKey        = "shared_pool_admin_disabled"
	SharedPoolDispatchConsentKey      = "shared_pool_dispatch_consent"
	SharedPoolSettlementMultiplierKey = "shared_pool_settlement_multiplier"
	SharedPoolSubscriptionTierKey     = "shared_pool_subscription_tier"
)

var ErrSharedPoolAccountNotFound = infraerrors.NotFound("SHARED_ACCOUNT_NOT_FOUND", "共享账号不存在")

type sharedPoolSearchContextKey struct{}
type sharedPoolIdentityMissingContextKey struct{}

func WithSharedPoolIdentityMissing(ctx context.Context, missing bool) context.Context {
	return context.WithValue(ctx, sharedPoolIdentityMissingContextKey{}, missing)
}

func SharedPoolIdentityMissing(ctx context.Context) bool {
	missing, _ := ctx.Value(sharedPoolIdentityMissingContextKey{}).(bool)
	return missing
}

func WithSharedPoolSearch(ctx context.Context, search string) context.Context {
	return context.WithValue(ctx, sharedPoolSearchContextKey{}, search)
}
func SharedPoolSearch(ctx context.Context) string {
	value, _ := ctx.Value(sharedPoolSearchContextKey{}).(string)
	return value
}

type SharedPoolSettings struct {
	DefaultPriority      int                            `json:"default_priority"`
	PlatformRateBPS      int                            `json:"platform_rate_bps"`
	ProxyRateBPS         int                            `json:"proxy_rate_bps"`
	MaxConcurrency       int                            `json:"max_concurrency"`
	DefaultGroupIDs      SharedPoolDefaultGroupIDs      `json:"default_group_ids"`
	SubscriptionGroupIDs SharedPoolSubscriptionGroupIDs `json:"subscription_group_ids"`
	// SubscriptionSettlementMultipliers stores the platform/tier settlement
	// multiplier configured by an administrator. A user-specific override in
	// shared_pool_user_rates still takes precedence over this map.
	SubscriptionSettlementMultipliers map[string]map[string]float64 `json:"subscription_settlement_multipliers"`
	SettlementMultiplier              float64                       `json:"settlement_multiplier"`
}

type SharedPoolUserRate struct {
	UserID               int64    `json:"user_id"`
	Email                string   `json:"email"`
	PlatformRateBPS      *int     `json:"platform_rate_bps"`
	ProxyRateBPS         *int     `json:"proxy_rate_bps"`
	SettlementMultiplier *float64 `json:"settlement_multiplier"`
}

type SharedPoolAccountRecord struct {
	Assigned         bool
	AccountID        int64
	OwnerUserID      int64
	OwnerEmail       string
	Enabled          bool
	AdminDisabled    bool
	IdentityRequired bool
	IdentitySource   string
}

type SharedPoolAccountInput struct {
	CodexRequestCompression    *bool                    `json:"codex_request_compression,omitempty"`
	UpstreamCostGuardRevision  *time.Time               `json:"upstream_cost_guard_revision,omitempty"`
	UpstreamCostGuard          *UpstreamCostGuardConfig `json:"upstream_cost_guard,omitempty"`
	AccountSchedulingThreshold json.RawMessage          `json:"account_scheduling_threshold,omitempty"`
	OpenAIChatSessionID        *bool                    `json:"openai_chat_session_id,omitempty"`
	OpenAIRPMLimit             *int                     `json:"openai_rpm_limit,omitempty"`
	WebSearchEmulation         *string                  `json:"web_search_emulation,omitempty"`
	OpenAIImageSizeTiers       *[]string                `json:"openai_image_size_tiers,omitempty"`
	ImageInputModels           *[]string                `json:"image_input_models,omitempty"`
	ExecutionMode              *string                  `json:"execution_mode,omitempty"`
	VM2APIConnectionID         *string                  `json:"vm2api_connection_id,omitempty"`
	OpenAIRequestTimezone      *string                  `json:"openai_request_timezone,omitempty"`
	Name                       string                   `json:"name"`
	Platform                   string                   `json:"platform"`
	Type                       string                   `json:"type"`
	Concurrency                int                      `json:"concurrency"`
	ProxyURL                   *string                  `json:"proxy_url"`
	ProtectionEnabled          bool                     `json:"protection_enabled"`
	CodexTicketEnabled         *bool                    `json:"codex_ticket_enabled"`
	ExcelBPSEnabled            *bool                    `json:"excel_bps_enabled"`
	ExcelBPSOptions            *ExcelBPSOptions         `json:"excel_bps_options,omitempty"`
	PrismBrowserEnabled        *bool                    `json:"prism_browser_enabled"`
	PrismBrowserModels         *[]string                `json:"prism_browser_models,omitempty"`
	ConfirmDisable             bool                     `json:"confirm_disable"`
	Enabled                    bool                     `json:"enabled"`
	DispatchConsent            bool                     `json:"dispatch_consent"`
	Exclusive                  *bool                    `json:"exclusive,omitempty"`
	Credentials                map[string]any           `json:"credentials"`
	DailyCooldown              *SharedPoolDailyCooldown `json:"daily_cooldown,omitempty"`
}

type SharedPoolAccountUpdate struct {
	CodexRequestCompression    *bool
	UpstreamCostGuardRevision  *time.Time
	UpstreamCostGuard          *UpstreamCostGuardConfig
	AccountSchedulingThreshold json.RawMessage
	OpenAIChatSessionID        *bool
	OpenAIRPMLimit             *int
	WebSearchEmulation         *string
	OpenAIImageSizeTiers       *[]string
	ImageInputModels           *[]string
	ExecutionExtra             map[string]any
	OpenAIRequestTimezone      *string
	Name                       string
	Concurrency                int
	ProxyChanged               bool
	ProxyID                    *int64
	Credentials                map[string]any
	Fingerprint                string
	DailyCooldown              *SharedPoolDailyCooldown
	// ExcelBPSChanged 时先清除整族 BPS 键，再写入 ExcelBPSExtra；nil 表示关闭协议。
	ExcelBPSChanged     bool
	ExcelBPSExtra       map[string]any
	PrismBrowserChanged bool
	PrismBrowserExtra   map[string]any
}

type SharedPoolGroupView struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type SharedPoolAccountState struct {
	OwnerID          int64
	Enabled          *bool
	AdminDisabled    *bool
	GroupIDs         *[]int64
	DispatchConsent  *bool
	SubscriptionTier *string
	Priority         *int
	// DefaultGroupIDs 仅用于首次开启时自动分配，事务内不得覆盖已有分配。
	DefaultGroupIDs []int64
	// AdmissionPrecheck 仅由服务端首次启用路径生成，与首次分组关系同时持久化。
	AdmissionPrecheck *QualityAdmissionPrecheck
}

type SharedPoolAccountView struct {
	CodexRequestCompression    *bool                    `json:"codex_request_compression,omitempty"`
	UpstreamCostGuardRevision  time.Time                `json:"upstream_cost_guard_revision"`
	UpstreamCostGuard          *UpstreamCostGuardConfig `json:"upstream_cost_guard,omitempty"`
	AccountSchedulingThreshold *int                     `json:"account_scheduling_threshold"`
	OpenAIChatSessionID        *bool                    `json:"openai_chat_session_id,omitempty"`
	OpenAIRPMLimit             *int                     `json:"openai_rpm_limit,omitempty"`
	WebSearchEmulation         *string                  `json:"web_search_emulation,omitempty"`
	OpenAIImageSizeTiers       []string                 `json:"openai_image_size_tiers,omitempty"`
	ImageInputModels           []string                 `json:"image_input_models,omitempty"`
	VM2API                     *VM2APIAccountStatus     `json:"vm2api,omitempty"`
	ExecutionMode              string                   `json:"execution_mode"`
	VM2APIConnectionID         string                   `json:"vm2api_connection_id,omitempty"`
	VM2APIState                string                   `json:"vm2api_state,omitempty"`
	VM2APIVMID                 string                   `json:"vm2api_vm_id,omitempty"`
	OpenAIRequestTimezone      *string                  `json:"openai_request_timezone,omitempty"`
	ID                         int64                    `json:"id"`
	OwnerUserID                int64                    `json:"owner_user_id,omitempty"`
	OwnerEmail                 string                   `json:"owner_email,omitempty"`
	Name                       string                   `json:"name"`
	Platform                   string                   `json:"platform"`
	SubscriptionTier           string                   `json:"subscription_tier,omitempty"`
	SubscriptionTierOverride   string                   `json:"subscription_tier_override,omitempty"`
	Type                       string                   `json:"type"`
	Concurrency                int                      `json:"concurrency"`
	Priority                   int                      `json:"priority"`
	Enabled                    bool                     `json:"enabled"`
	AdminDisabled              bool                     `json:"admin_disabled"`
	DispatchConsent            bool                     `json:"dispatch_consent"`
	SettlementMultiplier       *float64                 `json:"settlement_multiplier"`
	Status                     string                   `json:"status"`
	ErrorMessage               string                   `json:"error_message"`
	ProxyMode                  string                   `json:"proxy_mode"`
	HasCustomProxy             bool                     `json:"has_custom_proxy"`
	ProtectionEnabled          bool                     `json:"protection_enabled"`
	CodexTicketEnabled         *bool                    `json:"codex_ticket_enabled,omitempty"`
	// 保留旧客户端响应字段；共享账号不再按订阅档位强制打票。
	CodexTicketRequired bool                     `json:"codex_ticket_required"`
	ExcelBPSEnabled     *bool                    `json:"excel_bps_enabled,omitempty"`
	ExcelBPSOptions     *ExcelBPSOptions         `json:"excel_bps_options,omitempty"`
	PrismBrowserEnabled *bool                    `json:"prism_browser_enabled,omitempty"`
	PrismBrowserModels  *[]string                `json:"prism_browser_models,omitempty"`
	DailyCooldown       *SharedPoolDailyCooldown `json:"daily_cooldown,omitempty"`
	GroupIDs            []int64                  `json:"group_ids"`
	Groups              []SharedPoolGroupView    `json:"groups"`
	TodayEarnings       float64                  `json:"today_earnings"`
	TotalEarnings       float64                  `json:"total_earnings"`
	EstimatedEarnings   *float64                 `json:"estimated_earnings"`
	PlatformRateBPS     int                      `json:"platform_rate_bps"`
	ProxyRateBPS        int                      `json:"proxy_rate_bps"`
	LastUsedAt          *time.Time               `json:"last_used_at"`
	CreatedAt           time.Time                `json:"created_at"`
	Exclusive           *ExclusiveAccountState   `json:"exclusive,omitempty"`
	IdentityRequired    bool                     `json:"identity_required"`
	IdentitySource      string                   `json:"identity_source,omitempty"`
}

type SharedPoolAccountPage struct {
	Items    []SharedPoolAccountView `json:"items"`
	Total    int64                   `json:"total"`
	Page     int                     `json:"page"`
	PageSize int                     `json:"page_size"`
}

type SharedPoolRepository interface {
	SharedSettings(context.Context) (*SharedPoolSettings, error)
	SaveSharedSettings(context.Context, *SharedPoolSettings) error
	SharedUserRates(context.Context) ([]SharedPoolUserRate, error)
	SaveSharedUserRate(context.Context, SharedPoolUserRate) error
	GetSharedAccount(context.Context, int64, int64) (*SharedPoolAccountRecord, error)
	ListSharedAccounts(context.Context, int64, int, int) ([]SharedPoolAccountRecord, int64, error)
	CreateSharedAccount(context.Context, *Account, int64, string) error
	UpdateSharedAccount(context.Context, int64, int64, SharedPoolAccountUpdate) error
	SetSharedAccountState(context.Context, int64, SharedPoolAccountState) error
	RemoveSharedAccount(context.Context, int64, int64) error
	CreateSharedProxy(context.Context, int64, *Proxy, string) (*Proxy, error)
}

// SharedPoolSharingAllowed 独立于管理员的 schedulable 字段，防止刷新凭证重新开启用户暂停的共享。
func SharedPoolSharingAllowed(a *Account) bool {
	if a == nil {
		return false
	}
	if _, shared := a.Extra[SharedPoolOwnerKey]; !shared {
		return true
	}
	enabled, _ := a.Extra[SharedPoolEnabledKey].(bool)
	disabled, _ := a.Extra[SharedPoolAdminDisabledKey].(bool)
	if ExclusiveAccountSelected(a) {
		return ExclusiveAccountActive(a) && !disabled
	}
	return enabled && !disabled
}

func PreserveSharedPoolExtra(current, incoming map[string]any) {
	for _, key := range []string{SharedPoolOwnerKey, SharedPoolEnabledKey, SharedPoolAdminDisabledKey, SharedPoolDispatchConsentKey, SharedPoolSettlementMultiplierKey, SharedPoolSubscriptionTierKey, ExclusiveModeKey, ExclusiveActiveKey, ExclusiveExpiresAtKey, ExclusiveGroupIDKey, ExclusiveWithProxyKey} {
		if value, ok := current[key]; ok {
			incoming[key] = value
		} else {
			delete(incoming, key)
		}
	}
}
