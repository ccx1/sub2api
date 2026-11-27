package service

import (
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	AccountExecutionModeExtraKey = "execution_mode"
	AccountExecutionModeLocal    = "local"
	AccountExecutionModeVM2API   = "vm2api"
	VM2APIConnectionIDExtraKey   = "vm2api_connection_id"
)

func (a *Account) ExecutionMode() string {
	if a != nil {
		mode, _ := a.Extra[AccountExecutionModeExtraKey].(string)
		if strings.EqualFold(strings.TrimSpace(mode), AccountExecutionModeVM2API) {
			return AccountExecutionModeVM2API
		}
	}
	return AccountExecutionModeLocal
}

func (a *Account) IsVM2APIExecution() bool {
	return a != nil && a.ExecutionMode() == AccountExecutionModeVM2API
}

// vm2apiPlatformSupported 只看平台和类型：规则收紧前已切到 VM 的旧账号也满足，用于兜底的并发保护。
func vm2apiPlatformSupported(account *Account) bool {
	return account != nil && !account.IsShadow() &&
		(account.Platform == PlatformOpenAI || account.Platform == PlatformAnthropic) &&
		(account.Type == AccountTypeOAuth || account.Type == AccountTypeSetupToken)
}

// VM2APIAccountEligible 判断账号能否交给 vm2api 托管。vm2api 的 Codex 槽只会用 Codex CLI 的 OAuth 客户端续期，
// Excel 客户端签发的令牌、Agent Identity（私钥签名）和个人访问令牌交过去都无法续期或使用。
func VM2APIAccountEligible(account *Account) bool {
	return vm2apiPlatformSupported(account) &&
		!account.IsExcelOAuth() && !account.IsOpenAIAgentIdentity() && !account.IsOpenAIPersonalAccessToken()
}

func normalizeAccountExecutionMode(mode string) (string, error) {
	switch mode = strings.ToLower(strings.TrimSpace(mode)); mode {
	case "", AccountExecutionModeLocal:
		return AccountExecutionModeLocal, nil
	case AccountExecutionModeVM2API:
		return mode, nil
	default:
		return "", infraerrors.BadRequest("INVALID_ACCOUNT_EXECUTION_MODE", "账号执行方式必须是 local 或 vm2api")
	}
}

func NormalizeAccountExecutionExtra(extra map[string]any) error {
	if raw, exists := extra[AccountExecutionModeExtraKey]; exists {
		mode, ok := raw.(string)
		if !ok {
			return infraerrors.BadRequest("INVALID_ACCOUNT_EXECUTION_MODE", "账号执行方式必须是字符串")
		}
		mode, err := normalizeAccountExecutionMode(mode)
		if err != nil {
			return err
		}
		extra[AccountExecutionModeExtraKey] = mode
	}
	if raw, exists := extra[VM2APIConnectionIDExtraKey]; exists {
		id, ok := raw.(string)
		if !ok {
			return infraerrors.BadRequest("INVALID_VM2API_CONNECTION", "VM 托管必须选择有效连接")
		}
		extra[VM2APIConnectionIDExtraKey] = strings.TrimSpace(id)
	}
	return nil
}

var vm2APILocalExecutionKeys = []string{
	OpenAISIWCEnabledKey,
	OpenAICodexTicketEnabledExtraKey, "openai_cps_enabled",
	"openai_cps_ticket_enabled", excelBPSExtraKey, PrismBrowserEnabledKey,
}

func hasLocalExecutionStrategy(extra map[string]any) bool {
	for _, key := range vm2APILocalExecutionKeys {
		if enabled, _ := extra[key].(bool); enabled {
			return true
		}
	}
	return false
}

func ValidateAccountExecutionPolicy(account *Account) error {
	if account == nil {
		return nil
	}
	if err := NormalizeAccountExecutionExtra(account.Extra); err != nil {
		return err
	}
	if !account.IsVM2APIExecution() {
		return nil
	}
	if !VM2APIAccountEligible(account) {
		return infraerrors.BadRequest("VM2API_ACCOUNT_INELIGIBLE", "VM 托管仅支持非影子 Claude 和 OpenAI OAuth / Setup Token 账号（不含 Excel OAuth、Agent Identity 与个人访问令牌）")
	}
	if strings.TrimSpace(stringExtra(account.Extra, VM2APIConnectionIDExtraKey)) == "" {
		return infraerrors.BadRequest("INVALID_VM2API_CONNECTION", "VM 托管必须选择有效连接")
	}
	if hasLocalExecutionStrategy(account.Extra) {
		return infraerrors.BadRequest("VM2API_EXECUTION_CONFLICT", "VM 托管不能同时开启打票、借票、CPS、Excel / BPS、Prism 或 SIWC")
	}
	return nil
}

func stringExtra(extra map[string]any, key string) string {
	value, _ := extra[key].(string)
	return value
}
