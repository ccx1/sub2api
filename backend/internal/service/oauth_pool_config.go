package service

import (
	"encoding/json"
	"errors"
	"math"
	"slices"
	"time"
)

const OAuthPoolPolicySettingKey = "account_ops_oauth_pool_policy_v1"
const OAuthPoolRuntimeSettingKey = "account_ops_oauth_pool_runtime_v1"

type OAuthPoolPolicyConfig struct {
	Enabled            bool                `json:"enabled"`
	ObserveOnly        bool                `json:"observe_only"`
	SourceAccountIDs   []int64             `json:"source_account_ids"`
	SourceGroupIDs     []int64             `json:"source_group_ids"`
	TargetAccountIDs   []int64             `json:"target_account_ids"`
	CapacityEnabled    bool                `json:"capacity_enabled"`
	MetricEnabled      bool                `json:"metric_enabled"`
	Combination        string              `json:"combination"`
	CapacityMode       string              `json:"capacity_mode"`
	AvailableThreshold int                 `json:"available_threshold"`
	RecoveryAvailable  int                 `json:"recovery_available"`
	MinimumSamples     int64               `json:"minimum_samples"`
	MetricThreshold    float64             `json:"metric_threshold"`
	WindowSeconds      int                 `json:"window_seconds"`
	TriggerSeconds     int                 `json:"trigger_seconds"`
	RecoverySeconds    int                 `json:"recovery_seconds"`
	RecoveryAction     string              `json:"recovery_action"`
	PauseMinutes       int                 `json:"pause_minutes"`
	CooldownSeconds    int                 `json:"cooldown_seconds"`
	Timezone           string              `json:"timezone"`
	Revision           string              `json:"revision"`
	TargetVersions     map[int64]time.Time `json:"-"`
}

type OAuthPoolPolicyStored struct {
	OAuthPoolPolicyConfig
	Versions map[int64]time.Time `json:"target_versions,omitempty"`
}

func DefaultOAuthPoolPolicyConfig() OAuthPoolPolicyConfig {
	return OAuthPoolPolicyConfig{ObserveOnly: true, CapacityEnabled: true, Combination: "any", CapacityMode: "available", RecoveryAvailable: 1,
		MinimumSamples: 10, MetricThreshold: 95, WindowSeconds: 300, TriggerSeconds: 60, RecoverySeconds: 60, RecoveryAction: "keep", PauseMinutes: 10, CooldownSeconds: 60, Timezone: "Asia/Shanghai"}
}

func (c OAuthPoolPolicyConfig) Validate() error {
	bad := errors.New("invalid OAuth pool policy")
	if !slices.Contains([]string{"any", "all"}, c.Combination) || !slices.Contains([]string{"available", "quota"}, c.CapacityMode) || !slices.Contains([]string{"keep", "disable", "pause"}, c.RecoveryAction) {
		return bad
	}
	if !c.CapacityEnabled && !c.MetricEnabled || c.AvailableThreshold < 0 || c.RecoveryAvailable <= c.AvailableThreshold || c.RecoveryAvailable > 10000 || c.MinimumSamples < 1 || c.MinimumSamples > 10000000 || math.IsNaN(c.MetricThreshold) || math.IsInf(c.MetricThreshold, 0) || c.MetricThreshold < 0 || c.MetricThreshold > 100 {
		return bad
	}
	if c.WindowSeconds < 30 || c.WindowSeconds > 86400 || c.PauseMinutes < 1 || c.PauseMinutes > 43200 {
		return bad
	}
	for _, n := range []int{c.TriggerSeconds, c.RecoverySeconds, c.CooldownSeconds} {
		if n < 0 || n > 86400 {
			return bad
		}
	}
	if c.Timezone == "Local" {
		return bad
	}
	if _, err := time.LoadLocation(c.Timezone); err != nil {
		return bad
	}
	for _, ids := range [][]int64{c.SourceAccountIDs, c.SourceGroupIDs, c.TargetAccountIDs} {
		if !oauthPolicyIDsValid(ids) {
			return bad
		}
	}
	if c.Enabled && len(c.TargetAccountIDs) == 0 {
		return bad
	}
	return nil
}

func oauthPolicyIDsValid(ids []int64) bool {
	if len(ids) > 1000 {
		return false
	}
	seen := map[int64]bool{}
	for _, id := range ids {
		if id <= 0 || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

func (c OAuthPoolPolicyConfig) IncludesSource(a *Account) bool {
	if a == nil || a.Platform != PlatformOpenAI || a.Type != AccountTypeOAuth || a.IsShadow() || ExclusiveAccountSelected(a) {
		return false
	}
	if len(c.SourceAccountIDs) == 0 && len(c.SourceGroupIDs) == 0 {
		return true
	}
	if slices.Contains(c.SourceAccountIDs, a.ID) {
		return true
	}
	for _, id := range a.GroupIDs {
		if slices.Contains(c.SourceGroupIDs, id) {
			return true
		}
	}
	return false
}

func ValidOAuthPoolTarget(a *Account) bool {
	if a == nil {
		return false
	}
	if _, shared := a.Extra[SharedPoolOwnerKey]; shared {
		return false
	}
	return a.Platform == PlatformOpenAI && a.Type == AccountTypeAPIKey && !a.IsShadow() && !a.IsVM2APIExecution() && !ExclusiveAccountSelected(a) && !HasUpstreamCostGuardHold(a.Extra) && a.Status == StatusActive && (a.ExpiresAt == nil || a.ExpiresAt.After(time.Now()))
}

func DecodeOAuthPoolPolicy(raw string) (OAuthPoolPolicyConfig, error) {
	c := DefaultOAuthPoolPolicyConfig()
	var stored OAuthPoolPolicyStored
	stored.OAuthPoolPolicyConfig = c
	err := json.Unmarshal([]byte(raw), &stored)
	if err == nil {
		err = stored.Validate()
	}
	stored.TargetVersions = stored.Versions
	return stored.OAuthPoolPolicyConfig, err
}
