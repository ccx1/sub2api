package service

import (
	"context"
	"slices"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
)

func IsExclusivePrivateRequest(key *APIKey) bool {
	return key != nil && key.Group != nil && key.Group.ExclusiveOwnerUserID != nil &&
		key.UserID > 0 && *key.Group.ExclusiveOwnerUserID == key.UserID
}

func exclusivePrivateContext(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	group, _ := ctx.Value(ctxkey.Group).(*Group)
	userID, _ := ctx.Value(ctxkey.UserID).(int64)
	return group != nil && group.ExclusiveOwnerUserID != nil && ExclusiveOwnerGroupAllowed(group, userID)
}

// 候选快照只做预过滤，出站前仍需读取最新权益。质检状态不影响本人业务。
func ExclusiveBusinessCandidateAllowed(ctx context.Context, account *Account) bool {
	if account == nil {
		return false
	}
	if ctx == nil {
		return !ExclusiveAccountSelected(account)
	}
	group, _ := ctx.Value(ctxkey.Group).(*Group)
	private := group != nil && group.ExclusiveOwnerUserID != nil
	if !ExclusiveAccountSelected(account) {
		return !private
	}
	userID, _ := ctx.Value(ctxkey.UserID).(int64)
	return private && ExclusiveOwnerGroupAllowed(group, userID) && ExclusiveAccountActive(account) &&
		sharedPoolBillingOwnerID(account.Extra[SharedPoolOwnerKey]) == userID &&
		sharedPoolBillingOwnerID(account.Extra[ExclusiveGroupIDKey]) == group.ID &&
		slices.Contains(account.GroupIDs, group.ID)
}

func exclusiveBusinessAdmission(ctx context.Context, account *Account, repo AccountRepository) (bool, string) {
	if !ExclusiveBusinessCandidateAllowed(ctx, account) {
		return true, "exclusive_owner_required"
	}
	reader, ok := repo.(ExclusiveAccessRepository)
	if !ok {
		return true, "exclusive_state_unavailable"
	}
	state, err := reader.ExclusiveAccountState(ctx, account.ID)
	userID, _ := ctx.Value(ctxkey.UserID).(int64)
	group, _ := ctx.Value(ctxkey.Group).(*Group)
	if err != nil || state == nil {
		return true, "exclusive_state_unavailable"
	}
	if !state.Active || !state.Usable || !state.OwnerActive || state.Deleted || state.AdminDisabled ||
		state.OwnerUserID != userID || group == nil || !group.IsActive() || state.GroupID != group.ID || !account.IsSchedulable() {
		return true, "exclusive_unavailable"
	}
	if !state.WithProxy && (account.IsVM2APIExecution() || account.IsRandomProxy() || account.ProxyID == nil) {
		return true, "exclusive_proxy_required"
	}
	return false, ""
}

func applyExclusiveUsageBilling(cmd *UsageBillingCommand, log *UsageLog, p *postUsageBillingParams) bool {
	if !IsExclusivePrivateRequest(p.APIKey) {
		return false
	}
	if p.APIKey.Quota > 0 {
		cmd.APIKeyQuotaCost = p.Cost.ActualCost
	}
	if p.APIKey.HasRateLimits() {
		cmd.APIKeyRateLimitCost = p.Cost.ActualCost
	}
	if log != nil {
		mode := "exclusive"
		log.ActualCost, log.BillingMode, log.SubscriptionID = 0, &mode, nil
		cmd.Model, cmd.BillingType = log.Model, log.BillingType
		cmd.InputTokens, cmd.OutputTokens = log.InputTokens, log.OutputTokens
		cmd.CacheCreationTokens, cmd.CacheReadTokens = log.CacheCreationTokens, log.CacheReadTokens
		cmd.ImageCount = log.ImageCount
		if log.ServiceTier != nil {
			cmd.ServiceTier = *log.ServiceTier
		}
		if log.ReasoningEffort != nil {
			cmd.ReasoningEffort = *log.ReasoningEffort
		}
		if log.GroupID != nil {
			cmd.GroupID = *log.GroupID
		}
	}
	cmd.Normalize()
	return true
}
