package service

import (
	"context"
	"encoding/json"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"strings"
)

// AccountTestReasoning exposes only reasoning levels proven by model metadata.
type AccountTestReasoning struct {
	SupportedReasoningLevels []string `json:"supported_reasoning_levels"`
	DefaultReasoningLevel    string   `json:"default_reasoning_level"`
}

func (s *AccountTestService) GetAccountTestReasoning(ctx context.Context, account *Account, modelID string) AccountTestReasoning {
	result := AccountTestReasoning{SupportedReasoningLevels: []string{}}
	if account == nil {
		return result
	}
	target := strings.TrimSpace(modelID)
	if !account.IsOpenAIPassthroughEnabled() {
		target = account.GetMappedModel(target)
	}
	if account.IsExcelBPSEnabledForModel(modelID) && s != nil && s.openaiGatewayService != nil {
		response, err := s.openaiGatewayService.FetchExcelBPSModelsList(ctx, account)
		if err != nil || response == nil {
			return result
		}
		var catalog struct {
			Data []openai.Model `json:"data"`
		}
		if json.Unmarshal(response.Body, &catalog) != nil {
			return result
		}
		for _, model := range catalog.Data {
			if model.ID == target {
				result.SupportedReasoningLevels = append([]string{}, model.ReasoningEfforts...)
				if len(result.SupportedReasoningLevels) > 0 {
					result.DefaultReasoningLevel = result.SupportedReasoningLevels[0]
				}
				return result
			}
		}
		return result
	}
	if metadata, ok := account.GetUpstreamModelMetadata(target); ok {
		if value, known := accountTestReasoningFromMetadata(metadata); known {
			return value
		}
	}
	// Discovery may have been refreshed into the shared cache but not projected
	// into account metadata yet. Fetching here is best effort; the cached metadata
	// remains the deterministic fallback when upstream is unavailable.
	if s != nil && s.openaiGatewayService != nil && account.IsOpenAI() {
		response, err := s.openaiGatewayService.FetchOpenAIModelsList(ctx, account)
		if err == nil && response != nil {
			_, metadata, parseErr := extractUpstreamModelCatalog(response.Body, false)
			if parseErr == nil {
				if value, known := accountTestReasoningFromMetadata(metadata[target]); known {
					return value
				}
			}
		}
	}
	// Configured model descriptors are authoritative for local models; unknown
	// models intentionally return an empty list so the UI does not guess.
	descriptor := newConfiguredCodexModelDescriptor(target)
	for _, level := range descriptor.SupportedReasoningLevels {
		if level.Effort != "none" {
			result.SupportedReasoningLevels = append(result.SupportedReasoningLevels, level.Effort)
		}
	}
	if len(result.SupportedReasoningLevels) > 0 && descriptor.DefaultReasoningLevel != nil {
		result.DefaultReasoningLevel = *descriptor.DefaultReasoningLevel
	}
	return result
}

func accountTestReasoningFromMetadata(metadata UpstreamModelMetadata) (AccountTestReasoning, bool) {
	result := AccountTestReasoning{SupportedReasoningLevels: []string{}}
	if metadata.Reasoning != nil && !*metadata.Reasoning {
		return result, true
	}
	levels := normalizeReasoningLevels(metadata.SupportedReasoningLevels)
	if len(levels) == 0 {
		return result, false
	}
	result.SupportedReasoningLevels = levels
	result.DefaultReasoningLevel = levels[0]
	for _, level := range levels {
		if level == normalizeReasoningLevel(metadata.DefaultReasoningLevel) {
			result.DefaultReasoningLevel = level
			break
		}
	}
	return result, true
}
