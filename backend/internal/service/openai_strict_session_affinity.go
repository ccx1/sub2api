package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

func (s *OpenAIGatewayService) strictOpenAISessionAffinity(groupID *int64, platform string, imageCapability OpenAIImagesCapability) bool {
	if s == nil || s.cfg == nil || groupID == nil || (platform != PlatformOpenAI && platform != PlatformQwen) || imageCapability != "" {
		return false
	}
	for _, id := range s.cfg.Gateway.OpenAIScheduler.StrictSessionAffinityGroupIDs {
		if id == *groupID {
			return true
		}
	}
	return false
}

func strictSessionUnavailable(reason string) error {
	return fmt.Errorf("%w: strict session affinity %s", ErrNoAvailableAccounts, reason)
}

func (s *defaultOpenAIAccountScheduler) prepareStrictSessionRequest(ctx context.Context, req OpenAIAccountScheduleRequest) (context.Context, OpenAIAccountScheduleRequest, error) {
	ownerID := int64(0)
	if req.Platform == PlatformQwen && strings.TrimSpace(req.PreviousResponseID) != "" {
		store := s.service.getOpenAIWSStateStore()
		if store == nil {
			return ctx, req, strictSessionUnavailable("response ownership is unavailable")
		}
		var err error
		ownerID, err = store.GetResponseAccount(ctx, derefGroupID(req.GroupID), req.PreviousResponseID)
		if err != nil || ownerID <= 0 {
			return ctx, req, strictSessionUnavailable("response ownership is unknown")
		}
		if strings.TrimSpace(req.SessionHash) == "" {
			req.SessionHash = "qwen-response:" + DeriveSessionHashFromSeed(req.PreviousResponseID)
		}
	}
	known := req.StickyAccountID > 0
	if !known && strings.TrimSpace(req.SessionHash) != "" && s.service.cache != nil {
		accountID, err := s.service.getStickySessionAccountID(ctx, req.GroupID, req.SessionHash)
		known = err == nil || errors.Is(err, ErrStickySessionNotFound)
		if err == nil {
			req.StickyAccountID = accountID
		}
	}
	ctx = withOpenAIStickyBindingSnapshot(ctx, req.GroupID, req.SessionHash, req.StickyAccountID, known)
	req.StrictSessionAffinity = ownerID > 0 || s.service.strictOpenAISessionAffinity(req.GroupID, req.Platform, req.RequiredImageCapability)
	if ownerID > 0 {
		if req.StickyAccountID > 0 && req.StickyAccountID != ownerID {
			return ctx, req, strictSessionUnavailable("response ownership conflicts with the session")
		}
		req.StickyAccountID = ownerID
	}
	if req.Platform == PlatformQwen && req.StickyAccountID > 0 && req.RequiredImageCapability == "" {
		owner, err := s.service.accountRepo.GetByID(ctx, req.StickyAccountID)
		if err != nil || owner == nil || ownerID > 0 && !owner.QwenSessionCacheEnabled() {
			return ctx, req, strictSessionUnavailable("Qwen session owner is unavailable")
		}
		req.StrictSessionAffinity = req.StrictSessionAffinity || owner.QwenStrictSessionAffinity()
	}
	return ctx, req, nil
}

func (s *defaultOpenAIAccountScheduler) selectStrictSessionAccount(ctx context.Context, req OpenAIAccountScheduleRequest) (*AccountSelectionResult, OpenAIAccountScheduleDecision, error) {
	decision := OpenAIAccountScheduleDecision{}
	if strings.TrimSpace(req.SessionHash) == "" || s.service.cache == nil {
		return nil, decision, strictSessionUnavailable("requires a session identity and shared cache")
	}
	ownerID := req.StickyAccountID
	if req.GuardianParentAccountID > 0 {
		if ownerID > 0 && ownerID != req.GuardianParentAccountID {
			return nil, decision, strictSessionUnavailable("task ownership conflicts with the session")
		}
		ownerID = req.GuardianParentAccountID
	}
	if _, excluded := req.ExcludedIDs[ownerID]; excluded || ownerID == 0 && len(req.ExcludedIDs) > 0 {
		return nil, decision, strictSessionUnavailable("owner failed; cross-account failover is disabled")
	}
	req.StickyWeighted, req.DisableStickyEscape, req.PreserveStickyBinding = false, true, true
	req.PreviousResponseCanMove, req.StickyAccountID = false, ownerID
	var selection *AccountSelectionResult
	var err error
	if ownerID > 0 {
		selection, _, err = s.selectBySessionHash(ctx, req)
		decision.Layer, decision.StickySessionHit = openAIAccountScheduleLayerSessionSticky, true
	} else {
		selection, decision.CandidateCount, decision.TopK, decision.LoadSkew, err = s.selectByLoadBalance(ctx, req)
		decision.Layer = openAIAccountScheduleLayerLoadBalance
	}
	if err != nil {
		return nil, decision, err
	}
	if selection == nil || selection.Account == nil {
		return nil, decision, strictSessionUnavailable("owner is unavailable")
	}
	if err := s.service.claimStrictSessionAccount(ctx, req, selection.Account.ID); err != nil {
		if selection.ReleaseFunc != nil {
			selection.ReleaseFunc()
		}
		return nil, OpenAIAccountScheduleDecision{}, err
	}
	decision.SelectedAccountID, decision.SelectedAccountType = selection.Account.ID, selection.Account.Type
	return selection, decision, nil
}

func (s *OpenAIGatewayService) claimStrictSessionAccount(ctx context.Context, req OpenAIAccountScheduleRequest, accountID int64) error {
	if strings.TrimSpace(req.SessionHash) == "" || s.cache == nil {
		return strictSessionUnavailable("requires a session identity and shared cache")
	}
	if err := s.setStickySessionAccountIDIfUnchanged(ctx, req.GroupID, req.SessionHash, accountID, s.openAIWSSessionStickyTTL()); err != nil {
		return strictSessionUnavailable(err.Error())
	}
	return nil
}
