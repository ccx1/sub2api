package service

import (
	"context"
	"slices"
	"strings"
)

type apiKeyAccountConstraintKey struct{}
type apiKeyAccountConstraint struct{ ids []int64 }

func APIKeyAccountAllowed(ctx context.Context, account *Account) bool {
	return accountAllowedByAPIKeyGroup(ctx, account)
}

// 仅安装账号名单，保留旧单组 SimpleMode 的分组调度范围。
func WithAPIKeyAccountConstraint(ctx context.Context, key *APIKey) context.Context {
	return withAPIKeyAccountConstraint(ctx, key)
}

func withAPIKeyAccountConstraint(ctx context.Context, key *APIKey) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if key == nil || len(key.AllowedAccountIDs) == 0 {
		return ctx
	}
	ids := slices.Clone(key.AllowedAccountIDs)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if prior, ok := ctx.Value(apiKeyAccountConstraintKey{}).(apiKeyAccountConstraint); ok {
		ids = slices.DeleteFunc(ids, func(id int64) bool {
			_, found := slices.BinarySearch(prior.ids, id)
			return !found
		})
	}
	// 空交集仍是拒绝全部，不能与未设置名单混为一谈。
	return context.WithValue(ctx, apiKeyAccountConstraintKey{}, apiKeyAccountConstraint{ids: ids})
}

func apiKeyAccountsRestricted(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	_, ok := ctx.Value(apiKeyAccountConstraintKey{}).(apiKeyAccountConstraint)
	return ok
}

func apiKeyAccountIDs(ctx context.Context) []int64 {
	if ctx == nil {
		return nil
	}
	constraint, _ := ctx.Value(apiKeyAccountConstraintKey{}).(apiKeyAccountConstraint)
	return constraint.ids
}

func apiKeyAllowsAccountID(ctx context.Context, id int64) bool {
	if !apiKeyAccountsRestricted(ctx) {
		return true
	}
	_, found := slices.BinarySearch(apiKeyAccountIDs(ctx), id)
	return found
}

func apiKeyAccountScopeRestricted(ctx context.Context) bool {
	_, groupRestricted := primaryOnlyGroupFromContext(ctx)
	return groupRestricted || apiKeyAccountsRestricted(ctx)
}

// 带账号名单的续链只允许原归属，不能因粘性失效把上游状态发给其他账号。
func (s *OpenAIGatewayService) restrictAPIKeyPreviousResponse(ctx context.Context, groupID *int64, responseID string) (context.Context, error) {
	if !apiKeyAccountsRestricted(ctx) || strings.TrimSpace(responseID) == "" {
		return ctx, nil
	}
	store := s.getOpenAIWSStateStore()
	if store == nil {
		return ctx, denyOpenAITurn("previous_response_owner_unavailable")
	}
	id, err := store.GetResponseAccount(ctx, derefGroupID(groupID), strings.TrimSpace(responseID))
	if err != nil || id <= 0 {
		return ctx, denyOpenAITurn("previous_response_owner_unavailable")
	}
	if !apiKeyAllowsAccountID(ctx, id) {
		return ctx, denyOpenAITurn("account_policy_changed")
	}
	return withAPIKeyAccountConstraint(ctx, &APIKey{AllowedAccountIDs: []int64{id}}), nil
}
