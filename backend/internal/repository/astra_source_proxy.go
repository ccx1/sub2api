package repository

import (
	"context"
	"slices"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

var _ service.AstraSourceProxyResolver = (*accountRepository)(nil)

func (r *accountRepository) SelectAstraSourceProxy(ctx context.Context, request service.AstraSourceProxyRequest) (*service.AstraSourceProxyLease, error) {
	state, err := r.astraSourceProxySnapshot(ctx, request.SourceAccountID)
	if err != nil {
		return nil, err
	}
	if len(state.eligible) == 0 {
		return r.astraEmptySourceProxy(ctx, state, request)
	}
	if err := state.filterCooling(ctx); err != nil {
		return nil, err
	}
	candidates := make([]proxyPoolCandidate, 0, len(state.available))
	for _, candidate := range state.available {
		lease := state.lease(candidate.proxy)
		if slices.Contains(request.ExcludeProxyIDs, candidate.proxy.ID) || slices.Contains(request.ExcludeExitIdentities, lease.ExitIdentity) || slices.Contains(request.ExcludeIdentities, lease.Identity) {
			continue
		}
		candidates = append(candidates, candidate)
	}
	if len(candidates) == 0 {
		if len(state.available) > 0 {
			return nil, service.ErrAstraProxyExhausted
		}
		return nil, service.ErrAstraProxyUnavailable
	}
	proxy, err := state.reserve(ctx, candidates, state.source.ID)
	if err != nil {
		return nil, err
	}
	if proxy == nil {
		return nil, service.ErrAstraProxyUnavailable
	}
	return state.lease(proxy), nil
}

func (r *accountRepository) astraEmptySourceProxy(ctx context.Context, state *astraSourceProxySnapshot, request service.AstraSourceProxyRequest) (*service.AstraSourceProxyLease, error) {
	policy := state.source.RandomProxyEmptyPoolPolicy()
	if policy == service.RandomProxyEmptyPoolPolicyDirect {
		lease := state.lease(nil)
		if slices.Contains(request.ExcludeExitIdentities, lease.ExitIdentity) || slices.Contains(request.ExcludeIdentities, lease.Identity) {
			return nil, service.ErrAstraProxyExhausted
		}
		return lease, nil
	}
	cause := &service.RandomProxyUnavailableError{Policy: policy}
	if err := service.DisableRandomProxyAccountOnUnavailable(ctx, state.source, r, cause); err != nil {
		return nil, err
	}
	return nil, cause
}

func (r *accountRepository) ValidateAstraSourceProxy(ctx context.Context, lease *service.AstraSourceProxyLease, borrowerAccountID int64) error {
	if lease == nil || lease.SourceAccountID <= 0 || lease.Identity == "" || !time.Now().Before(lease.ExpiresAt) || borrowerAccountID < 0 {
		return service.ErrAstraProxyLeaseChanged
	}
	state, err := r.astraSourceProxySnapshot(ctx, lease.SourceAccountID)
	if err != nil {
		return err
	}
	if lease.PolicyIdentity != state.policyIdentity {
		return service.ErrAstraProxyLeaseChanged
	}
	if borrowerAccountID > 0 && borrowerAccountID != state.source.ID {
		if _, err := r.astraProxyAccount(ctx, borrowerAccountID, false); err != nil {
			return err
		}
	}
	if lease.Proxy == nil {
		if state.source.RandomProxyEmptyPoolPolicy() != service.RandomProxyEmptyPoolPolicyDirect || len(state.eligible) != 0 || lease.Identity != state.lease(nil).Identity || lease.ExitIdentity != "direct" {
			return service.ErrAstraProxyLeaseChanged
		}
		return nil
	}
	candidate, ok := state.matchLease(lease)
	if !ok {
		return service.ErrAstraProxyLeaseChanged
	}
	cooling, err := state.proxyCooling(ctx, candidate.proxy)
	if err != nil {
		return err
	}
	if cooling {
		return service.ErrAstraProxyLeaseChanged
	}
	if borrowerAccountID == 0 {
		return nil
	}
	if borrowerAccountID != state.source.ID {
		cooling, err = state.accountCooling(ctx, borrowerAccountID, candidate.proxy.ID)
		if err != nil {
			return err
		}
		if cooling {
			return service.ErrAstraProxyUnavailable
		}
	}
	proxy, err := state.reserve(ctx, []proxyPoolCandidate{candidate}, borrowerAccountID)
	if err != nil {
		return err
	}
	if proxy == nil {
		return service.ErrAstraProxyUnavailable
	}
	return nil
}

func (s *astraSourceProxySnapshot) matchLease(lease *service.AstraSourceProxyLease) (proxyPoolCandidate, bool) {
	for _, candidate := range s.eligible {
		if candidate.proxy.ID != lease.Proxy.ID {
			continue
		}
		current := s.lease(candidate.proxy)
		if current.Identity == lease.Identity && current.ExitIdentity == lease.ExitIdentity && current.URL() == lease.URL() && current.ID == lease.ID {
			return candidate, true
		}
	}
	return proxyPoolCandidate{}, false
}

func (s *astraSourceProxySnapshot) reserve(ctx context.Context, candidates []proxyPoolCandidate, accountID int64) (*service.Proxy, error) {
	selection := s.selection
	selection.AccountID = accountID
	// 候选已在来源完整集合上核定地区层级；截成一个出口不能产生新的地区回退授权。
	selection.CountryCode, selection.FallbackCountryCode, selection.AllowCountryFallback = "", "", false
	proxy, err := s.allocator.reserve(ctx, candidates, selection, s.limit)
	if proxy != nil {
		proxy.RegionFallback = s.regionFallback
	}
	return proxy, err
}
