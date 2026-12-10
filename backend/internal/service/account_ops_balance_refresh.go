package service

import (
	"context"
	"time"
)

type AccountOpsBalanceRefreshResult struct {
	AccountID     int64  `json:"account_id"`
	BalanceStatus string `json:"balance_status"`
}

func (s *UpstreamBillingProbeService) SetCNBalanceService(balance *CNProviderBalanceService) {
	s.cnBalance = balance
}

func (s *UpstreamBillingProbeService) RefreshAccountOpsBalance(ctx context.Context, accountID int64) (*AccountOpsBalanceRefreshResult, error) {
	if s == nil || s.accountRepo == nil {
		return nil, ErrUpstreamBillingProbeUnavailable
	}
	a, err := s.accountRepo.GetByID(ctx, accountID)
	if err != nil {
		return nil, err
	}
	if !isUpstreamBillingProbeAccount(a) {
		return nil, ErrUpstreamBillingProbeAccountInvalid
	}
	out := &AccountOpsBalanceRefreshResult{AccountID: accountID, BalanceStatus: "failed"}
	if cnBalanceObservationEligible(a) {
		if s.cnBalance == nil {
			return nil, ErrUpstreamBillingProbeUnavailable
		}
		result, err := s.cnBalance.QueryBalanceForAccount(ctx, a)
		if err != nil || result == nil || !result.Success || !result.Available || !result.Persisted {
			// 供应商正文/私有URL不能进入刷新响应；失败观测由既有持久链路留存。
			return out, nil
		}
		latest, err := s.accountRepo.GetByID(ctx, accountID)
		if err != nil {
			return nil, err
		}
		if item, valid := opsCNBalanceAccount(latest, time.Now()); valid {
			out.BalanceStatus = item.BalanceStatus
		}
		return out, nil
	}
	snapshot, err := s.ProbeAccount(ctx, accountID)
	if err != nil {
		return nil, err
	}
	if snapshot != nil && snapshot.Balance != nil {
		out.BalanceStatus = snapshot.Balance.Status
	}
	return out, nil
}
