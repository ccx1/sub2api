package service

import (
	"context"
	"log/slog"
	"time"
)

func recordSmartProtocolDecision(ctx context.Context, d openAISmartProtocolDecision) {
	// Fixed enum values and numeric aggregates only. No caller-supplied labels.
	slog.InfoContext(ctx, "openai_smart_protocol_decision", "ingress_protocol", "ws", "upstream_protocol", d.Protocol, "candidate_protocol", d.Candidate, "mode", d.Mode, "reason", d.Reason, "prediction_source", d.Source, "predicted_output", d.PredictedOutput, "samples", d.Samples)
}

func (s *OpenAIGatewayService) wrapSmartProtocolHooks(ctx context.Context, account *Account, smartSession *openAISmartProtocolSession, hooks *OpenAIWSIngressHooks) *OpenAIWSIngressHooks {
	if smartSession == nil {
		return hooks
	}

	prior := hooks
	wrapped := OpenAIWSIngressHooks{}
	if prior != nil {
		wrapped = *prior
	}
	wrapped.AfterTurn = func(turn int, result *OpenAIForwardResult, err error) {
		if result != nil {
			if err == nil && !result.UsageUnavailable && result.UpstreamTerminalEvent == "response.completed" {
				effort := ""
				if result.ReasoningEffort != nil {
					effort = *result.ReasoningEffort
				}
				model := result.UpstreamModel
				if model == "" {
					model = normalizeOpenAIModelForUpstream(account, account.GetMappedModel(result.Model))
				}
				key := smartProtocolKey(account, []byte(`{"model":""}`), smartSession.Decision.Protocol)
				key.Model, key.Effort = model, effort
				s.smartProtocolHistory.observe(key, result.Usage.OutputTokens, time.Now())
			}
		}
		if prior != nil && prior.AfterTurn != nil {
			prior.AfterTurn(turn, result, err)
		}
	}
	recordSmartProtocolDecision(ctx, smartSession.Decision)
	return &wrapped
}
