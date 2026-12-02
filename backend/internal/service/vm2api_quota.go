package service

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/url"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type vm2apiQuotaWindow struct {
	ID                string   `json:"id"`
	UsedPercent       *float64 `json:"used_percent"`
	ResetAt           string   `json:"reset_at"`
	ResetAfterSeconds *int64   `json:"reset_after_seconds"`
	WindowMinutes     *int64   `json:"window_minutes"`
}

type vm2apiOpenAIQuotaReply struct {
	Windows      []vm2apiQuotaWindow          `json:"windows"`
	ResetCredits *OpenAIRateLimitResetCredits `json:"reset_credits"`
	PlanType     string                       `json:"plan_type"`
	Email        string                       `json:"email"`
	FetchedAt    string                       `json:"fetched_at"`
	Code         string                       `json:"code"`
	WindowsReset int                          `json:"windows_reset"`
	Warning      string                       `json:"warning"`
	Outcome      string                       `json:"outcome"`
}

func (s *OpenAIQuotaService) vm2apiQuotaAccount(ctx context.Context, id int64) (*Account, error) {
	if s == nil || s.accountRepo == nil {
		return nil, nil
	}
	account, err := s.accountRepo.GetByID(ctx, id)
	if err != nil {
		return nil, infraerrors.New(http.StatusNotFound, "OPENAI_QUOTA_ACCOUNT_NOT_FOUND", "account not found")
	}
	if account != nil && account.IsOpenAIOAuth() && account.IsShadow() {
		account, err = resolveCredentialAccount(ctx, s.accountRepo, account)
		if err != nil {
			return nil, infraerrors.New(http.StatusBadGateway, "OPENAI_QUOTA_SHADOW_RESOLVE_FAILED", "failed to resolve shadow account")
		}
	}
	if account != nil && account.IsVM2APIExecution() {
		return account, nil
	}
	return nil, nil
}

// fresh=true 用于重置额度、兑换次数等会改变远端状态的操作，属主必须实时确认。
func (s *VM2APIService) quotaAccountClient(ctx context.Context, account *Account, platform string, fresh bool) (*vm2apiClient, string, error) {
	if account == nil || account.Platform != platform || account.Type != AccountTypeOAuth || account.IsShadow() {
		return nil, "", infraerrors.BadRequest("VM2API_QUOTA_ACCOUNT_INVALID", "VM 额度操作需要对应平台 OAuth 账号")
	}
	if s == nil {
		return nil, "", ErrVM2APINotReady
	}
	return s.accountManagementClient(ctx, account, fresh)
}

func (s *VM2APIService) QueryOpenAIQuota(ctx context.Context, account *Account) (*OpenAIQuotaUsage, error) {
	session, err := s.cpsQuotaSession(ctx, account)
	if err != nil {
		return nil, err
	}
	if session != nil {
		return s.cpsQueryOpenAIQuota(ctx, account, session)
	}
	client, id, err := s.quotaAccountClient(ctx, account, PlatformOpenAI, false)
	if err != nil {
		return nil, err
	}
	var reply vm2apiOpenAIQuotaReply
	if err = client.call(ctx, http.MethodPost, "/vms/"+url.PathEscape(id)+"/openai-quota/refresh", map[string]any{}, &reply); err != nil {
		return nil, err
	}
	return vm2apiOpenAIUsage(&reply)
}

func vm2apiOpenAIUsage(reply *vm2apiOpenAIQuotaReply) (*OpenAIQuotaUsage, error) {
	if reply.Windows == nil {
		return nil, vm2apiQuotaResponseError()
	}
	now := time.Now()
	if reply.FetchedAt != "" {
		parsed, err := time.Parse(time.RFC3339Nano, reply.FetchedAt)
		if err != nil {
			return nil, vm2apiQuotaResponseError()
		}
		now = parsed
	}
	usage := &OpenAIQuotaUsage{PlanType: reply.PlanType, Email: reply.Email,
		RateLimitResetCredits: reply.ResetCredits, FetchedAt: now.Unix()}
	limits := &OpenAIRateLimit{Allowed: true}
	for _, raw := range reply.Windows {
		if raw.ID != "5h" && raw.ID != "7d" {
			continue
		}
		window, err := vm2apiOpenAIWindow(raw, now)
		if err != nil {
			return nil, err
		}
		if raw.ID == "5h" {
			limits.PrimaryWindow = window
		} else {
			limits.SecondaryWindow = window
		}
		if window != nil && window.UsedPercent >= 100 {
			limits.Allowed, limits.LimitReached = false, true
		}
	}
	if limits.PrimaryWindow != nil || limits.SecondaryWindow != nil {
		usage.RateLimit = limits
	}
	return usage, nil
}

func vm2apiOpenAIWindow(raw vm2apiQuotaWindow, now time.Time) (*OpenAIRateLimitWindow, error) {
	if raw.UsedPercent == nil {
		return nil, nil
	}
	if math.IsNaN(*raw.UsedPercent) || math.IsInf(*raw.UsedPercent, 0) || *raw.UsedPercent < 0 || *raw.UsedPercent > 100 {
		return nil, vm2apiQuotaResponseError()
	}
	window := &OpenAIRateLimitWindow{UsedPercent: *raw.UsedPercent}
	if raw.WindowMinutes != nil {
		if *raw.WindowMinutes < 0 || *raw.WindowMinutes > math.MaxInt64/60 {
			return nil, vm2apiQuotaResponseError()
		}
		window.LimitWindowSeconds = *raw.WindowMinutes * 60
	}
	if raw.ResetAfterSeconds != nil {
		window.ResetAfterSeconds = *raw.ResetAfterSeconds
		if window.ResetAfterSeconds < 0 {
			window.ResetAfterSeconds = 0
		}
	}
	if raw.ResetAt != "" {
		reset, err := time.Parse(time.RFC3339Nano, raw.ResetAt)
		if err != nil {
			return nil, vm2apiQuotaResponseError()
		}
		window.ResetAt = reset.Unix()
		window.ResetAfterSeconds = reset.Unix() - now.Unix()
		if window.ResetAfterSeconds < 0 {
			window.ResetAfterSeconds = 0
		}
	} else if raw.ResetAfterSeconds != nil {
		window.ResetAt = now.Unix() + window.ResetAfterSeconds
	}
	return window, nil
}

func (s *VM2APIService) ResetOpenAIQuota(ctx context.Context, account *Account) (*OpenAIQuotaResetResult, error) {
	session, err := s.cpsQuotaSession(ctx, account)
	if err != nil {
		return nil, err
	}
	if session != nil {
		return s.cpsResetOpenAIQuota(ctx, account, session)
	}
	client, id, err := s.quotaAccountClient(ctx, account, PlatformOpenAI, true)
	if err != nil {
		return nil, err
	}
	redeemID, err := openAIQuotaResetRequestID(ctx, account.ID)
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	headers := http.Header{"Idempotency-Key": []string{redeemID}}
	if err = client.callHeaders(ctx, http.MethodPost, "/vms/"+url.PathEscape(id)+"/openai-quota/reset", map[string]any{"redeem_request_id": redeemID}, &raw, headers); err != nil {
		var transport *vm2apiTransportError
		var remote *vm2apiHTTPError
		if errors.As(err, &transport) && transport.Unsent || errors.As(err, &remote) && remote.Status < 500 {
			return nil, err
		}
		return nil, ErrOpenAIQuotaResetUnconfirmed
	}
	return vm2apiOpenAIResetResult(raw)
}

func vm2apiOpenAIResetResult(raw json.RawMessage) (*OpenAIQuotaResetResult, error) {
	var status struct {
		Code         string          `json:"code"`
		Outcome      string          `json:"outcome"`
		WindowsReset json.RawMessage `json:"windows_reset"`
	}
	if json.Unmarshal(raw, &status) != nil || status.Outcome == "unknown" || status.Code != "ok" && status.Code != "success" {
		return nil, ErrOpenAIQuotaResetUnconfirmed
	}
	result := &OpenAIQuotaResetResult{Code: status.Code}
	_ = json.Unmarshal(status.WindowsReset, &result.WindowsReset)
	result.WindowsReset = max(0, result.WindowsReset)
	var reply vm2apiOpenAIQuotaReply
	if json.Unmarshal(raw, &reply) != nil {
		result.PostResetQuotaKnown = true
		return result, nil
	}
	result.PostResetQuotaKnown = reply.Windows != nil || reply.Warning != ""
	if reply.Windows != nil && reply.Warning != OpenAIQuotaResetWarningCacheRefreshFailed {
		result.PostResetQuota, _ = vm2apiOpenAIUsage(&reply)
	}
	return result, nil
}

func (s *VM2APIService) QueryClaudeResetCredits(ctx context.Context, account *Account) (*ClaudeResetCredits, error) {
	client, id, err := s.quotaAccountClient(ctx, account, PlatformAnthropic, false)
	if err != nil {
		return nil, err
	}
	var reply struct {
		Credits *ClaudeResetCredits `json:"claude_reset_credits"`
	}
	if err = client.call(ctx, http.MethodPost, "/vms/"+url.PathEscape(id)+"/claude-reset/query", map[string]any{}, &reply); err != nil {
		return nil, err
	}
	if reply.Credits == nil {
		return nil, vm2apiQuotaResponseError()
	}
	return reply.Credits, nil
}

func (s *VM2APIService) RedeemClaudeResetCredit(ctx context.Context, account *Account, key string) (*ClaudeResetOutcome, error) {
	normalized, err := NormalizeIdempotencyKey(key)
	if err != nil {
		return nil, err
	}
	if normalized == "" {
		return nil, ErrIdempotencyKeyRequired
	}
	client, id, err := s.quotaAccountClient(ctx, account, PlatformAnthropic, true)
	if err != nil {
		return nil, err
	}
	var reply struct {
		ClaudeResetOutcome
		Credits *ClaudeResetCredits `json:"claude_reset_credits"`
	}
	headers := http.Header{"Idempotency-Key": []string{normalized}}
	if err = client.callHeaders(ctx, http.MethodPost, "/vms/"+url.PathEscape(id)+"/claude-reset/redeem", map[string]any{}, &reply, headers); err != nil {
		return nil, err
	}
	if !claudeResetKnownReasons[reply.Reason] {
		reply.Reason = ""
	}
	cleared := reply.Cleared[:0]
	for _, window := range reply.Cleared {
		if claudeResetKnownWindows[window] {
			cleared = append(cleared, window)
		}
	}
	reply.Cleared, reply.ClaudeResetOutcome.Credits = cleared, reply.Credits
	switch reply.Outcome {
	case ClaudeResetOutcomeReset, ClaudeResetOutcomeAlreadyUsed, ClaudeResetOutcomeNotLimited,
		ClaudeResetOutcomeCooldown, ClaudeResetOutcomeIneligible, ClaudeResetOutcomeUnknown:
		return &reply.ClaudeResetOutcome, nil
	default:
		return nil, vm2apiQuotaResponseError()
	}
}

func vm2apiQuotaResponseError() error {
	return infraerrors.New(http.StatusBadGateway, "VM2API_QUOTA_RESPONSE_INVALID", "VM 额度接口返回不兼容响应")
}
