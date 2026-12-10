package service

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

func resolveAnthropicOAuthAddress(ctx context.Context, settings *SettingService, account *Account, key, fallback string) (string, error) {
	if account == nil || !account.IsOAuth() || account.IsCustomBaseURLEnabled() {
		return fallback, nil
	}
	return settings.ResolveOAuthAddress(ctx, key, fallback)
}

// Responses 的 HTTP、WS、compact 和图片请求共用同一地址，派生端点只改路径。
func resolveOpenAIOAuthAddress(ctx context.Context, settings *SettingService, account *Account, fallback string) (string, error) {
	if account == nil || !account.UsesOpenAICodexProtocol() ||
		(account.Platform != "" && account.Platform != PlatformOpenAI) || account.IsCustomBaseURLEnabled() {
		return fallback, nil
	}
	imagesBase := strings.TrimSuffix(chatgptCodexURL, "/responses")
	if fallback != chatgptCodexURL && !strings.HasPrefix(fallback, chatgptCodexURL+"/") &&
		!strings.HasPrefix(fallback, imagesBase+"/images/") {
		return fallback, nil
	}
	base, err := settings.ResolveOAuthAddress(ctx, "openai.responses", chatgptCodexURL)
	if err != nil {
		return "", err
	}
	if base == chatgptCodexURL {
		return fallback, nil
	}
	if fallback == chatgptCodexURL {
		return base, nil
	}
	target, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(fallback, chatgptCodexURL+"/") {
		return oauthAddressWithEscapedPath(target, strings.TrimRight(target.EscapedPath(), "/")+strings.TrimPrefix(fallback, chatgptCodexURL))
	}
	if strings.HasPrefix(fallback, imagesBase+"/images/") {
		escapedPath := strings.TrimRight(target.EscapedPath(), "/")
		index := strings.LastIndex(escapedPath, "/")
		if index < 0 {
			return "", errors.New("OAuth Responses address has no parent path for images")
		}
		return oauthAddressWithEscapedPath(target, escapedPath[:index]+strings.TrimPrefix(fallback, imagesBase))
	}
	return fallback, nil
}

func oauthAddressWithEscapedPath(target *url.URL, escapedPath string) (string, error) {
	path, err := url.PathUnescape(escapedPath)
	if err != nil {
		return "", err
	}
	target.Path, target.RawPath = path, escapedPath
	return target.String(), nil
}

func applyOpenAIOAuthRequestAddress(settings *SettingService, account *Account, req *http.Request) error {
	if req == nil || req.URL == nil {
		return nil
	}
	target, err := resolveOpenAIOAuthAddress(req.Context(), settings, account, req.URL.String())
	if err != nil {
		return err
	}
	if target == req.URL.String() {
		return nil
	}
	parsed, err := url.Parse(target)
	if err != nil {
		return err
	}
	// Cookie 票据只绑定签发域，地址覆盖不能把它转发给新的主机。
	if req.Header.Get("Cookie") != "" && !strings.EqualFold(parsed.Hostname(), req.URL.Hostname()) {
		return errors.New("OAuth address override cannot forward cookies to another host")
	}
	req.URL, req.Host = parsed, parsed.Host
	return nil
}
