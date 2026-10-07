package service

import "context"

// 只有受控来源采集使用已选定的租约，普通测试继续走原随机代理策略。
func resolveAstraSourceTestProxy(ctx context.Context, account *Account, source any) (*Account, error) {
	lease, pinned := AstraSourceProxyFromContext(ctx)
	if !IsAstraSourceAcquisition(ctx) || !pinned {
		return account, ResolveRandomProxyFromSource(ctx, account, source)
	}
	if account == nil || account.ID != lease.SourceAccountID {
		return account, ErrAstraProxyLeaseChanged
	}
	resolver, ok := source.(AstraSourceProxyResolver)
	if !ok {
		return account, ErrAstraProxyUnavailable
	}
	if err := resolver.ValidateAstraSourceProxy(ctx, &lease, account.ID); err != nil {
		return account, err
	}
	if lease.Proxy == nil && (!account.IsRandomProxy() || account.RandomProxyEmptyPoolPolicy() != RandomProxyEmptyPoolPolicyDirect) {
		return account, ErrAstraProxyLeaseChanged
	}
	resolved := *account
	resolved.Proxy, resolved.ProxyID = nil, nil
	resolved.randomProxyDirectResolved = lease.Proxy == nil
	if lease.Proxy != nil {
		proxy := *lease.Proxy
		resolved.Proxy, resolved.ProxyID = &proxy, &proxy.ID
	}
	return &resolved, nil
}

func (s *AccountTestService) resolveAstraTargetProbeProxy(ctx context.Context, account *Account) error {
	pool := s.cfg.AstraRouting(ctx).CookiePool
	if pool.Enabled && pool.RotateNodes && pool.IPAffinity {
		return nil
	}
	return ResolveRandomProxyFromSource(ctx, account, s.accountRepo)
}
