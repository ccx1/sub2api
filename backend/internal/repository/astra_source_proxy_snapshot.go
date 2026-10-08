package repository

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

type astraSourceProxySnapshot struct {
	source         *service.Account
	selection      service.ProxyPoolSelection
	allocator      *ProxyPoolAllocator
	limit          int
	policyIdentity string
	regionFallback bool
	eligible       []proxyPoolCandidate
	available      []proxyPoolCandidate
	health         map[int64]*service.ProxyLatencyInfo
	ips            map[int64]string
}

type astraProxySettingsSnapshot struct {
	limit int
	guard service.ProxyQualityGuardSettings
}

func (s astraProxySettingsSnapshot) GetProxyPoolMaxAccounts(context.Context) (int, error) {
	return s.limit, nil
}

func (s astraProxySettingsSnapshot) GetProxyQualityGuardSettings(context.Context) (service.ProxyQualityGuardSettings, error) {
	return s.guard, nil
}

func (r *accountRepository) astraProxyAccount(ctx context.Context, id int64, source bool) (*service.Account, error) {
	if r == nil || r.client == nil || id <= 0 {
		return nil, service.ErrAstraProxyUnavailable
	}
	account, err := r.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if account == nil || !account.IsOpenAIOAuthLike() || account.Status != service.StatusActive || account.ParentAccountID != nil || (account.ExpiresAt != nil && !time.Now().Before(*account.ExpiresAt)) {
		return nil, service.ErrAstraProxyUnavailable
	}
	if source && !account.IsRandomProxy() {
		return nil, service.ErrAstraProxySourceUnsupported
	}
	if source {
		if err := service.ValidateExclusiveAstraDonor(ctx, r, account); err != nil {
			return nil, err
		}
	}
	return account, nil
}

func (r *accountRepository) astraSourceProxySnapshot(ctx context.Context, sourceID int64) (*astraSourceProxySnapshot, error) {
	account, err := r.astraProxyAccount(ctx, sourceID, true)
	if err != nil {
		return nil, err
	}
	selection, err := service.ResolveAccountProxyPoolSelection(ctx, account, r)
	if err != nil {
		return nil, err
	}
	pool, limit, err := r.astraSourceProxyAllocator(ctx)
	if err != nil {
		return nil, err
	}
	state := &astraSourceProxySnapshot{source: account, selection: selection, allocator: pool, limit: limit, policyIdentity: astraSourcePolicyIdentity(account, selection)}
	if err = state.loadCandidates(ctx); err != nil {
		return nil, err
	}
	return state, nil
}

func (r *accountRepository) astraSourceProxyAllocator(ctx context.Context) (*ProxyPoolAllocator, int, error) {
	a := r.proxyPool
	if a == nil || a.rdb == nil || a.latencyCache == nil || a.settings == nil || a.loadCandidates == nil {
		return nil, 0, service.ErrAstraProxyUnavailable
	}
	limit, err := a.settings.GetProxyPoolMaxAccounts(ctx)
	if err != nil {
		return nil, 0, err
	}
	if limit < 0 || limit > 10000 {
		return nil, 0, service.ErrAstraProxyUnavailable
	}
	settings := astraProxySettingsSnapshot{limit: limit}
	if reader, ok := a.settings.(proxyQualityGuardSettingsReader); ok {
		settings.guard, err = reader.GetProxyQualityGuardSettings(ctx)
		if err != nil {
			return nil, 0, err
		}
	}
	if err := a.rdb.Ping(ctx).Err(); err != nil {
		return nil, 0, err
	}
	// Astra 使用一次成功读取的配置快照，避免通用分配器的设置降级掩盖读取失败。
	copy := *a
	copy.settings = settings
	return &copy, limit, nil
}

func (s *astraSourceProxySnapshot) loadCandidates(ctx context.Context) error {
	candidates, err := s.allocator.loadCandidates(ctx, s.selection)
	if err != nil {
		return err
	}
	ids := []int64{}
	for _, candidate := range candidates {
		if candidate.proxy != nil {
			ids = append(ids, candidate.proxy.ID)
		}
	}
	s.health, err = s.allocator.latencyCache.GetProxyLatencies(ctx, ids)
	if err != nil {
		return err
	}
	gate := s.allocator.proxyPoolQualityGate(ctx)
	usable := proxyPoolUsable(s.health, gate)
	candidates = astraHealthyCandidates(candidates, s.selection, usable)
	var tier string
	s.eligible, tier = selectProxyPoolRegion(candidates, s.health, s.selection, usable)
	s.regionFallback = tier != proxyPoolTierRegion
	proxies := make([]*service.Proxy, 0, len(s.eligible))
	for _, candidate := range s.eligible {
		proxies = append(proxies, candidate.proxy)
	}
	s.ips, err = s.allocator.proxyIPIdentities(ctx, proxies, s.health, false)
	if err != nil {
		return err
	}
	return nil
}

func astraHealthyCandidates(candidates []proxyPoolCandidate, selection service.ProxyPoolSelection, usable func(*service.Proxy) bool) []proxyPoolCandidate {
	result := make([]proxyPoolCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		if candidate.proxy == nil || (selection.Restricted && !slices.Contains(selection.IDs, candidate.proxy.ID)) || !usable(candidate.proxy) {
			continue
		}
		copy := *candidate.proxy
		candidate.proxy = &copy
		result = append(result, candidate)
	}
	return result
}

func (s *astraSourceProxySnapshot) filterCooling(ctx context.Context) error {
	for _, candidate := range s.eligible {
		cooling, err := s.proxyCooling(ctx, candidate.proxy)
		if err != nil {
			return err
		}
		if !cooling {
			s.available = append(s.available, candidate)
		}
	}
	return nil
}

func (s *astraSourceProxySnapshot) proxyCooling(ctx context.Context, proxy *service.Proxy) (bool, error) {
	cooling, err := s.allocator.TransportCoolingDown(ctx, proxy)
	if err != nil || cooling {
		return cooling, err
	}
	return s.accountCooling(ctx, s.source.ID, proxy.ID)
}

func (s *astraSourceProxySnapshot) accountCooling(ctx context.Context, accountID, proxyID int64) (bool, error) {
	now, err := s.allocator.rdb.Time(ctx).Result()
	if err != nil {
		return false, err
	}
	until, err := s.allocator.rdb.ZScore(ctx, proxyPoolFailureKey(strconv.FormatInt(accountID, 10)), strconv.FormatInt(proxyID, 10)).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return false, fmt.Errorf("read Astra account proxy cooldown: %w", err)
	}
	return until > float64(now.Unix()), nil
}
