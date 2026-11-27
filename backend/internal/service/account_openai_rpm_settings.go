package service

import (
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"maps"
)

func (a *Account) SupportsOpenAIRPMLimit() bool {
	return a != nil && a.IsOpenAIOAuth() && !a.IsVM2APIExecution() && !a.IsOpenAICPSModeEnabled() &&
		!a.IsSIWCEnabled() && !a.IsExcelBPSEnabled() && !a.IsCopilotSDKEnabled() && !accountHasPrismBrowser(a) && !a.IsShadow()
}

func ValidateOpenAIRPMLimit(limit int) error {
	if limit < 0 || limit > 1_000_000 {
		return infraerrors.BadRequest("INVALID_OPENAI_RPM", "OpenAI RPM 必须是 0 至 1000000 的整数")
	}
	return nil
}

func validateOpenAIRPMExtra(account *Account, extra map[string]any) error {
	if account == nil || account.Platform != PlatformOpenAI {
		return nil
	}
	raw, configured := extra["base_rpm"]
	if configured {
		limit, valid := accountGatewayTTLSeconds(raw)
		if !valid || limit > 1_000_000 || parseExtraInt(raw) != int(limit) {
			return infraerrors.BadRequest("INVALID_OPENAI_RPM", "OpenAI RPM 必须是 0 至 1000000 的整数")
		}
	}
	effective := *account
	effective.Extra = maps.Clone(account.Extra)
	if effective.Extra == nil {
		effective.Extra = map[string]any{}
	}
	maps.Copy(effective.Extra, extra)
	if effective.GetBaseRPM() > 0 && !effective.SupportsOpenAIRPMLimit() {
		return infraerrors.BadRequest("INVALID_OPENAI_RPM_SCOPE", "OpenAI RPM 仅适用于原生 OAuth；切换执行方式前请先将 RPM 设为 0")
	}
	return nil
}
