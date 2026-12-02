package service

import (
	"context"
	"errors"
	"maps"
	"strings"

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
		return errors.New("外部托管服务尚未配置")
	}
	c, err := s.repo.GetConnection(ctx, a.GetExtraString(VM2APIConnectionIDExtraKey))
	if err != nil {
		return err
	}
	if c == nil || !c.Enabled {
		return errors.New("外部托管连接不存在或已停用")
	}
	switch c.HostingProvider() {
	case ExternalHostingProviderCPS:
		if a.Platform != PlatformOpenAI {
			return infraerrors.BadRequest("CPS_HOSTING_ACCOUNT_INELIGIBLE", "CPS 托管仅支持 OpenAI OAuth / Setup Token 账号")
		}
	case ExternalHostingProviderVM2API:
	default:
		return infraerrors.BadRequest("INVALID_HOSTING_PROVIDER", "外部托管连接类型无效")
	}
	if a.ProxyID != nil || a.IsRandomProxy() {
		return infraerrors.BadRequest("VM2API_LOCAL_PROXY_UNSUPPORTED", "出口由外部托管服务配置，请先清除账号本地代理策略")
	}
	return nil
}

// dropVM2APILocalProxy 在批量导入的账号最终交给 VM 托管时，清掉导入数据附带的本地代理配置；
// 只对声明了 VM2APIIgnoreLocalProxy 的入口生效，单个创建仍按原样校验，让管理员自己决定。
func dropVM2APILocalProxy(input *CreateAccountInput) {
	if input == nil || !input.VM2APIIgnoreLocalProxy || !(&Account{Extra: input.Extra}).IsVM2APIExecution() {
		return
	}
	input.ProxyID = nil
	for key := range input.Extra {
		if key == ProxyModeExtraKey || strings.HasPrefix(key, "random_proxy_") || strings.HasPrefix(key, "proxy_region_") {
			delete(input.Extra, key)
		}
	}
}

func preserveVM2APIManagedExtra(incoming, current map[string]any) map[string]any {
	out := maps.Clone(incoming)
	if out == nil {
		out = map[string]any{}
	}
	for _, key := range []string{VM2APIStateExtraKey, "vm2api_vm_id", "vm2api_identity_digest", "vm2api_provider"} {
		delete(out, key)
		if value, ok := current[key]; ok {
			out[key] = value
		}
	}
	// 局部 extra（例如重新授权只带身份字段）不能顺带改掉执行方式；只有显式提交 execution_mode 才算切换。
	if _, explicit := incoming[AccountExecutionModeExtraKey]; !explicit {
		for _, key := range []string{AccountExecutionModeExtraKey, VM2APIConnectionIDExtraKey} {
			if _, present := out[key]; present {
				continue
			}
			if value, ok := current[key]; ok {
				out[key] = value
			}
		}
	}
	return out
}

// 退出 VM 模式时 OAuth 凭证已交给 VM 且无法取回，不再要求先停用账号、也不要求同一次提交带上新凭证：
// 远端 VM 由后台停止并删除，本地执行由 vm2api_state 闸门挡到 VM 确认停止，
// 没有本地凭证的账号由数据库触发器标记为“需要重新授权”。
func validateVM2APIExecutionChange(ctx context.Context, runtime *VM2APIService, current, next *Account) error {
	return validateVM2APIExecutionChangeWithPolicy(ctx, runtime, current, next, false)
}

// requireLocalCredentials 供没有重新授权入口的调用方（共享池）使用：退出 VM 时仍需同一次提交新的本地凭证。
func validateVM2APIExecutionChangeWithPolicy(ctx context.Context, runtime *VM2APIService, current, next *Account, requireLocalCredentials bool) error {
	if err := runtime.ValidateAccount(ctx, next); err != nil {
		return err
	}
	if current != nil && current.IsVM2APIExecution() && next.IsVM2APIExecution() &&
		current.GetExtraString(VM2APIConnectionIDExtraKey) != next.GetExtraString(VM2APIConnectionIDExtraKey) && !vm2apiSecretCredentials(next) {
		return infraerrors.BadRequest("VM2API_REAUTH_REQUIRED", "更换外部托管连接必须重新授权，现有托管凭证不能直接迁移")
	}
	if current == nil || !current.IsVM2APIExecution() || next.IsVM2APIExecution() {
		return nil
	}
	if requireLocalCredentials && !vm2apiHasLocalExecutionCredentials(next) {
		return infraerrors.BadRequest("VM2API_REAUTH_REQUIRED", "退出外部托管需要同时提交新的本地授权凭证")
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
