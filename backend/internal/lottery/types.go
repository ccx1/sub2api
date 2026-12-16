package lottery

import (
	"context"
	"time"
)

const (
	PrizeBalance      = "balance"
	PrizeSubscription = "subscription"
	PrizeCoupon       = "coupon"
	PrizeFragment     = "fragment"
	PrizeCustom       = "custom"
	PrizeNone         = "none"
)

// Rewards 必须在传入的事务上下文内发放权益，不能触发充值或邀请返利。
type Rewards interface {
	ValidatePrize(context.Context, Prize) (Prize, error)
	Grant(context.Context, RewardGrant) error
	AfterCommit(context.Context, int64, []Prize)
}

type RewardGrant struct {
	UserID int64
	Prize  Prize
	Source string
}

type Prize struct {
	IsGrandPrize       bool     `json:"is_grand_prize"`
	ID                 string   `json:"id"`
	Name               string   `json:"name"`
	Type               string   `json:"type"`
	Amount             float64  `json:"amount"`
	GroupID            *int64   `json:"group_id"`
	GroupName          string   `json:"group_name"`
	Days               int      `json:"days"`
	CouponTemplateID   *int64   `json:"coupon_template_id,omitempty"`
	CouponName         string   `json:"coupon_name,omitempty"`
	FragmentCount      int64    `json:"fragment_count"`
	FragmentID         string   `json:"fragment_id,omitempty"`
	FragmentName       string   `json:"fragment_name,omitempty"`
	Description        string   `json:"description"`
	Probability        float64  `json:"probability"`
	DisplayProbability *float64 `json:"display_probability,omitempty"`
	Stock              *int64   `json:"stock"`
	Enabled            bool     `json:"enabled"`
	DisplayOnly        bool     `json:"display_only"`
	HideFromPool       bool     `json:"hide_from_pool"`
}

type FragmentRule struct {
	Version  int64   `json:"version"`
	Enabled  bool    `json:"enabled"`
	Required int64   `json:"required"`
	Balance  float64 `json:"balance"`
}

type InvitationConfig struct {
	Enabled          bool    `json:"enabled"`
	RequiredInvitees int64   `json:"required_invitees"`
	RewardChances    int64   `json:"reward_chances"`
	MinRechargeCNY   float64 `json:"min_recharge_cny"`
}

type InvitationProgress struct {
	QualifiedInvitees int64 `json:"qualified_invitees"`
	RewardedInvitees  int64 `json:"rewarded_invitees"`
	PendingInvitees   int64 `json:"pending_invitees"`
	NextInvitees      int64 `json:"next_invitees"`
	EarnedChances     int64 `json:"earned_chances"`
}

type BalancePurchaseConfig struct {
	Enabled   bool                    `json:"enabled"`
	UnitPrice float64                 `json:"unit_price"`
	Options   []BalancePurchaseOption `json:"options"`
}

type BalancePurchaseOption struct {
	ID    string  `json:"id"`
	Count int     `json:"count"`
	Cost  float64 `json:"cost"`
}

type GuaranteeConfig struct {
	Revision  int64    `json:"revision,omitempty"`
	Enabled   bool     `json:"enabled"`
	Mode      string   `json:"mode"`
	Threshold int64    `json:"threshold"`
	PrizeIDs  []string `json:"prize_ids"`
}

type PurchaseRequest struct {
	Count         int    `json:"count" binding:"required,min=1,max=10000"`
	ConfigVersion int64  `json:"config_version" binding:"required,min=1"`
	OptionID      string `json:"option_id,omitempty"`
}

type ChancePurchase struct {
	ID            int64          `json:"id"`
	OptionID      string         `json:"option_id"`
	Count         int            `json:"count"`
	UnitPrice     float64        `json:"unit_price"`
	Cost          float64        `json:"cost"`
	Balance       float64        `json:"balance"`
	ConfigVersion int64          `json:"config_version"`
	CreatedAt     time.Time      `json:"created_at"`
	Account       AccountSummary `json:"account"`
	Replayed      bool           `json:"replayed"`
}

type Config struct {
	Version              int64                  `json:"version"`
	Enabled              bool                   `json:"enabled"`
	Title                string                 `json:"title"`
	StartsAt             *time.Time             `json:"starts_at"`
	EndsAt               *time.Time             `json:"ends_at"`
	RechargeBasis        string                 `json:"recharge_basis"`
	ThresholdCNY         float64                `json:"threshold_cny"`
	Rules                string                 `json:"rules"`
	RulesLocked          bool                   `json:"rules_locked"`
	FragmentRule         FragmentRule           `json:"fragment_rule"`
	BalancePurchase      BalancePurchaseConfig  `json:"balance_purchase"`
	Invitation           InvitationConfig       `json:"invitation"`
	Guarantee            GuaranteeConfig        `json:"guarantee"`
	FragmentTypes        []FragmentType         `json:"fragment_types"`
	FragmentRules        []FragmentExchangeRule `json:"fragment_rules"`
	Prizes               []Prize                `json:"prizes"`
	legacyFragmentMirror *FragmentRule
}

type PrizeSnapshot struct {
	IsGrandPrize     bool    `json:"is_grand_prize"`
	GuaranteeMode    string  `json:"guarantee_mode,omitempty"`
	ID               string  `json:"id"`
	Name             string  `json:"name"`
	Type             string  `json:"type"`
	Amount           float64 `json:"amount"`
	GroupID          *int64  `json:"group_id"`
	GroupName        string  `json:"group_name"`
	Days             int     `json:"days"`
	CouponTemplateID *int64  `json:"coupon_template_id,omitempty"`
	CouponName       string  `json:"coupon_name,omitempty"`
	FragmentCount    int64   `json:"fragment_count"`
	FragmentID       string  `json:"fragment_id,omitempty"`
	FragmentName     string  `json:"fragment_name,omitempty"`
	Description      string  `json:"description"`
}

type PublicPrize struct {
	PrizeSnapshot
	Stock              *int64   `json:"stock"`
	DisplayProbability *float64 `json:"display_probability,omitempty"`
}

type PublicConfig struct {
	Version         int64                  `json:"version"`
	Enabled         bool                   `json:"enabled"`
	Title           string                 `json:"title"`
	StartsAt        *time.Time             `json:"starts_at"`
	EndsAt          *time.Time             `json:"ends_at"`
	RechargeBasis   string                 `json:"recharge_basis"`
	ThresholdCNY    float64                `json:"threshold_cny"`
	Rules           string                 `json:"rules"`
	FragmentRule    FragmentRule           `json:"fragment_rule"`
	BalancePurchase BalancePurchaseConfig  `json:"balance_purchase"`
	Invitation      InvitationConfig       `json:"invitation"`
	FragmentTypes   []FragmentType         `json:"fragment_types"`
	FragmentRules   []FragmentExchangeRule `json:"fragment_rules"`
	Prizes          []PublicPrize          `json:"prizes"`
}

type AccountSummary struct {
	Invitation            *InvitationProgress `json:"invitation,omitempty"`
	EffectiveRechargeCNY  float64             `json:"effective_recharge_cny"`
	EarnedChances         int64               `json:"earned_chances"`
	GrantedChances        int64               `json:"granted_chances"`
	UsedChances           int64               `json:"used_chances"`
	AvailableChances      int64               `json:"available_chances"`
	RechargeProgressCNY   float64             `json:"recharge_progress_cny"`
	NextChanceCNY         float64             `json:"next_chance_cny"`
	Fragments             int64               `json:"fragments"`
	ExchangedBalance      float64             `json:"exchanged_balance"`
	PendingRechargeOrders int64               `json:"pending_recharge_orders"`
	FragmentWallets       []FragmentWallet    `json:"fragment_wallets"`
}

type UserState struct {
	Config     PublicConfig   `json:"config"`
	Account    AccountSummary `json:"account"`
	ServerTime time.Time      `json:"server_time"`
}

type DrawRecord struct {
	ID            int64         `json:"id"`
	BatchID       string        `json:"batch_id"`
	UserID        int64         `json:"user_id,omitempty"`
	MaskedAccount string        `json:"masked_account"`
	DrawnAt       time.Time     `json:"drawn_at"`
	Prize         PrizeSnapshot `json:"prize"`
	Won           bool          `json:"won"`
	Status        string        `json:"status"`
	Error         string        `json:"error,omitempty"`
	ConfigVersion int64         `json:"config_version"`
}

type DrawBatch struct {
	ID       string         `json:"id"`
	Count    int            `json:"count"`
	Results  []DrawRecord   `json:"results"`
	Account  AccountSummary `json:"account"`
	Replayed bool           `json:"replayed"`
}

type Winner struct {
	ID            int64     `json:"id"`
	DrawnAt       time.Time `json:"drawn_at"`
	MaskedAccount string    `json:"masked_account"`
	PrizeName     string    `json:"prize_name"`
}

type GrantRequest struct {
	UserID int64  `json:"user_id"`
	Count  int64  `json:"count"`
	Reason string `json:"reason"`
}

type GrantRecord struct {
	ID            int64     `json:"id"`
	UserID        int64     `json:"user_id"`
	MaskedAccount string    `json:"masked_account"`
	Count         int64     `json:"count"`
	Reason        string    `json:"reason"`
	OperatorID    int64     `json:"operator_id"`
	CreatedAt     time.Time `json:"created_at"`
}

type ExchangeRecord struct {
	ID                  int64     `json:"id"`
	UserID              int64     `json:"user_id,omitempty"`
	MaskedAccount       string    `json:"masked_account"`
	Fragments           int64     `json:"fragments"`
	Balance             float64   `json:"balance"`
	RuleVersion         int64     `json:"rule_version"`
	Status              string    `json:"status"`
	CreatedAt           time.Time `json:"created_at"`
	Replayed            bool      `json:"replayed,omitempty"`
	RuleID              string    `json:"rule_id"`
	SourceFragmentID    string    `json:"source_fragment_id"`
	SourceFragmentName  string    `json:"source_fragment_name"`
	RewardType          string    `json:"reward_type"`
	TargetFragmentID    *string   `json:"target_fragment_id"`
	TargetFragmentName  string    `json:"target_fragment_name"`
	TargetFragmentCount int64     `json:"target_fragment_count"`
}

type ListFilter struct {
	Page     int
	PageSize int
	UserID   int64
	Status   string
	WinsOnly bool
}

type Page[T any] struct {
	Items    []T   `json:"items"`
	Total    int64 `json:"total"`
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
	Pages    int64 `json:"pages"`
}
