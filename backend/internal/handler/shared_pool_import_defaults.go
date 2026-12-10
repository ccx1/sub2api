package handler

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

type sharedAccountImportSettings interface {
	GetAccountImportSettings(context.Context) (*service.AccountImportSettings, error)
}

type sharedAccountHostingSettings interface {
	AccountImportHostingProvider(context.Context, string) (string, error)
}

// 只公开共享池允许继承的配置，代理和分组仍由共享池自己的规则决定。
type sharedAccountImportDefaults struct {
	CodexRequestCompression    *bool                   `json:"codex_request_compression,omitempty"`
	AccountSchedulingThreshold json.RawMessage         `json:"account_scheduling_threshold,omitempty"`
	OpenAIChatSessionID        *bool                   `json:"openai_chat_session_id,omitempty"`
	OpenAIRPMLimit             *int                    `json:"openai_rpm_limit,omitempty"`
	WebSearchEmulation         *string                 `json:"web_search_emulation,omitempty"`
	OpenAIImageSizeTiers       []string                `json:"openai_image_size_tiers,omitempty"`
	ImageInputModels           []string                `json:"image_input_models,omitempty"`
	ExecutionMode              string                  `json:"execution_mode"`
	VM2APIConnectionID         string                  `json:"vm2api_connection_id,omitempty"`
	VM2APIProvider             string                  `json:"vm2api_provider,omitempty"`
	OpenAIRequestTimezone      string                  `json:"openai_request_timezone,omitempty"`
	ProtectionEnabled          bool                    `json:"protection_enabled"`
	CodexTicketEnabled         bool                    `json:"codex_ticket_enabled"`
	ExcelBPSEnabled            bool                    `json:"excel_bps_enabled"`
	ExcelBPSOptions            service.ExcelBPSOptions `json:"excel_bps_options"`
	PrismBrowserEnabled        bool                    `json:"prism_browser_enabled"`
	PrismBrowserModels         []string                `json:"prism_browser_models"`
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
	provider := service.ExternalHostingProviderVM2API
	if settings.ExecutionMode == service.AccountExecutionModeVM2API && settings.VM2APIConnectionID != "" {
		if hosting, ok := h.importSettings.(sharedAccountHostingSettings); ok {
			provider, err = hosting.AccountImportHostingProvider(ctx, settings.VM2APIConnectionID)
			if err != nil {
				return nil, err
			}
		}
	}
	return &sharedAccountImportDefaults{
		AccountSchedulingThreshold: sharedImportDefaultSchedulingThreshold(settings.Credentials),
		OpenAIChatSessionID:        sharedImportDefaultChatSessionID(settings.Extra),
		CodexRequestCompression:    sharedImportCodexRequestCompression(settings.Extra),
		OpenAIRPMLimit:             settings.OpenAIRPMLimit,
		WebSearchEmulation:         sharedImportSearchMode(settings.Extra),
		OpenAIImageSizeTiers:       (&service.Account{Extra: settings.Extra}).OpenAIImageSizeTiers(),
		ImageInputModels:           service.AccountDeclaredImageInputModels(&service.Account{Extra: settings.Extra}),
		ExecutionMode:              settings.ExecutionMode, VM2APIConnectionID: settings.VM2APIConnectionID, VM2APIProvider: provider,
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
	if input.Platform == service.PlatformOpenAI && input.Type == service.AccountTypeOAuth && input.CodexRequestCompression == nil {
		if choices.CodexRequestCompression != nil {
			input.CodexRequestCompression = new(*choices.CodexRequestCompression)
		} else if defaults != nil && defaults.CodexRequestCompression != nil {
			input.CodexRequestCompression = new(*defaults.CodexRequestCompression)
		}
	}
	applySharedImportGatewayDefaults(input, defaults, choices)
	if input.Platform == service.PlatformOpenAI && input.ImageInputModels == nil {
		if choices.ImageInputModels != nil {
			input.ImageInputModels = new(slices.Clone(*choices.ImageInputModels))
		} else if defaults != nil && defaults.ImageInputModels != nil {
			input.ImageInputModels = new(slices.Clone(defaults.ImageInputModels))
		}
	}
	if input.Platform == service.PlatformOpenAI && input.Type == service.AccountTypeOAuth && input.OpenAIRPMLimit == nil {
		input.OpenAIRPMLimit = choices.OpenAIRPMLimit
		defer func() {
			if input.OpenAIRPMLimit != nil || defaults == nil || defaults.OpenAIRPMLimit == nil {
				return
			}
			extra := map[string]any{"openai_excel_bps": input.ExcelBPSEnabled != nil && *input.ExcelBPSEnabled, "openai_prism_browser": input.PrismBrowserEnabled != nil && *input.PrismBrowserEnabled}
			if input.ExecutionMode != nil {
				extra[service.AccountExecutionModeExtraKey] = *input.ExecutionMode
			}
			if (&service.Account{Platform: input.Platform, Type: input.Type, Credentials: input.Credentials, Extra: extra}).SupportsOpenAIRPMLimit() {
				input.OpenAIRPMLimit = defaults.OpenAIRPMLimit
			}
		}()
	}
	if input.WebSearchEmulation == nil && input.Type == service.AccountTypeAPIKey && (input.Platform == service.PlatformOpenAI || input.Platform == service.PlatformAnthropic) {
		if choices.WebSearchEmulation != nil {
			input.WebSearchEmulation = new(*choices.WebSearchEmulation)
		} else if defaults != nil && defaults.WebSearchEmulation != nil {
			input.WebSearchEmulation = new(*defaults.WebSearchEmulation)
		}
	}
	if input.Platform == service.PlatformOpenAI && input.OpenAIImageSizeTiers == nil {
		if choices.OpenAIImageSizeTiers != nil {
			input.OpenAIImageSizeTiers = choices.OpenAIImageSizeTiers
		} else if defaults != nil && defaults.OpenAIImageSizeTiers != nil {
			input.OpenAIImageSizeTiers = new(slices.Clone(defaults.OpenAIImageSizeTiers))
		}
	}
	// 用户入口的文件、单次设置和旧客户端都不能覆盖管理员的托管规则。
	input.ExecutionMode, input.VM2APIConnectionID = nil, nil
	eligible := service.VM2APIAccountEligible(&service.Account{Platform: input.Platform, Type: input.Type, Credentials: input.Credentials})
	if defaults != nil && defaults.VM2APIProvider == service.ExternalHostingProviderCPS && input.Platform != service.PlatformOpenAI {
		eligible = false
	}
	if defaults != nil && eligible {
		input.ExecutionMode = new(defaults.ExecutionMode)
	}
	if input.ExecutionMode != nil && *input.ExecutionMode == service.AccountExecutionModeVM2API {
		input.VM2APIConnectionID = new(defaults.VM2APIConnectionID)
		if input.Platform == service.PlatformOpenAI {
			input.CodexTicketEnabled = new(false)
		}
		input.ExcelBPSEnabled, input.PrismBrowserEnabled = new(false), new(false)
		input.ExcelBPSOptions, input.PrismBrowserModels = nil, nil
		input.ProxyURL = nil
		input.ProtectionEnabled = false
		input.WebSearchEmulation = nil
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

func sharedImportSearchMode(extra map[string]any) *string {
	if raw, exists := extra["web_search_emulation"]; exists {
		account := &service.Account{Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, Extra: map[string]any{"web_search_emulation": raw}}
		return new(account.GetWebSearchEmulationMode())
	}
	return nil
}
