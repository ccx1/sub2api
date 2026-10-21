package service

import (
	"context"
	"maps"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
)

const (
	OpenAICPSTLSStrategyExtraKey = "openai_cps_tls_strategy"
	OpenAICPSTLSStrategyInherit  = "inherit"
	OpenAICPSTLSStrategyCompat   = "compat"
)

func ValidateOpenAICPSTLSStrategy(account *Account) error {
	if account == nil {
		return nil
	}
	raw, exists := account.Extra[OpenAICPSTLSStrategyExtraKey]
	if !exists || raw == nil {
		return nil
	}
	value, ok := raw.(string)
	if !ok {
		return infraerrors.BadRequest("INVALID_OPENAI_CPS_TLS_STRATEGY", "CPS TLS 策略必须是字符串")
	}
	switch strings.TrimSpace(value) {
	case "", OpenAICPSTLSStrategyInherit:
		return nil
	case OpenAICPSTLSStrategyCompat:
		// 关闭 CPS 可保留偏好；启用资格在选择操作中校验，运行时再次限制。
		return nil
	default:
		return infraerrors.BadRequest("INVALID_OPENAI_CPS_TLS_STRATEGY", "无效的 CPS TLS 策略")
	}
}

// openAICPSTLSUsesCompat 报告账号是否应为 CPS 请求叠加握手兼容画像。
// 开启 CPS 后默认启用兼容策略；只有显式选择 inherit 才回退到全局/标准 TLS。
func openAICPSTLSUsesCompat(account *Account) bool {
	if account == nil || !account.IsOpenAICPSModeEnabled() {
		return false
	}
	return strings.TrimSpace(account.GetExtraString(OpenAICPSTLSStrategyExtraKey)) != OpenAICPSTLSStrategyInherit
}

// nil 表示继续调用原 TLS resolver，不能解读为强制标准 TLS 或直连。
func resolveOpenAICPSTLSProfile(account *Account, transport string) *tlsfingerprint.Profile {
	if !openAICPSTLSUsesCompat(account) {
		return nil
	}
	return tlsfingerprint.CPSCompatibilityProfile(transport)
}

func previewOpenAICPSTLS(account *Account) AntiDegradePreview {
	out := AntiDegradePreview{Changes: []AntiDegradeChange{}, TLSProfile: "cps_compat"}
	if account == nil {
		out.Reason = "account not found"
		return out
	}
	out.AccountID = account.ID
	out.ActiveMode = account.ProtectionMode()
	out.Enabled = openAICPSTLSUsesCompat(account)
	if reason := antiDegradeEligibilityIssue(account, AntiDegradeModeTLSCPS); reason != "" {
		out.Reason = reason
		return out
	}
	if out.Enabled {
		out.Reason = "CPS TLS 兼容策略默认启用；原身份、代理、并发与保护策略保留"
		return out
	}
	out.Eligible = true
	out.Changes = append(out.Changes, AntiDegradeChange{Key: "extra." + OpenAICPSTLSStrategyExtraKey,
		From: account.Extra[OpenAICPSTLSStrategyExtraKey], To: OpenAICPSTLSStrategyCompat,
		Note: "清除 inherit 覆盖，恢复 CPS 请求的 TLS 兼容模板（默认启用）"})
	return out
}

func (s *AntiDegradeService) applyOpenAICPSTLS(ctx context.Context, account *Account) (*Account, error) {
	// 显式写入 compat：即便当前为默认启用，也固化为显式选择，清除可能存在的
	// inherit 覆盖，使该账号不受未来全局默认变化影响。
	if account != nil && strings.TrimSpace(account.GetExtraString(OpenAICPSTLSStrategyExtraKey)) == OpenAICPSTLSStrategyCompat {
		return account, nil
	}
	extra := maps.Clone(account.Extra)
	if extra == nil {
		extra = map[string]any{}
	}
	extra[OpenAICPSTLSStrategyExtraKey] = OpenAICPSTLSStrategyCompat
	return s.admin.UpdateAccount(ctx, account.ID, &UpdateAccountInput{Extra: extra})
}
