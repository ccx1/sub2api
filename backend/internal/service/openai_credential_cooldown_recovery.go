package service

import (
	"context"
	"reflect"
	"strings"
	"time"
)

func isOpenAICredentialCooldown(account *Account) bool {
	return account != nil && account.IsOpenAIOAuth() && !account.IsShadow() && account.TempUnschedulableUntil != nil &&
		(strings.HasPrefix(account.TempUnschedulableReason, "Authentication failed (401):") || strings.HasPrefix(account.TempUnschedulableReason, "OAuth 401:"))
}

// 刷新成功只能更新凭据；原401冷却需当前凭据的无缓存完整目录验证后按快照解除。
func (s *TokenRefreshService) recoverOpenAICredentialCooldown(ctx context.Context, account *Account) bool {
	if !isOpenAICredentialCooldown(account) {
		return false
	}
	repo, supportsCAS := s.accountRepo.(OpenAICredentialCooldownRecoveryRepository)
	gateway, supportsProbe := s.runtimeBlocker.(*OpenAIGatewayService)
	if !supportsCAS || !supportsProbe || gateway == nil || s.accountRepo == nil {
		return true
	}
	current, err := s.accountRepo.GetByID(ctx, account.ID)
	if err != nil || !isOpenAICredentialCooldown(current) || current.Status != StatusActive || !current.Schedulable ||
		!reflect.DeepEqual(current.Credentials, account.Credentials) || !reflect.DeepEqual(current.ProxyID, account.ProxyID) ||
		current.TempUnschedulableReason != account.TempUnschedulableReason || !current.TempUnschedulableUntil.Equal(*account.TempUnschedulableUntil) {
		return true
	}
	block := gateway.peekOpenAIAccountRuntimeBlock(current)
	expectedCache, cacheCAS, cacheErr := s.openAICredentialCooldownCacheSnapshot(ctx, current)
	if cacheErr != nil || s.tempUnschedCache != nil && cacheCAS == nil {
		return true
	}
	probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	probeAccount := *current
	probeAccount.Credentials = cloneAccountImportMap(current.Credentials)
	probeAccount.Extra = cloneAccountImportMap(current.Extra)
	if err := ResolveRandomProxyFromSource(probeCtx, &probeAccount, s.accountRepo); err != nil {
		return true
	}
	if _, err := gateway.fetchNativeOpenAIModelsListWithPolicy(probeCtx, &probeAccount, true); err != nil || probeCtx.Err() != nil {
		return true
	}
	applied, err := repo.ClearOpenAICredentialCooldownIfUnchanged(probeCtx, current)
	if err != nil || !applied {
		return true
	}
	if cacheCAS != nil {
		if deleted, err := cacheCAS.DeleteTempUnschedIfUnchanged(probeCtx, current.ID, expectedCache); err != nil || !deleted {
			return true
		}
	}
	gateway.clearOpenAIAccountRuntimeBlockIfUnchanged(current.ID, block)
	// 仓储只发布条件更新后的实际行；不能用探测前的旧冷却快照覆盖调度缓存。
	return true
}

func (s *TokenRefreshService) openAICredentialCooldownCacheSnapshot(ctx context.Context, account *Account) (*TempUnschedState, grokTempRecoveryCache, error) {
	if s.tempUnschedCache == nil {
		return nil, nil, nil
	}
	conditional, ok := s.tempUnschedCache.(grokTempRecoveryCache)
	if !ok {
		return nil, nil, nil
	}
	expected := &TempUnschedState{UntilUnix: account.TempUnschedulableUntil.Unix(), StatusCode: 401, ErrorMessage: account.TempUnschedulableReason}
	actual, err := s.tempUnschedCache.GetTempUnsched(ctx, account.ID)
	if err != nil {
		return nil, nil, err
	}
	if actual != nil {
		if actual.UntilUnix != expected.UntilUnix || actual.StatusCode != 401 || actual.ErrorMessage != expected.ErrorMessage {
			return nil, nil, nil
		}
		expected = actual
	}
	return expected, conditional, nil
}

// 健康验证失败不阻止刷新后的缓存同步；只发布数据库最新行，避免旧快照恢复旧凭据/冷却。
func (s *TokenRefreshService) syncOpenAICredentialRefreshState(ctx context.Context, account *Account) {
	if s.accountRepo != nil {
		if current, err := s.accountRepo.GetByID(ctx, account.ID); err == nil && current != nil {
			s.postRefreshStateSync(ctx, current)
			s.ensureOpenAIPrivacy(ctx, current)
			return
		}
	}
	if s.cacheInvalidator != nil {
		_ = s.cacheInvalidator.InvalidateToken(ctx, account)
	}
}
