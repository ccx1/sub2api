package service

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/httpclient"
)

type batchImageOutboundKey struct{}
type batchImageSubmitGuardKey struct{}

type batchImageExclusiveRecoveryReader interface {
	BatchImageExclusiveRecoveryAllowed(context.Context, *BatchImageJob) (bool, error)
}

func batchImageExclusiveStateActive(state *ExclusiveAccountState) bool {
	return state != nil && state.Selected && state.Active && state.Usable && state.OwnerActive &&
		!state.AdminDisabled && !state.Deleted && state.RevokedAt == nil &&
		state.ExpiresAt != nil && time.Now().Before(*state.ExpiresAt)
}

func batchImageExclusiveGrantMatches(job *BatchImageJob, state *ExclusiveAccountState) bool {
	return job != nil && batchImageExclusiveStateActive(state) &&
		state.OwnerUserID == job.UserID && state.EventID == job.ExclusiveEventID &&
		state.Version == job.ExclusiveGrantVersion && state.GroupID == job.ExclusiveGroupID &&
		state.WithProxy == job.ExclusiveWithProxy && state.UpstreamIdentity != "" && state.UpstreamIdentity == job.ExclusiveIdentity
}

func (s *BatchImagePublicService) checkExclusiveKey(ctx context.Context, owner BatchImageOwner) (*APIKey, error) {
	if s.APIKeyRepo == nil {
		return nil, ErrBillingServiceUnavailable
	}
	key, err := s.APIKeyRepo.GetByID(ctx, owner.APIKeyID)
	if err != nil {
		return nil, err
	}
	if key == nil || key.UserID != owner.UserID || key.GroupID == nil || owner.GroupID == nil || *key.GroupID != *owner.GroupID {
		return nil, ErrBatchImageExclusiveAuthorization
	}
	if key.IsExpired() {
		return nil, ErrAPIKeyExpired
	}
	if key.IsQuotaExhausted() || key.Status == StatusAPIKeyQuotaExhausted {
		return nil, ErrAPIKeyQuotaExhausted
	}
	if !key.IsActive() {
		return nil, ErrBatchImageExclusiveAuthorization
	}
	if key.HasRateLimits() {
		data, err := s.APIKeyRepo.GetRateLimitData(ctx, key.ID)
		if err != nil || data == nil {
			return nil, ErrBillingServiceUnavailable
		}
		if key.RateLimit5h > 0 && data.EffectiveUsage5h() >= key.RateLimit5h {
			return nil, ErrAPIKeyRateLimit5hExceeded
		}
		if key.RateLimit1d > 0 && data.EffectiveUsage1d() >= key.RateLimit1d {
			return nil, ErrAPIKeyRateLimit1dExceeded
		}
		if key.RateLimit7d > 0 && data.EffectiveUsage7d() >= key.RateLimit7d {
			return nil, ErrAPIKeyRateLimit7dExceeded
		}
	}
	return key, nil
}

func (s *BatchImagePublicService) exclusiveSubmitContext(ctx context.Context, owner BatchImageOwner, job *BatchImageJob) context.Context {
	if !batchImageJobUsesExclusiveBilling(job) {
		return ctx
	}
	guard := func(ctx context.Context) error {
		latest, err := s.AccountRepo.GetByID(ctx, *job.AccountID)
		if err != nil || latest == nil || !latest.IsSchedulable() {
			return ErrBatchImageExclusiveAuthorization
		}
		snapshot, err := s.resolveExclusiveSnapshot(ctx, owner, latest)
		if err != nil || snapshot.ExclusiveEventID != job.ExclusiveEventID || snapshot.ExclusiveGrantVersion != job.ExclusiveGrantVersion ||
			snapshot.ExclusiveGroupID != job.ExclusiveGroupID || snapshot.ExclusiveIdentity != job.ExclusiveIdentity {
			return ErrBatchImageExclusiveAuthorization
		}
		_, err = s.checkExclusiveKey(ctx, owner)
		return err
	}
	return context.WithValue(ctx, batchImageSubmitGuardKey{}, guard)
}

func batchImageCheckSubmitGuard(ctx context.Context, job *BatchImageJob) error {
	if !batchImageJobUsesExclusiveBilling(job) {
		return nil
	}
	guard, _ := ctx.Value(batchImageSubmitGuardKey{}).(func(context.Context) error)
	if guard == nil {
		return ErrBatchImageExclusiveAuthorization
	}
	return guard(ctx)
}

// 异步后续只允许访问已提交任务的资源，不以新权益替换原提交权益。
func batchImagePrepareOutbound(ctx context.Context, job *BatchImageJob, account *Account, source any) (context.Context, *Account, error) {
	if !batchImageJobUsesExclusiveBilling(job) {
		return ctx, account, nil
	}
	reader, ok := source.(BatchImageExclusiveStateLookup)
	if !ok || account == nil || job.AccountID == nil || account.ID != *job.AccountID {
		return ctx, nil, ErrBatchImageExclusiveAuthorization
	}
	state, err := reader.ExclusiveAccountState(ctx, account.ID)
	if err != nil || state == nil || state.OwnerUserID != job.UserID ||
		job.ExclusiveIdentity == "" || state.UpstreamIdentity != job.ExclusiveIdentity {
		return ctx, nil, ErrBatchImageExclusiveAuthorization
	}
	// A reactivation may keep the upstream identity while changing the proxy
	// entitlement. Never let an old asynchronous task borrow the new grant's
	// proxy permission; cleanup is allowed only when this snapshot still agrees.
	if state.WithProxy != job.ExclusiveWithProxy {
		return ctx, nil, ErrBatchImageExclusiveAuthorization
	}
	if resolver, ok := source.(*BatchImageAccountRepositoryResolver); ok {
		source = resolver.Repo
	}
	if !batchImageExclusiveGrantMatches(job, state) {
		recovery, ok := source.(batchImageExclusiveRecoveryReader)
		if !ok || strings.TrimSpace(batchImageDerefString(job.ProviderJobName)) == "" {
			return ctx, nil, ErrBatchImageExclusiveAuthorization
		}
		allowed, err := recovery.BatchImageExclusiveRecoveryAllowed(ctx, job)
		if err != nil || !allowed {
			return ctx, nil, ErrBatchImageExclusiveAuthorization
		}
	}
	copy := *account
	if !job.ExclusiveWithProxy && (copy.IsRandomProxy() || !state.ProxyAllowed) {
		return ctx, nil, ErrBatchImageExclusiveAuthorization
	}
	if err := ResolveRandomProxyFromSource(ctx, &copy, source); err != nil {
		_ = DisableRandomProxyAccountOnUnavailable(ctx, &copy, source, err)
		return ctx, nil, err
	}
	if copy.Proxy == nil || !copy.Proxy.IsActive() || copy.Proxy.IsExpired(time.Now()) {
		return ctx, nil, ErrRandomProxyUnavailable
	}
	client, err := httpclient.GetClient(httpclient.Options{ProxyURL: copy.Proxy.URL(), ResponseHeaderTimeout: 60 * time.Second})
	if err != nil {
		return ctx, nil, err
	}
	ctx = WithRegionalEgressBypassForAccount(ctx, &copy)
	return context.WithValue(ctx, batchImageOutboundKey{}, client), &copy, nil
}

func batchImageHTTPDo(fallback *http.Client, req *http.Request) (*http.Response, error) {
	if client, ok := req.Context().Value(batchImageOutboundKey{}).(*http.Client); ok && client != nil {
		return client.Do(req)
	}
	if fallback == nil {
		return nil, errors.New("batch image HTTP client is unavailable")
	}
	return fallback.Do(req)
}
