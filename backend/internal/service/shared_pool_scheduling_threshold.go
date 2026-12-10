package service

import (
	"encoding/json"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

func sharedInputSchedulingThreshold(in SharedPoolAccountInput) (json.RawMessage, error) {
	raw := in.AccountSchedulingThreshold
	if value, exists := in.Credentials[accountSchedulingThresholdCredentialKey]; exists {
		encoded, err := json.Marshal(value)
		if err != nil {
			return nil, invalidSharedSchedulingThreshold()
		}
		raw = encoded
	}
	if len(raw) == 0 {
		return nil, nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, invalidSharedSchedulingThreshold()
	}
	if value != nil {
		if _, number := value.(float64); !number {
			return nil, invalidSharedSchedulingThreshold()
		}
	}
	if err := validateAccountSchedulingThresholdCredentials(&Account{Platform: in.Platform, Type: in.Type},
		map[string]any{accountSchedulingThresholdCredentialKey: value}); err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func invalidSharedSchedulingThreshold() error {
	return infraerrors.BadRequest("INVALID_ACCOUNT_SCHEDULING_THRESHOLD", "账号自动停调阈值必须为 1 至 100 的整数，或 null 跟随系统")
}

func applySharedCreateGatewayOptions(in SharedPoolAccountInput, credentials, extra map[string]any) error {
	if in.CodexRequestCompression != nil {
		extra["codex_request_compression"] = *in.CodexRequestCompression
	}
	raw, err := sharedInputSchedulingThreshold(in)
	if err != nil {
		return err
	}
	if len(raw) > 0 {
		var value any
		if err := json.Unmarshal(raw, &value); err != nil {
			return err
		}
		credentials[accountSchedulingThresholdCredentialKey] = value
	}
	if in.OpenAIChatSessionID != nil {
		extra[OpenAIChatSessionIDExtraKey] = *in.OpenAIChatSessionID
	}
	return nil
}
