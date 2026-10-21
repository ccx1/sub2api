package handler

import (
	"context"
	"slices"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

type sharedAccountImportSettings interface {
	GetAccountImportSettings(context.Context) (*service.AccountImportSettings, error)
}

// 只公开共享池允许继承的配置，代理和分组仍由共享池自己的规则决定。
type sharedAccountImportDefaults struct {
	ExecutionMode         string                  `json:"execution_mode"`
	VM2APIConnectionID    string                  `json:"vm2api_connection_id,omitempty"`
	OpenAIRequestTimezone string                  `json:"openai_request_timezone,omitempty"`
	ProtectionEnabled     bool                    `json:"protection_enabled"`
	CodexTicketEnabled    bool                    `json:"codex_ticket_enabled"`
	ExcelBPSEnabled       bool                    `json:"excel_bps_enabled"`
	ExcelBPSOptions       service.ExcelBPSOptions `json:"excel_bps_options"`
	PrismBrowserEnabled   bool                    `json:"prism_browser_enabled"`
	PrismBrowserModels    []string                `json:"prism_browser_models"`
}

type sharedAccountCreateRequest struct {
	service.SharedPoolAccountInput
	ProtectionEnabled *bool `json:"protection_enabled"`
}

func (h *SharedPoolHandler) accountImportDefaults(ctx context.Context) (*sharedAccountImportDefaults, error) {
	if h.importSettings == nil {
		return nil, nil
	}
	settings, err := h.importSettings.GetAccountImportSettings(ctx)
	if err != nil {
		return nil, err
	}
	if settings == nil || !settings.Enabled {
		return nil, nil
	}
	return &sharedAccountImportDefaults{
		ExecutionMode: settings.ExecutionMode, VM2APIConnectionID: settings.VM2APIConnectionID,
		ProtectionEnabled: settings.ProtectionEnabled, CodexTicketEnabled: settings.CodexTicketEnabled,
		ExcelBPSEnabled: settings.ExcelBPSEnabled, ExcelBPSOptions: sharedImportExcelBPSOptions(settings.ExcelBPSOptions),
		PrismBrowserEnabled:   settings.Extra["openai_prism_browser"] == true,
		PrismBrowserModels:    sharedImportPrismModels(settings.Extra),
		OpenAIRequestTimezone: sharedImportTimezone(settings.Extra),
	}, nil
}

func sharedImportExcelBPSOptions(options service.ExcelBPSOptions) service.ExcelBPSOptions {
	options.AutoMoveOn403 = false
	options.TargetGroupID = nil
	return options
}

func applySharedAccountImportDefaults(input *service.SharedPoolAccountInput, defaults *sharedAccountImportDefaults, choices sharedImportDefaults) {
	if input.ExecutionMode == nil && choices.ExecutionMode != nil {
		input.ExecutionMode = choices.ExecutionMode
	}
	if input.VM2APIConnectionID == nil && choices.VM2APIConnectionID != nil {
		input.VM2APIConnectionID = choices.VM2APIConnectionID
	}
	localExplicit := (input.ExcelBPSEnabled != nil && *input.ExcelBPSEnabled) || (input.PrismBrowserEnabled != nil && *input.PrismBrowserEnabled)
	eligible := service.VM2APIAccountEligible(&service.Account{Platform: input.Platform, Type: input.Type, Credentials: input.Credentials})
	if input.ExecutionMode == nil && defaults != nil && !localExplicit && eligible {
		input.ExecutionMode = new(defaults.ExecutionMode)
	}
	if input.ExecutionMode != nil && *input.ExecutionMode == service.AccountExecutionModeVM2API {
		if input.VM2APIConnectionID == nil && defaults != nil {
			input.VM2APIConnectionID = new(defaults.VM2APIConnectionID)
		}
		if input.Platform == service.PlatformOpenAI && input.CodexTicketEnabled == nil {
			input.CodexTicketEnabled = new(false)
		}
		input.ProtectionEnabled = false
		return
	}
	if input.ExecutionMode != nil && *input.ExecutionMode == service.AccountExecutionModeLocal {
		input.VM2APIConnectionID = nil
	}
	if input.Platform == service.PlatformOpenAI && input.OpenAIRequestTimezone == nil && defaults != nil && defaults.OpenAIRequestTimezone != "" {
		input.OpenAIRequestTimezone = new(defaults.OpenAIRequestTimezone)
	}
	if choices.ProtectionEnabled != nil {
		input.ProtectionEnabled = *choices.ProtectionEnabled
	} else if defaults != nil {
		input.ProtectionEnabled = defaults.ProtectionEnabled
	}
	// 兼容旧客户端字段，但打票选择只由平台决定，用户提交值不能覆盖。
	input.CodexTicketEnabled = nil
	if input.Platform != service.PlatformOpenAI || input.Type != service.AccountTypeOAuth {
		return
	}
	input.CodexTicketEnabled = new(true)
	if defaults == nil {
		return
	}
	input.CodexTicketEnabled = new(defaults.CodexTicketEnabled)
	if input.PrismBrowserEnabled == nil && input.PrismBrowserModels == nil && choices.PrismBrowserEnabled == nil && choices.PrismBrowserModels == nil {
		input.PrismBrowserEnabled = new(defaults.PrismBrowserEnabled)
		models := append([]string{}, defaults.PrismBrowserModels...)
		input.PrismBrowserModels = &models
	}
	account := &service.Account{Platform: input.Platform, Type: input.Type, Credentials: input.Credentials}
	// 与后台导入一致：显式填写任一 BPS 字段时，整个配置族使用当次提交值。
	if input.ExcelBPSEnabled != nil || input.ExcelBPSOptions != nil || choices.ExcelBPSEnabled != nil || choices.ExcelBPSOptions != nil || account.IsOpenAIAgentIdentity() || account.IsOpenAIPersonalAccessToken() ||
		!(&service.Account{Platform: input.Platform, Type: input.Type, Credentials: input.Credentials, Extra: map[string]any{"openai_excel_bps": true}}).IsExcelBPSEnabled() {
		return
	}
	input.ExcelBPSEnabled = new(defaults.ExcelBPSEnabled)
	if defaults.ExcelBPSEnabled {
		options := defaults.ExcelBPSOptions
		if options.Models != nil {
			models := slices.Clone(*options.Models)
			options.Models = &models
		}
		input.ExcelBPSOptions = &options
	}
}
