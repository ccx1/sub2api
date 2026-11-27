package service

import (
	"encoding/json"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"strconv"
)

const OpenAIUploadTimeoutExtraKey = "openai_upload_timeout_seconds"

func openAIUploadTimeoutValue(raw any) (int, bool) {
	var value float64
	switch v := raw.(type) {
	case int:
		value = float64(v)
	case int64:
		value = float64(v)
	case float64:
		value = v
	case json.Number:
		parsed, err := strconv.ParseFloat(string(v), 64)
		if err != nil {
			return 0, false
		}
		value = parsed
	default:
		return 0, false
	}
	if !(value >= 0 && value <= 1800) || value != float64(int(value)) {
		return 0, false
	}
	return int(value), true
}

func ValidateOpenAIUploadTimeoutExtra(platform string, extra map[string]any) error {
	raw, exists := extra[OpenAIUploadTimeoutExtraKey]
	if !exists || raw == nil {
		return nil
	}
	if _, ok := openAIUploadTimeoutValue(raw); !ok || platform != PlatformOpenAI {
		return infraerrors.BadRequest("INVALID_OPENAI_UPLOAD_TIMEOUT", "OpenAI 上传超时必须是 0–1800 的整数，空值继承全局设置")
	}
	return nil
}
