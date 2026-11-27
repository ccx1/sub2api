package service

import (
	"context"
	"fmt"
	"time"
)

func (s *AccountUsageService) openAIUsageProbeAccount(ctx context.Context, account *Account) (*Account, error) {
	// 随机代理只绑定请求副本，不能回写到共享账号或调用方持有的缓存对象。
	requestAccount := *account
	if err := ResolveRandomProxyFromSource(ctx, &requestAccount, s.accountRepo); err != nil {
		if disableErr := DisableRandomProxyAccountOnUnavailable(ctx, &requestAccount, s.accountRepo, err); disableErr != nil {
			return nil, fmt.Errorf("resolve usage probe proxy: %w; disable account: %v", err, disableErr)
		}
		return nil, err
	}
	return &requestAccount, nil
}

func (s *AccountUsageService) persistOpenAIUsageProbeSnapshot(ctx context.Context, account *Account, updates map[string]any, observed ...*openAIQuotaRecoveryObservation) error {
	if _, shared := account.Extra[SharedPoolOwnerKey]; !shared {
		s.persistOpenAICodexProbeSnapshot(account.ID, updates, observed...)
		return nil
	}
	if len(updates) == 0 {
		return nil
	}
	if s.accountRepo == nil {
		return fmt.Errorf("usage snapshot repository is unavailable")
	}
	// 共享账号操作锁必须覆盖快照保存；已取得的上游结果不因浏览器断开丢失。
	unlock := lockOpenAICodexSnapshotWrite(account.ID)
	defer unlock()
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	written, err := persistCodexUsageUpdates(writeCtx, s.accountRepo, account.ID, updates)
	if err != nil {
		return fmt.Errorf("persist shared usage snapshot: %w", err)
	}
	if !written {
		return nil
	}
	if len(observed) > 0 {
		recoverOpenAIQuotaRateLimit(writeCtx, s.accountRepo, observed[0], updates)
	}
	notifyOpenAIAutoReset(account.ID)
	return nil
}
