package service

import infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"

func applyAccountImportExecutionDefaults(input *CreateAccountInput, settings *AccountImportSettings) error {
	if input.Extra == nil {
		if settings.ExecutionMode != AccountExecutionModeVM2API {
			return nil
		}
		input.Extra = make(map[string]any)
	}
	if err := NormalizeAccountExecutionExtra(input.Extra); err != nil {
		return err
	}
	account := &Account{Platform: input.Platform, Type: input.Type, Credentials: input.Credentials, Extra: input.Extra}
	_, explicitMode := input.Extra[AccountExecutionModeExtraKey]
	localExplicit := hasLocalExecutionStrategy(input.Extra) || (input.CodexTicketEnabled != nil && *input.CodexTicketEnabled)
	if !explicitMode && !localExplicit && settings.ExecutionMode == AccountExecutionModeVM2API && VM2APIAccountEligible(account) {
		input.Extra[AccountExecutionModeExtraKey] = settings.ExecutionMode
	}
	if !account.IsVM2APIExecution() {
		return nil
	}
	if localExplicit {
		return infraerrors.BadRequest("VM2API_EXECUTION_CONFLICT", "VM 托管不能同时开启本地打票、借票、CPS、Excel / BPS 或 Prism")
	}
	if _, exists := input.Extra[VM2APIConnectionIDExtraKey]; !exists && settings.VM2APIConnectionID != "" {
		input.Extra[VM2APIConnectionIDExtraKey] = settings.VM2APIConnectionID
	}
	if err := ValidateAccountExecutionPolicy(account); err != nil {
		return err
	}
	// 不继承本地执行默认；显式关闭打票使旧入口的缺省启用规则也无法介入。
	input.CodexTicketEnabled = new(false)
	input.Extra[OpenAICodexTicketEnabledExtraKey] = false
	return nil
}
