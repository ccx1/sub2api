package service

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const OAuthInitialProxyPolicySettingKey = "account_ops_oauth_static_proxy_policy_v1"
const OAuthInitialProxyRequiredExtraKey = "oauth_initial_proxy_required"

var ErrOAuthInitialProxyUnavailable = infraerrors.ServiceUnavailable("OAUTH_INITIAL_PROXY_UNAVAILABLE", "The required static proxy is unavailable; no direct fallback is allowed")
var ErrOAuthInitialProxyPoolExhausted = infraerrors.Conflict("OAUTH_INITIAL_PROXY_POOL_EXHAUSTED", "The static proxy pool has reached its daily allocation limit")

type OAuthInitialProxyPolicy struct {
	Enabled    bool     `json:"enabled"`
	ApplyToNew bool     `json:"apply_to_new"`
	Platforms  []string `json:"platforms"`
	GroupIDs   []int64  `json:"group_ids"`
	AccountIDs []int64  `json:"account_ids"`
	ProxyIDs   []int64  `json:"proxy_ids"`
	DailyLimit int      `json:"daily_limit"`
	Timezone   string   `json:"timezone"`
	Revision   string   `json:"revision"`
}
type OAuthInitialProxyPoolEntry struct {
	ID        int64  `json:"id"`
	Host      string `json:"host"`
	UsedToday int64  `json:"used_today"`
	Eligible  bool   `json:"eligible"`
}

func DefaultOAuthInitialProxyPolicy() OAuthInitialProxyPolicy {
	return OAuthInitialProxyPolicy{Platforms: []string{PlatformOpenAI}, DailyLimit: 1, Timezone: "Asia/Shanghai"}
}
func (p OAuthInitialProxyPolicy) Validate() error {
	bad := errors.New("invalid OAuth static proxy policy")
	if !oauthPolicyIDsValid(p.ProxyIDs) || !oauthPolicyIDsValid(p.AccountIDs) || !oauthPolicyIDsValid(p.GroupIDs) || p.DailyLimit < 1 || p.DailyLimit > 10000 || p.Timezone == "Local" {
		return bad
	}
	if _, err := time.LoadLocation(p.Timezone); err != nil {
		return bad
	}
	if len(p.Platforms) == 0 {
		return bad
	}
	seen := map[string]bool{}
	for _, platform := range p.Platforms {
		if !slices.Contains([]string{PlatformOpenAI, PlatformAnthropic, PlatformGemini, PlatformAntigravity, PlatformGrok}, platform) || seen[platform] {
			return bad
		}
		seen[platform] = true
	}
	if p.Enabled && len(p.ProxyIDs) == 0 {
		return bad
	}
	return nil
}
func (p OAuthInitialProxyPolicy) MatchesNew(a *Account) bool {
	if !p.Enabled || !p.ApplyToNew || a == nil || a.Type != AccountTypeOAuth || a.IsShadow() || !slices.Contains(p.Platforms, a.Platform) {
		return false
	}
	if len(p.GroupIDs) == 0 {
		return true
	}
	for _, id := range a.GroupIDs {
		if slices.Contains(p.GroupIDs, id) {
			return true
		}
	}
	return false
}
func IsInitialStaticProxy(p *Proxy, now time.Time) bool {
	if p == nil || !p.IsActive() || p.IsExpired(now) || p.BackupProxyID != nil || (p.FallbackMode != "" && p.FallbackMode != FallbackModeNone) || p.Port < 1 || p.Port > 65535 {
		return false
	}
	if !slices.Contains([]string{"http", "https", "socks5", "socks5h"}, p.Protocol) {
		return false
	}
	ip, err := netip.ParseAddr(strings.TrimSpace(p.Host))
	return err == nil && ip.Zone() == "" && !ip.Is4In6() && ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast()
}
func (a *Account) RequireInitialProxy() bool {
	if a == nil {
		return false
	}
	required, _ := a.Extra[OAuthInitialProxyRequiredExtraKey].(bool)
	return required
}
func (a *Account) ValidateInitialProxy() error {
	if !a.RequireInitialProxy() {
		return nil
	}
	if a.IsRandomProxy() || a.IsVM2APIExecution() || a.ProxyID == nil || a.Proxy == nil || a.Proxy.ID != *a.ProxyID || !IsInitialStaticProxy(a.Proxy, time.Now()) {
		return ErrOAuthInitialProxyUnavailable
	}
	return nil
}
func OAuthInitialProxyRoutingCompatible(a *Account) bool {
	if a == nil || a.IsRandomProxy() || a.IsVM2APIExecution() || ExclusiveAccountSelected(a) {
		return false
	}
	mode := a.CodexTicketProxyMode()
	return mode == CodexTicketProxyModeInherit || mode == CodexTicketProxyModeAccount
}

func (a *Account) GuardInitialProxy() {
	if !a.RequireInitialProxy() {
		return
	}
	p := Proxy{}
	if a.ProxyID != nil && a.Proxy != nil && a.Proxy.ID == *a.ProxyID {
		p = *a.Proxy
	}
	p.RequireValid = true
	a.Proxy = &p
	if a.ProxyID == nil {
		blocked := int64(0)
		a.ProxyID = &blocked
	}
}

type oauthMaintenanceProxyResolver interface {
	ResolveOAuthMaintenanceProxy(context.Context, *Account) (string, bool, error)
}

func requiredOAuthMaintenanceProxy(ctx context.Context, a *Account, source any) (string, bool, error) {
	if a == nil {
		return "", false, nil
	}
	if resolver, ok := source.(oauthMaintenanceProxyResolver); ok {
		return resolver.ResolveOAuthMaintenanceProxy(ctx, a)
	}
	if !a.RequireInitialProxy() {
		return "", false, nil
	}
	if err := a.ValidateInitialProxy(); err != nil {
		return "", true, err
	}
	return a.Proxy.URL(), true, nil
}

type OAuthPolicyRepository interface {
	GetOAuthPoolPolicy(context.Context) (OAuthPoolPolicyConfig, *OAuthPoolState, error)
	SaveOAuthPoolPolicy(context.Context, OAuthPoolPolicyConfig) (OAuthPoolPolicyConfig, error)
	RunOAuthPoolCycle(context.Context, OAuthPoolPolicyConfig, OAuthPoolObservation, []*Account) (*OAuthPoolState, error)
	OAuthPoolMetric(context.Context, []int64, time.Time, time.Time) (float64, int64, error)
	GetOAuthInitialProxyPolicy(context.Context) (OAuthInitialProxyPolicy, []OAuthInitialProxyPoolEntry, error)
	SaveOAuthInitialProxyPolicy(context.Context, OAuthInitialProxyPolicy) (OAuthInitialProxyPolicy, error)
}
