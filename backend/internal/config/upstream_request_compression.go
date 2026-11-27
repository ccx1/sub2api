package config

import (
	"fmt"
	"net/url"
	"strings"

	"golang.org/x/net/http/httpguts"
)

func validateUpstreamRequestCompression(gateway GatewayConfig) error {
	switch gateway.OpenAICodexRequestCompression {
	case "", "zstd", "gzip", "off":
	default:
		return fmt.Errorf("gateway.openai_codex_request_compression must be zstd, gzip, or off")
	}
	origins := make(map[string]struct{}, len(gateway.UpstreamRequestCompression))
	for _, rule := range gateway.UpstreamRequestCompression {
		u, err := url.Parse(rule.Origin)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
			!httpguts.ValidHostHeader(u.Host) || rule.Origin != u.Scheme+"://"+u.Host {
			return fmt.Errorf("gateway.upstream_request_compression requires exact HTTP origins without credentials, path or query")
		}
		if rule.Encoding != "zstd" && rule.Encoding != "gzip" && rule.Encoding != "off" {
			return fmt.Errorf("gateway.upstream_request_compression encodings must be zstd, gzip, or off")
		}
		key := strings.ToLower(rule.Origin)
		if _, found := origins[key]; found {
			return fmt.Errorf("gateway.upstream_request_compression contains a duplicate origin")
		}
		origins[key] = struct{}{}
	}
	return nil
}
