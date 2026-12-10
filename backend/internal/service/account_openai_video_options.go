package service

import (
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const openAIVideoCreatePathCredential = "openai_video_create_path"

func openAIVideoCreatePath(account *Account) (string, error) {
	if account == nil {
		return "", invalidOpenAIVideoCreatePath()
	}
	return normalizeOpenAIVideoCreatePath(account.Credentials[openAIVideoCreatePathCredential])
}

func invalidOpenAIVideoCreatePath() error {
	return infraerrors.BadRequest("INVALID_OPENAI_VIDEO_CREATE_PATH", "invalid openai_video_create_path: expected /v1/videos or /v1/videos/generations")
}

func normalizeOpenAIVideoCreatePath(raw any) (string, error) {
	if raw == nil {
		return "/v1/videos", nil
	}
	value, ok := raw.(string)
	if ok {
		switch strings.TrimSpace(value) {
		case "", "/v1/videos":
			return "/v1/videos", nil
		case "/v1/videos/generations":
			return "/v1/videos/generations", nil
		}
	}
	return "", invalidOpenAIVideoCreatePath()
}

func validateOpenAIVideoCreatePath(account *Account, credentials map[string]any) error {
	raw, configured := credentials[openAIVideoCreatePathCredential]
	if !configured || raw == nil {
		return nil
	}
	if _, err := normalizeOpenAIVideoCreatePath(raw); err != nil {
		return err
	}
	if account == nil || !account.IsOpenAIApiKey() || account.IsVM2APIExecution() || account.IsShadow() {
		return invalidOpenAIVideoCreatePath()
	}
	return nil
}

func applyOpenAIVideoImportDefault(input *CreateAccountInput, settings *AccountImportSettings) {
	if input.Platform != PlatformOpenAI || input.Type != AccountTypeAPIKey || (&Account{Extra: input.Extra}).IsVM2APIExecution() {
		return
	}
	if _, configured := input.Credentials[openAIVideoCreatePathCredential]; configured {
		return
	}
	if value, configured := settings.Credentials[openAIVideoCreatePathCredential]; configured {
		if input.Credentials == nil {
			input.Credentials = map[string]any{}
		}
		input.Credentials[openAIVideoCreatePathCredential] = value
	}
}
