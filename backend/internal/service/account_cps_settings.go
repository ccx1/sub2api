package service

import (
	"maps"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	OpenAICPSEnabledExtraKey       = "openai_cps_enabled"
	OpenAICPSTicketEnabledExtraKey = "openai_cps_ticket_enabled"
)

func openAICPSAccountEligible(account *Account) bool {
	if account == nil || !account.IsOpenAIOAuthLike() || account.IsShadow() {
		return false
	}
	for _, key := range []string{openAIAuthModeCredentialKey, openAIAuthModeLegacyCredentialKey} {
		mode := account.GetCredential(key)
		if isOpenAIPersonalAccessTokenAuthMode(mode) || strings.EqualFold(strings.TrimSpace(mode), OpenAIAuthModeAgentIdentity) {
			return false
		}
	}
	return true
}

func NormalizeOpenAICPSExtra(extra map[string]any) error {
	for _, key := range accountImportCPSKeys {
		if value, exists := extra[key]; exists {
			if _, ok := value.(bool); !ok {
				return infraerrors.BadRequest("INVALID_OPENAI_CPS_SETTING", key+" 必须是布尔值")
			}
		}
	}
	if err := ValidateOpenAICPSProfileExtra(extra); err != nil {
		return infraerrors.BadRequest("INVALID_OPENAI_CPS_PROFILE", err.Error())
	}
	return nil
}

func ValidateOpenAICPSAccount(account *Account) error {
	if account == nil {
		return nil
	}
	if err := NormalizeOpenAICPSExtra(account.Extra); err != nil {
		return err
	}
	if err := ValidateOpenAICPSTLSStrategy(account); err != nil {
		return err
	}
	enabled, _ := account.Extra[OpenAICPSEnabledExtraKey].(bool)
	ticketEnabled, _ := account.Extra[OpenAICPSTicketEnabledExtraKey].(bool)
	_, profileSet := account.Extra[OpenAICPSProfileExtraKey]
	if (enabled || ticketEnabled || profileSet) && !openAICPSAccountEligible(account) {
		return infraerrors.BadRequest("OPENAI_CPS_ACCOUNT_INELIGIBLE", "CPS 请求模式仅支持常规 OpenAI OAuth 或 Codex Setup Token 账号，不支持影子、PAT 和 Agent Identity 账号")
	}
	bps, _ := account.Extra["openai_excel_bps"].(bool)
	prism, _ := account.Extra["openai_prism_browser"].(bool)
	if enabled && (bps || prism) {
		return infraerrors.BadRequest("OPENAI_CPS_MODE_CONFLICT", "开启 CPS 前请先关闭此账号的 Excel / BPS 和 Prism 请求模式")
	}
	return nil
}

func validateOpenAICPSAccountPatch(account *Account, extra, credentials map[string]any) error {
	if account == nil {
		return ErrAccountNotFound
	}
	candidate := *account
	candidate.Extra = make(map[string]any, len(account.Extra)+len(extra))
	maps.Copy(candidate.Extra, account.Extra)
	maps.Copy(candidate.Extra, extra)
	candidate.Credentials = make(map[string]any, len(account.Credentials)+len(credentials))
	maps.Copy(candidate.Credentials, account.Credentials)
	maps.Copy(candidate.Credentials, credentials)
	return ValidateOpenAICPSAccount(&candidate)
}

// 请求参与与后台采集分开，CPS 关闭借票不停止账号贡献库存。
func openAICPSAllowsRequestTickets(account *Account) bool {
	return account == nil || !account.IsOpenAICPSModeEnabled() || account.IsOpenAICPSCodexTicketEnabled()
}
