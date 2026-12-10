package service

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// 只对本次已使用的凭据快照应用健康变化，不建立新的恢复状态机。
type OpenAICredentialHealthMutation struct {
	Permanent bool
	Cooldown  time.Duration
	Message   string
}

type OpenAICredentialHealthRepository interface {
	SetOpenAICredentialHealthIfUnchanged(context.Context, *Account, OpenAICredentialHealthMutation) (bool, error)
}

type OpenAICredentialCooldownRecoveryRepository interface {
	ClearOpenAICredentialCooldownIfUnchanged(context.Context, *Account) (bool, error)
}

func (s *RateLimitService) handleOpenAICredentialHealth(ctx context.Context, account *Account, headers http.Header, body []byte) (bool, bool) {
	if account == nil || !account.IsOpenAI() || !isOpenAIExplicitAccountCredential401(http.StatusUnauthorized, headers, body) {
		return false, false
	}
	account = openAICredentialHealthAccount(ctx, account)
	if account == nil {
		return true, false
	}
	if account.IsPoolMode() && !account.IsCustomErrorCodesEnabled() || !account.ShouldHandleErrorCode(http.StatusUnauthorized) {
		return false, false
	}
	repo, supported := s.accountRepo.(OpenAICredentialHealthRepository)
	if !supported {
		return true, false
	}
	code := strings.ToLower(strings.TrimSpace(extractUpstreamErrorCode(body)))
	explicitRejected := code == "invalid_credentials" || code == "credential_invalid" || code == "invalid_api_key" || code == "api_key_disabled"
	mutation := OpenAICredentialHealthMutation{Permanent: true, Message: "Authentication failed (401): account credentials rejected"}
	if code == "token_revoked" || code == "token_invalidated" {
		mutation.Message = "Token revoked (401): account authentication permanently revoked"
	} else if !explicitRejected && account.IsOpenAIOAuth() && strings.TrimSpace(account.GetCredential("refresh_token")) != "" {
		minutes := 10
		if s.cfg != nil && s.cfg.RateLimit.OAuth401CooldownMinutes > 0 {
			minutes = s.cfg.RateLimit.OAuth401CooldownMinutes
		}
		mutation.Permanent, mutation.Cooldown = false, time.Duration(minutes)*time.Minute
		mutation.Message = "Authentication failed (401): invalid or expired credentials"
	}
	stateCtx, cancel := openAIAccountStateContext(ctx)
	defer cancel()
	applied, err := repo.SetOpenAICredentialHealthIfUnchanged(stateCtx, account, mutation)
	if err != nil {
		slog.Warn("openai_credential_health_write_failed", "account_id", account.ID, "error", err)
		if gateway, ok := s.runtimeBlocker.(*OpenAIGatewayService); ok && gateway != nil {
			gateway.blockOpenAICredentialSnapshot(account, mutation.Cooldown)
		}
		if !mutation.Permanent && s.tokenCacheInvalidator != nil {
			_ = s.tokenCacheInvalidator.InvalidateToken(stateCtx, account)
		}
		return true, false
	}
	if !applied {
		return true, false
	}
	until := time.Time{}
	if !mutation.Permanent {
		until = time.Now().Add(mutation.Cooldown)
	}
	s.notifyAccountSchedulingBlocked(account, until, "credential_401")
	if !mutation.Permanent && s.tokenCacheInvalidator != nil {
		_ = s.tokenCacheInvalidator.InvalidateToken(stateCtx, account)
	}
	return true, true
}
