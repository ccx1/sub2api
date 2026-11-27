package service

// 只有原生账号可沿当前 HTTP 桥接证明续轮；本地特殊执行器各自维护准入合同。
func openAIWSPlaintextBridgeAccount(account *Account) bool {
	return account != nil && (account.IsOpenAIApiKey() || (account.IsOpenAIOAuth() &&
		!account.IsOpenAICPSModeEnabled() && !account.IsVM2APIExecution() && !account.IsShadow() &&
		!account.IsSIWCEnabled() && !account.IsCopilotSDKEnabled() && !account.IsExcelOAuth() &&
		!account.IsExcelBPSEnabled() && !account.IsOpenAIPassthroughEnabled()))
}
