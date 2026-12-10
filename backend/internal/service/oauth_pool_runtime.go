package service

import (
	"context"
	"errors"
	"time"
)

func (s *AccountOpsService) GetOAuthPoolPolicy(ctx context.Context) (OAuthPoolPolicyConfig, *OAuthPoolState, error) {
	if repo, ok := s.accounts.(OAuthPolicyRepository); ok {
		return repo.GetOAuthPoolPolicy(ctx)
	}
	return DefaultOAuthPoolPolicyConfig(), nil, errors.New("OAuth policy repository unavailable")
}
func (s *AccountOpsService) SaveOAuthPoolPolicy(ctx context.Context, c OAuthPoolPolicyConfig) (OAuthPoolPolicyConfig, error) {
	if err := c.Validate(); err != nil {
		return c, err
	}
	if repo, ok := s.accounts.(OAuthPolicyRepository); ok {
		return repo.SaveOAuthPoolPolicy(ctx, c)
	}
	return c, errors.New("OAuth policy repository unavailable")
}
func (s *AccountOpsService) runOAuthPoolPolicy(ctx context.Context) {
	repo, ok := s.accounts.(OAuthPolicyRepository)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	c, _, err := repo.GetOAuthPoolPolicy(ctx)
	if err != nil || !c.Enabled {
		return
	}
	accounts, err := s.accounts.ListAllWithFilters(ctx, PlatformOpenAI, AccountTypeOAuth, "", "", 0, "")
	o := OAuthPoolObservation{At: time.Now().UTC(), InventoryOK: err == nil}
	ids := []int64{}
	if err == nil {
		for i := range accounts {
			a := &accounts[i]
			if !c.IncludesSource(a) {
				continue
			}
			o.Total++
			ids = append(ids, a.ID)
			item := s.oauthCapacityAccount(ctx, a, &AccountOpsEvent{}, o.At)
			if item.Available {
				o.Available++
			}
			if item.Remaining == nil {
				o.Unknown++
			} else if *item.Remaining <= 0 {
				o.Exhausted++
			}
		}
	}
	if c.MetricEnabled && o.InventoryOK {
		value, samples, readErr := repo.OAuthPoolMetric(ctx, ids, o.At.Add(-time.Duration(c.WindowSeconds)*time.Second), o.At)
		if readErr == nil && samples > 0 {
			o.Metric = &value
			o.Samples = samples
		}
	}
	targets, err := s.accounts.GetByIDs(ctx, c.TargetAccountIDs)
	if err != nil {
		return
	}
	if _, err = repo.RunOAuthPoolCycle(ctx, c, o, targets); err != nil {
		s.failures.Add(1)
	}
}

func (s *AccountOpsService) GetOAuthInitialProxyPolicy(ctx context.Context) (OAuthInitialProxyPolicy, []OAuthInitialProxyPoolEntry, error) {
	if repo, ok := s.accounts.(OAuthPolicyRepository); ok {
		return repo.GetOAuthInitialProxyPolicy(ctx)
	}
	return DefaultOAuthInitialProxyPolicy(), nil, errors.New("OAuth static proxy repository unavailable")
}
func (s *AccountOpsService) SaveOAuthInitialProxyPolicy(ctx context.Context, c OAuthInitialProxyPolicy) (OAuthInitialProxyPolicy, error) {
	if err := c.Validate(); err != nil {
		return c, err
	}
	if repo, ok := s.accounts.(OAuthPolicyRepository); ok {
		return repo.SaveOAuthInitialProxyPolicy(ctx, c)
	}
	return c, errors.New("OAuth static proxy repository unavailable")
}
