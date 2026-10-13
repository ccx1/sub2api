package service

import (
	"context"
	"errors"
	"maps"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

func (s *VM2APIService) ValidateAccount(ctx context.Context, a *Account) error {
	if err := ValidateAccountExecutionPolicy(a); err != nil {
		return err
	}
	if !a.IsVM2APIExecution() {
		return nil
	}
	if s == nil || s.repo == nil {
		return errors.New("VM 托管服务尚未配置")
	}
	c, err := s.repo.GetConnection(ctx, a.GetExtraString(VM2APIConnectionIDExtraKey))
	if err != nil {
		return err
	}
	if c == nil || !c.Enabled {
		return errors.New("VM 托管连接不存在或已停用")
	}
	if a.ProxyID != nil || a.IsRandomProxy() {
		return infraerrors.BadRequest("VM2API_LOCAL_PROXY_UNSUPPORTED", "VM 出口由托管连接配置，请先清除账号本地代理策略")
	}
	return nil
}

func preserveVM2APIManagedExtra(incoming, current map[string]any) map[string]any {
	out := maps.Clone(incoming)
	if out == nil {
		out = map[string]any{}
	}
	for _, key := range []string{"vm2api_state", "vm2api_vm_id", "vm2api_identity_digest"} {
		delete(out, key)
		if value, ok := current[key]; ok {
			out[key] = value
		}
	}
	return out
}

func validateVM2APIExecutionChange(ctx context.Context, runtime *VM2APIService, current, next *Account) error {
	if err := runtime.ValidateAccount(ctx, next); err != nil {
		return err
	}
	if current != nil && current.IsVM2APIExecution() && next.IsVM2APIExecution() &&
		current.GetExtraString(VM2APIConnectionIDExtraKey) != next.GetExtraString(VM2APIConnectionIDExtraKey) && !vm2apiSecretCredentials(next) {
		return infraerrors.BadRequest("VM2API_REAUTH_REQUIRED", "更换 VM 连接必须重新授权，现有 VM 凭证不能迁移")
	}
	if next.IsVM2APIExecution() && ExclusiveAccountActive(next) && next.Extra[ExclusiveWithProxyKey] != true {
		return infraerrors.BadRequest("VM2API_EXCLUSIVE_PROXY_UNSUPPORTED", "VM 托管尚不支持自有代理独享")
	}
	if current == nil || !current.IsVM2APIExecution() || next.IsVM2APIExecution() {
		return nil
	}
	if next.GetCredential("access_token") == "" && next.GetCredential("api_key") == "" {
		return errors.New("退出 VM 模式必须重新授权本地凭证")
	}
	if runtime == nil || runtime.repo == nil {
		return errors.New("VM 托管服务尚未配置")
	}
	b, err := runtime.repo.GetBinding(ctx, current.ID)
	if err != nil {
		return err
	}
	if b != nil && b.ObservedState != "stopped" && b.ObservedState != "deleted" {
		return errors.New("请先停用账号并等待 VM 停止，再退出 VM 模式")
	}
	return nil
}

func validateVM2APIBulkPolicy(ctx context.Context, runtime *VM2APIService, accounts AccountRepository, input *BulkUpdateAccountsInput) error {
	_, modeChange := input.Extra[AccountExecutionModeExtraKey]
	_, connectionChange := input.Extra[VM2APIConnectionIDExtraKey]
	if !modeChange && !connectionChange && !hasLocalExecutionStrategy(input.Extra) {
		return nil
	}
	targets, err := accounts.GetByIDs(ctx, input.AccountIDs)
	if err != nil {
		return err
	}
	if (modeChange || connectionChange) && len(targets) != len(input.AccountIDs) {
		return infraerrors.BadRequest("OPENAI_BULK_TARGET_INVALID", "批量账号信息不完整")
	}
	for _, a := range targets {
		if a == nil {
			continue
		}
		next := *a
		next.Extra = maps.Clone(a.Extra)
		if next.Extra == nil {
			next.Extra = map[string]any{}
		}
		for key, value := range input.Extra {
			next.Extra[key] = value
		}
		if len(input.Credentials) > 0 {
			next.Credentials = maps.Clone(a.Credentials)
			for key, value := range input.Credentials {
				next.Credentials[key] = value
			}
		}
		if input.ProxyID != nil {
			next.ProxyID = input.ProxyID
			if *input.ProxyID == 0 {
				next.ProxyID = nil
			}
		}
		if err = validateVM2APIExecutionChange(ctx, runtime, a, &next); err != nil {
			return err
		}
	}
	return nil
}
