package service

import (
	"bytes"
	"context"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/gin-gonic/gin"
)

func (a *Account) IsAnthropicPayloadPassthroughEnabled() bool {
	if a == nil || !a.IsAnthropicAPIKeyPassthroughEnabled() || a.IsVM2APIExecution() {
		return false
	}
	enabled, _ := a.Extra["anthropic_payload_passthrough"].(bool)
	return enabled
}

func (s *GatewayService) ResolveAnthropicMessagesPassthrough(_ context.Context, account *Account, _ string) (bool, error) {
	return account.IsAnthropicPayloadPassthroughEnabled(), nil
}

func (s *GatewayService) MessagesAdmissionWithoutPings(ctx context.Context, groupID *int64, _ string) bool {
	if s == nil || s.accountRepo == nil || groupID == nil {
		return false
	}
	group, _ := ctx.Value(ctxkey.Group).(*Group)
	if group == nil || group.ID != *groupID || group.Platform != PlatformAnthropic {
		return false
	}
	accounts, _, err := s.listSchedulableAccounts(ctx, groupID, PlatformAnthropic, false)
	if err != nil || len(accounts) == 0 {
		return false
	}
	for i := range accounts {
		if !accounts[i].IsAnthropicPayloadPassthroughEnabled() {
			return false
		}
	}
	return true
}

func (s *GatewayService) validateAnthropicPayloadPolicies(ctx context.Context, c *gin.Context, account *Account, parsed *ParsedRequest) error {
	conflict := errors.New("Anthropic payload passthrough conflicts with an enforced body rewrite policy")
	if account.GetMappedModel(parsed.Model) != parsed.Model || account.IsAnthropicStripClaudeCodeIdentityEnabled() ||
		account.ProbePenaltyMinimum() > 0 {
		return conflict
	}
	if enabled, _ := account.Extra[claudeToolRecoveryExtra].(bool); enabled {
		return conflict
	}
	if _, enabled := account.GetRequestCacheTTLOverrideTarget(); enabled {
		return conflict
	}
	prepared, err := prepareClaudeMessagesRequest(account, parsed, parsed.Model)
	if err != nil {
		return err
	}
	if !bytes.Equal(prepared.Body.Bytes(), parsed.Body.Bytes()) || s.shouldEmulateWebSearch(ctx, account, parsed.GroupID, parsed.Body.Bytes()) {
		return conflict
	}
	body := parsed.Body.Bytes()
	if !bytes.Equal(stripDeferredToolCacheControl(body), body) ||
		!bytes.Equal(clampOllamaCloudAnthropicMessagesMaxTokens(account, getAnthropicGatewayBaseURL(account), body), body) {
		return conflict
	}
	clientBeta := ""
	if c != nil {
		clientBeta = c.GetHeader("anthropic-beta")
	}
	if beta, ok := account.HeaderOverrideValue("anthropic-beta"); ok {
		clientBeta = beta
	}
	if _, changed := sanitizeAnthropicBodyForBetaTokens(body, clientBeta); changed {
		return conflict
	}
	if c != nil {
		policy := s.evaluateBetaPolicy(ctx, c.GetHeader("anthropic-beta"), account, parsed.Model)
		if policy.blockErr != nil {
			return policy.blockErr
		}
		for token := range policy.filterSet {
			if containsBetaToken(c.GetHeader("anthropic-beta"), token) {
				return conflict
			}
		}
	}
	return nil
}
