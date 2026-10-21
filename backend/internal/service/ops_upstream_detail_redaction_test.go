//go:build unit

package service

import (
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestGrokOpsDetailRedactsTextAndEmbeddedCredentials(t *testing.T) {
	svc := &OpenAIGatewayService{cfg: &config.Config{Gateway: config.GatewayConfig{LogUpstreamErrorBody: true, LogUpstreamErrorBodyMaxBytes: 2048}}}
	for _, raw := range []string{
		"provider denied\nAuthorization: Bearer synthetic-token\nCookie: session=synthetic-cookie; second=other-cookie",
		`{"error":"provider denied Authorization: Bearer synthetic-token Cookie: session=synthetic-cookie"}`,
		`{"error":{"message":"provider denied: {\"access_token\":\"synthetic-token\",\"cookie\":\"synthetic-cookie\"}"}}`,
	} {
		detail := svc.opsUpstreamErrorDetail([]byte(raw))
		require.Contains(t, detail, "provider denied")
		require.NotContains(t, detail, "synthetic-token")
		require.NotContains(t, detail, "synthetic-cookie")
		require.NotContains(t, detail, "other-cookie")
	}
}

func TestGrokOpsDetailRedactsRepeatedJSONStrings(t *testing.T) {
	svc := &OpenAIGatewayService{cfg: &config.Config{Gateway: config.GatewayConfig{LogUpstreamErrorBody: true, LogUpstreamErrorBodyMaxBytes: 2048}}}
	for _, depth := range []int{0, 2, 4} {
		encoded, err := json.Marshal(map[string]string{"authorization": "synthetic-token", "x-api-key": "synthetic-key", "cookie": "synthetic-cookie"})
		require.NoError(t, err)
		for range depth {
			encoded, err = json.Marshal(map[string]string{"nested": string(encoded)})
			require.NoError(t, err)
		}
		raw, err := json.Marshal(map[string]string{"reason": "provider denied", "error": string(encoded)})
		require.NoError(t, err)
		detail := svc.opsUpstreamErrorDetail(raw)
		require.Contains(t, detail, "provider denied")
		require.NotContains(t, detail, "synthetic-token")
		require.NotContains(t, detail, "synthetic-key")
		require.NotContains(t, detail, "synthetic-cookie")
	}
}
