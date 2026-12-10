package service

import (
	"maps"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	imageInputModelsExtraKey     = "image_input_models"
	chatReasoningContentExtraKey = "openai_chat_reasoning_content"
)

func imageInputModelsPlatform(platform string) bool {
	switch platform {
	case PlatformOpenAI, PlatformDeepseek, PlatformOpenCodeGo, PlatformCommandCode:
		return true
	default:
		return false
	}
}

func invalidModelCapabilities() error {
	return infraerrors.BadRequest("INVALID_MODEL_CAPABILITIES", "模型能力配置无效，或账号类型不适用")
}

func normalizeAccountModelCapabilities(extra map[string]any) error {
	if raw, exists := extra[chatReasoningContentExtraKey]; exists {
		if _, ok := raw.(bool); !ok {
			return invalidModelCapabilities()
		}
	}
	if raw, exists := extra[imageInputModelsExtraKey]; exists {
		var names []string
		switch values := raw.(type) {
		case []string:
			names = values
		case []any:
			for _, value := range values {
				name, ok := value.(string)
				if !ok {
					return invalidModelCapabilities()
				}
				names = append(names, name)
			}
		default:
			return invalidModelCapabilities()
		}
		seen := make(map[string]bool, len(names))
		clean := make([]string, 0, len(names))
		for _, name := range names {
			name = strings.TrimSpace(name)
			key := strings.ToLower(name)
			if name != "" && !seen[key] {
				clean = append(clean, name)
				seen[key] = true
			}
		}
		extra[imageInputModelsExtraKey] = clean
	}
	return nil
}

func validateAccountModelCapabilities(account *Account, extra map[string]any) error {
	if _, configured := extra[imageInputModelsExtraKey]; configured {
		if account == nil || !imageInputModelsPlatform(account.Platform) {
			return invalidModelCapabilities()
		}
	}
	if _, configured := extra[chatReasoningContentExtraKey]; configured {
		if account == nil || account.Platform != PlatformOpenAI || account.Type != AccountTypeAPIKey || account.IsVM2APIExecution() {
			return invalidModelCapabilities()
		}
	}
	return normalizeAccountModelCapabilities(extra)
}

func applyAccountImportModelCapabilities(input *CreateAccountInput, settings *AccountImportSettings) {
	if imageInputModelsPlatform(input.Platform) {
		if input.Extra == nil {
			input.Extra = map[string]any{}
		}
		copyAccountImportExtraFamily(input.Extra, settings.Extra, []string{imageInputModelsExtraKey})
	}
	if input.Platform == PlatformOpenAI && input.Type == AccountTypeAPIKey && !(&Account{Extra: input.Extra}).IsVM2APIExecution() {
		copyAccountImportExtraFamily(input.Extra, settings.Extra, []string{chatReasoningContentExtraKey})
	}
}

// AccountDeclaredImageInputModels 统一读取数据库 JSON 和刚保存的内存配置。
func AccountDeclaredImageInputModels(account *Account) []string {
	if account == nil {
		return nil
	}
	raw, exists := account.Extra[imageInputModelsExtraKey]
	if !exists {
		return nil
	}
	extra := map[string]any{imageInputModelsExtraKey: raw}
	if normalizeAccountModelCapabilities(extra) != nil {
		return nil
	}
	return extra[imageInputModelsExtraKey].([]string)
}

func validateAccountGatewayUpdate(account *Account, input *UpdateAccountInput) error {
	target := *account
	if input.Platform != "" {
		target.Platform = input.Platform
	}
	if input.Type != "" {
		target.Type = input.Type
	}
	if _, changed := input.Extra[AccountExecutionModeExtraKey]; changed {
		target.Extra = cloneAccountImportMap(account.Extra)
		if target.Extra == nil {
			target.Extra = map[string]any{}
		}
		maps.Copy(target.Extra, input.Extra)
	}
	if err := validateAccountModelCapabilities(&target, input.Extra); err != nil {
		return err
	}
	options := map[string]any{}
	if value, exists := input.Extra[OpenAIChatSessionIDExtraKey]; exists {
		options[OpenAIChatSessionIDExtraKey] = value
	}
	threshold := map[string]any{}
	if value, exists := input.Credentials[accountSchedulingThresholdCredentialKey]; exists {
		threshold[accountSchedulingThresholdCredentialKey] = value
	}
	if err := validateAccountGatewayPatch(&target, options, threshold); err != nil {
		return err
	}
	extra := maps.Clone(input.Extra)
	delete(extra, imageInputModelsExtraKey)
	delete(extra, chatReasoningContentExtraKey)
	delete(extra, OpenAIChatSessionIDExtraKey)
	credentials := maps.Clone(input.Credentials)
	delete(credentials, accountSchedulingThresholdCredentialKey)
	return validateAccountGatewayPatch(account, extra, credentials)
}

func clearInapplicableAccountModelCapabilities(account *Account) {
	if !account.IsOpenAIApiKey() {
		delete(account.Extra, OpenAIChatSessionIDExtraKey)
	}
	if !isAllowedSchedulingThresholdPlatform(account.Platform) {
		delete(account.Credentials, accountSchedulingThresholdCredentialKey)
	}
	if !imageInputModelsPlatform(account.Platform) {
		delete(account.Extra, imageInputModelsExtraKey)
	}
	if account.Platform != PlatformOpenAI || account.Type != AccountTypeAPIKey || account.IsVM2APIExecution() {
		delete(account.Extra, chatReasoningContentExtraKey)
	}
}
