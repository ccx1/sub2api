package bepusdt

import (
	"net/url"
	"regexp"
	"strings"

	beconf "github.com/v03413/bepusdt/app/conf"
	"github.com/v03413/bepusdt/app/model"
)

var statusURL = regexp.MustCompile(`https?://[^\s"'<>]+`)

func publicDiagnostic(value string) string {
	for _, key := range []model.ConfKey{model.RpcEndpointTronGridApiKey, model.RateSyncCoingeckoApiKey, model.ApiAuthToken} {
		if secret := model.GetC(key); secret != "" {
			value = strings.ReplaceAll(value, secret, "[secret]")
		}
	}
	return statusURL.ReplaceAllStringFunc(value, func(raw string) string {
		u, err := url.Parse(raw)
		if err != nil {
			return "[endpoint]"
		}
		return u.Scheme + "://" + u.Hostname()
	})
}

func PublicStats() map[string]beconf.Info {
	stats := beconf.GetStats()
	for key, stat := range stats {
		stat.Error, stat.Endpoint = publicDiagnostic(stat.Error), publicDiagnostic(stat.Endpoint)
		stats[key] = stat
	}
	return stats
}
