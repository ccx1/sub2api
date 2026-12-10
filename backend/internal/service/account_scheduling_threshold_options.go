package service

import infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"

func validateAccountSchedulingThresholdCredentials(account *Account, credentials map[string]any) error {
	value, exists := credentials[accountSchedulingThresholdCredentialKey]
	if !exists {
		return nil
	}
	if account != nil && !isAllowedSchedulingThresholdPlatform(account.Platform) {
		return infraerrors.BadRequest("INVALID_ACCOUNT_SCHEDULING_THRESHOLD", "当前平台不支持账号自动停调阈值")
	}
	if value == nil {
		return nil
	}
	number, valid := accountGatewayTTLSeconds(value)
	if !valid || number < 1 || number > 100 {
		return infraerrors.BadRequest("INVALID_ACCOUNT_SCHEDULING_THRESHOLD", "账号自动停调阈值必须为 1 至 100 的整数，或 null 跟随系统")
	}
	return nil
}

func applyAccountImportSchedulingThreshold(input *CreateAccountInput, settings *AccountImportSettings) {
	if !isAllowedSchedulingThresholdPlatform(input.Platform) {
		return
	}
	if _, explicit := input.Credentials[accountSchedulingThresholdCredentialKey]; explicit {
		return
	}
	value, configured := settings.Credentials[accountSchedulingThresholdCredentialKey]
	if !configured {
		return
	}
	if input.Credentials == nil {
		input.Credentials = make(map[string]any)
	}
	input.Credentials[accountSchedulingThresholdCredentialKey] = value
}
