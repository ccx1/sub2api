package service

import (
	"context"
	"encoding/hex"
	"errors"
	"time"
)

type openAIInitialOwnerUnavailableError struct{ cause error }

func (e *openAIInitialOwnerUnavailableError) Error() string { return e.cause.Error() }
func (e *openAIInitialOwnerUnavailableError) Unwrap() error { return e.cause }
func OpenAIWSInitialOwnerCanRebuild(err error) bool {
	var unavailable *openAIInitialOwnerUnavailableError
	return errors.As(err, &unavailable)
}

func (s *defaultOpenAIAccountScheduler) checkOpenAIAgentRecoveryCooldown(ctx context.Context, req OpenAIAccountScheduleRequest, recovery *openAIAgentRecoveryRequest) error {
	if !recovery.ownerBindingRequired() || s.service.accountRepo == nil {
		return nil
	}
	account, err := s.service.accountRepo.GetByID(ctx, recovery.owner.accountID)
	if err != nil || account == nil || !account.IsActive() || !account.Schedulable {
		return openAIAgentRecoveryError("owner_unavailable")
	}
	if _, excluded := req.ExcludedIDs[account.ID]; excluded {
		return openAIAgentRecoveryError("owner_unavailable")
	}
	if err := s.service.checkOpenAIAgentRecoveryAccount(ctx, account); err != nil {
		return err
	}
	now := time.Now()
	retryAt, reason := time.Time{}, "owner_rate_limited"
	if account.RateLimitResetAt != nil && account.RateLimitResetAt.After(now) {
		retryAt = *account.RateLimitResetAt
	}
	if account.OverloadUntil != nil && account.OverloadUntil.After(now) && account.OverloadUntil.After(retryAt) {
		retryAt, reason = *account.OverloadUntil, "owner_overloaded"
	}
	if retryAt.IsZero() {
		return nil
	}
	// 仅隔离已观察到的限流时间检查其余准入条件，不写入或恢复账号。
	probe := *account
	probe.RateLimitResetAt, probe.OverloadUntil = nil, nil
	if compatible, _ := s.isAccountRequestCompatibleReason(ctx, &probe, req); !compatible || !s.isAccountTransportCompatible(&probe, req.RequiredTransport, req.RequestedModel) {
		return openAIAgentRecoveryError("owner_unavailable")
	}
	ttl := time.Until(retryAt) + s.service.openAIWSSessionStickyTTL()
	storeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if req.PreviousResponseID != "" {
		if recovery.userID > 0 {
			store, ok := s.service.getOpenAIWSStateStore().(OpenAIHTTPResponseOwnerRetentionStore)
			if !ok {
				return openAIAgentRecoveryError("store_unavailable")
			}
			retained, err := store.RefreshHTTPResponseOwner(storeCtx, derefGroupID(req.GroupID), req.PreviousResponseID, recovery.userID, recovery.keyID, ttl)
			if err != nil {
				return openAIAgentRecoveryError("store_unavailable")
			}
			if !retained {
				return openAIAgentRecoveryError("owner_unavailable")
			}
		}
		store, ok := s.service.getOpenAIWSStateStore().(OpenAIWSResponseAccountRetentionStore)
		if !ok {
			return openAIAgentRecoveryError("store_unavailable")
		}
		retained, err := store.RefreshResponseAccount(storeCtx, derefGroupID(req.GroupID), req.PreviousResponseID, account.ID, ttl)
		if err != nil {
			return openAIAgentRecoveryError("store_unavailable")
		}
		if !retained {
			return openAIAgentRecoveryError("owner_unavailable")
		}
	}
	if err := s.service.retainOpenAIAgentRecovery(storeCtx, recovery, ttl); err != nil {
		return err
	}
	refusal := &OpenAIAgentRecoveryError{Reason: reason, RetryAt: retryAt}
	if req.RequiredTransport == OpenAIUpstreamTransportResponsesWebsocketV2Ingress {
		return &openAIInitialOwnerUnavailableError{cause: refusal}
	}
	return refusal
}

func (s *OpenAIGatewayService) retainOpenAIAgentRecovery(ctx context.Context, request *openAIAgentRecoveryRequest, ttl time.Duration) error {
	if _, shared := s.cache.(OpenAIAgentRecoveryCache); shared {
		cache, ok := s.cache.(OpenAIAgentRecoveryRetentionCache)
		if !ok {
			return openAIAgentRecoveryError("store_unavailable")
		}
		for key := range request.known {
			retained, err := cache.RefreshOpenAIAgentRecovery(ctx, hex.EncodeToString(key[:]), encodeOpenAIAgentRecoveryBinding(*request.owner), ttl)
			if err != nil {
				return openAIAgentRecoveryError("store_unavailable")
			}
			if !retained {
				return openAIAgentRecoveryError("owner_unavailable")
			}
		}
		return nil
	}
	state := &s.agentMessageRecovery
	state.mu.Lock()
	defer state.mu.Unlock()
	now, until := time.Now(), time.Now().Add(ttl)
	for key := range request.known {
		binding, found := state.bindings[key]
		if !found || !binding.expiresAt.After(now) || binding.conflicted || binding.failed || binding.pending != "" || !sameOpenAIAgentRecoveryRoute(binding, *request.owner) {
			return openAIAgentRecoveryError("owner_unavailable")
		}
	}
	for key := range request.known {
		binding := state.bindings[key]
		if until.After(binding.expiresAt) {
			binding.expiresAt = until
			state.bindings[key] = binding
		}
	}
	return nil
}
