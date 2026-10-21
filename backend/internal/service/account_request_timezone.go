package service

import (
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"net/http"
)

const DefaultOpenAIRequestTimezone = "Asia/Singapore"
const openAIRequestTimezoneExtraKey = "openai_request_timezone"

func ValidateOpenAIRequestTimezoneExtra(platform string, extra map[string]any) error {
	raw, exists := extra[openAIRequestTimezoneExtraKey]
	if !exists || raw == nil {
		return nil
	}
	value, ok := raw.(string)
	if !ok || (value != "" && platform != PlatformOpenAI) {
		return infraerrors.New(http.StatusBadRequest, "INVALID_OPENAI_REQUEST_TIMEZONE", "OpenAI account timezone must be an IANA timezone")
	}
	if _, err := NormalizeOpenAIRequestTimezone(value); err != nil {
		return infraerrors.New(http.StatusBadRequest, "INVALID_OPENAI_REQUEST_TIMEZONE", err.Error())
	}
	return nil
}

func (a *Account) OpenAIRequestTimezone() string {
	if a != nil && a.IsOpenAI() {
		value, _ := a.Extra[openAIRequestTimezoneExtraKey].(string)
		if normalized, err := NormalizeOpenAIRequestTimezone(value); err == nil && normalized != "" {
			return normalized
		}
	}
	return DefaultOpenAIRequestTimezone
}
