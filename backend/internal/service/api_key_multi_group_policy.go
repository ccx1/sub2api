package service

import (
	"context"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const SettingKeyAPIKeyMultiGroupEnabled = "api_key_multi_group_enabled"

var ErrAPIKeyMultiGroupDisabled = infraerrors.BadRequest("API_KEY_MULTI_GROUP_DISABLED", "This site has disabled API key multi-group binding")
var ErrAPIKeyPrimaryGroupRequired = infraerrors.Forbidden("API_KEY_PRIMARY_GROUP_REQUIRED", "API key requires a valid primary group")
var ErrAPIKeyGroupPolicyUnavailable = infraerrors.ServiceUnavailable("API_KEY_GROUP_POLICY_UNAVAILABLE", "API key group policy is unavailable")

type APIKeyGroupPolicy interface {
	APIKeyMultiGroupEnabled(context.Context) (bool, error)
}

func (s *APIKeyService) SetGroupPolicy(policy APIKeyGroupPolicy) {
	if policy != nil {
		s.groupPolicy = policy.APIKeyMultiGroupEnabled
	}
}

func (s *APIKeyService) multiGroupEnabled(ctx context.Context) (bool, error) {
	if s == nil || s.groupPolicy == nil {
		return false, nil
	}
	return s.groupPolicy(ctx)
}

func (s *SettingService) APIKeyMultiGroupEnabled(ctx context.Context) (bool, error) {
	if s == nil || s.settingRepo == nil {
		return false, ErrAPIKeyGroupPolicyUnavailable
	}
	value, err := s.settingRepo.GetValue(ctx, SettingKeyAPIKeyMultiGroupEnabled)
	if errors.Is(err, ErrSettingNotFound) {
		return false, nil
	}
	if err != nil {
		return false, ErrAPIKeyGroupPolicyUnavailable
	}
	return value == "true", nil
}

func (s *APIKeyService) ApplyGroupPolicy(ctx context.Context, key *APIKey) (*APIKey, error) {
	if key == nil || len(key.ConfiguredGroupIDs()) < 2 {
		return key, nil
	}
	enabled, err := s.multiGroupEnabled(ctx)
	if err != nil || enabled {
		return key, err
	}
	primary := key.ConfiguredGroupIDs()[0]
	if primary <= 0 {
		return nil, ErrAPIKeyPrimaryGroupRequired
	}
	copyKey := *key
	group := key.Group
	if group == nil || group.ID != primary {
		if s.groupRepo == nil {
			return nil, ErrAPIKeyPrimaryGroupRequired
		}
		group, err = s.groupRepo.GetByIDLite(ctx, primary)
		if err != nil {
			return nil, err
		}
		if group == nil {
			return nil, ErrAPIKeyPrimaryGroupRequired
		}
	}
	copyKey.GroupID, copyKey.GroupIDs = &primary, []int64{primary}
	return s.apiKeyWithGroup(ctx, &copyKey, group)
}

type apiKeyGroupConstraintKey struct{}

// 只有多绑定请求带组约束，旧单组的 Simple 模式保持原范围。
func WithAPIKeyGroupConstraint(ctx context.Context, key *APIKey) context.Context {
	ctx = withAPIKeyAccountConstraint(ctx, key)
	if key == nil || key.GroupID == nil {
		return ctx
	}
	return context.WithValue(ctx, apiKeyGroupConstraintKey{}, *key.GroupID)
}

func primaryOnlyGroupFromContext(ctx context.Context) (int64, bool) {
	id, ok := ctx.Value(apiKeyGroupConstraintKey{}).(int64)
	return id, ok && id > 0
}

func accountAllowedByAPIKeyGroup(ctx context.Context, account *Account) bool {
	id, restricted := primaryOnlyGroupFromContext(ctx)
	if account == nil {
		return !restricted && !apiKeyAccountsRestricted(ctx)
	}
	return (!restricted || account.matchesSchedulingGroup(&id)) && apiKeyAllowsAccountID(ctx, account.ID)
}

func simpleModeAccountScope(ctx context.Context, cfg *config.Config) bool {
	_, restricted := primaryOnlyGroupFromContext(ctx)
	return cfg.UsesSharedSimpleModePool() && !restricted
}

func filterAPIKeyGroupAccounts(ctx context.Context, accounts []Account) []Account {
	if !apiKeyAccountScopeRestricted(ctx) {
		return accounts
	}
	out := make([]Account, 0, len(accounts))
	for i := range accounts {
		if accountAllowedByAPIKeyGroup(ctx, &accounts[i]) {
			out = append(out, accounts[i])
		}
	}
	return out
}
