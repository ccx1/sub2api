package service

import "context"

func (s *SettingService) AccountImportHostingProvider(ctx context.Context, connectionID string) (string, error) {
	runtime := s.VM2APIService()
	if runtime == nil || runtime.repo == nil {
		return ExternalHostingProviderVM2API, nil
	}
	connection, err := runtime.repo.GetConnection(ctx, connectionID)
	if err != nil {
		return "", err
	}
	if connection == nil {
		return "", ErrVM2APINotReady
	}
	return connection.HostingProvider(), nil
}

// CPS 只适用于 OpenAI；通用导入默认不能把 Claude 账号交给 CPS。
func (s *adminServiceImpl) applyExternalHostingImportDefaults(ctx context.Context, input *CreateAccountInput, settings *AccountImportSettings) error {
	if input.Platform == PlatformOpenAI || settings.ExecutionMode != AccountExecutionModeVM2API {
		return applyAccountImportExecutionDefaults(input, settings)
	}
	if _, explicit := input.Extra[AccountExecutionModeExtraKey]; explicit {
		return applyAccountImportExecutionDefaults(input, settings)
	}
	runtime := s.settingService.VM2APIService()
	if runtime == nil || runtime.repo == nil {
		return applyAccountImportExecutionDefaults(input, settings)
	}
	connectionID := stringExtra(input.Extra, VM2APIConnectionIDExtraKey)
	if connectionID == "" {
		connectionID = settings.VM2APIConnectionID
	}
	connection, err := runtime.repo.GetConnection(ctx, connectionID)
	if err != nil {
		return err
	}
	if connection != nil && connection.HostingProvider() == ExternalHostingProviderCPS {
		local := *settings
		local.ExecutionMode, local.VM2APIConnectionID = AccountExecutionModeLocal, ""
		return applyAccountImportExecutionDefaults(input, &local)
	}
	return applyAccountImportExecutionDefaults(input, settings)
}
