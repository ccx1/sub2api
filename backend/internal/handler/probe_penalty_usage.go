package handler

import (
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

func rewriteProbeUsage(body []byte, result *service.ForwardResult) ([]byte, error) {
	if result == nil || result.ProbePenalty == nil {
		return body, nil
	}
	prefix := ""
	if kind := gjson.GetBytes(body, "type").String(); kind == "response.completed" || kind == "response.incomplete" {
		prefix = "response."
	}
	original := gjson.GetBytes(body, prefix+"usage")
	if !original.Exists() {
		original = gjson.Parse("null")
	}
	body, err := sjson.SetRawBytes(body, prefix+"upstream_usage", []byte(original.Raw))
	if err != nil {
		return nil, err
	}
	// Preserve all input/cache details from the existing protocol converter.
	output := "output_tokens"
	if gjson.GetBytes(body, prefix+"object").String() == "chat.completion" || gjson.GetBytes(body, "object").String() == "chat.completion.chunk" {
		output = "completion_tokens"
	}
	body, err = sjson.SetBytes(body, prefix+"usage."+output, result.ProbePenalty.BillingOutputTokens)
	if err != nil {
		return nil, err
	}
	if original.Get("total_tokens").Exists() {
		body, err = sjson.SetBytes(body, prefix+"usage.total_tokens", original.Get("total_tokens").Int()-original.Get(output).Int()+int64(result.ProbePenalty.BillingOutputTokens))
		if err != nil {
			return nil, err
		}
	}
	if gjson.GetBytes(body, "type").String() == "message_delta" || gjson.GetBytes(body, "type").String() == "message" {
		for key, value := range map[string]int{"input_tokens": result.Usage.InputTokens, "cache_creation_input_tokens": result.Usage.CacheCreationInputTokens, "cache_read_input_tokens": result.Usage.CacheReadInputTokens} {
			body, err = sjson.SetBytes(body, "usage."+key, value)
			if err != nil {
				return nil, err
			}
		}
	}
	metadata := map[string]any{"usage_kind": "billing_equivalent", "probe_penalty": result.ProbePenalty}
	return sjson.SetBytes(body, prefix+"billing", metadata)
}
