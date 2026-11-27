package service

func (s *OpenAIGatewayService) openAIRecoveryUsesPlugin(account *Account) bool {
	return s != nil && s.pluginManager != nil && s.pluginManager.ShouldRouteOpenAIOAuth(account)
}

func (s *OpenAIGatewayService) openAIRecoverySpecialAdapter(account *Account, model string) bool {
	return account != nil && (s.openAIRecoveryUsesPlugin(account) || account.IsVM2APIExecution() || account.IsOpenAICPSModeEnabled() || account.IsShadow() || account.IsSIWCEnabled() || account.IsCopilotSDKEnabled() || account.IsExcelBPSEnabledForModel(model) || account.IsPrismBrowserEnabledForModel(model))
}
