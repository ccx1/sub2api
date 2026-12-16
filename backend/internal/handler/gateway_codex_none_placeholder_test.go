//go:build unit

package handler

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	middleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestOpenAIResponsesCodexNonePlaceholderKeyPolicy(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, forced := range []string{"", "none", "high"} {
		t.Run("fixed="+forced, func(t *testing.T) {
			response := `{"id":"resp_codex_none","model":"gpt-6.3-astra","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":10,"output_tokens":1}}`
			upstream := newAstraProCapturedUpstream(&http.Response{
				StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}},
				Body: io.NopCloser(strings.NewReader(response)),
			})
			account := service.Account{
				ID: 1, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
				Status: service.StatusActive, Schedulable: true,
				Credentials: map[string]any{"api_key": "test-key", "base_url": "https://relay.example"},
			}
			usage := &openAIWSUsageHandlerUsageLogRepoStub{created: make(chan *service.UsageLog, 1)}
			cfg := &config.Config{RunMode: config.RunModeSimple}
			billing := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
			t.Cleanup(billing.Stop)
			gateway := service.NewOpenAIGatewayService(
				&openAIWSUsageHandlerAccountRepoStub{account: account}, nil, usage, nil, nil, nil, nil, nil, cfg,
				nil, nil, service.NewBillingService(cfg, nil), nil, billing, upstream, &service.DeferredService{},
				nil, nil, nil, nil, nil, nil, nil,
			)
			h := NewOpenAIGatewayHandler(gateway, service.NewConcurrencyService(nil), billing,
				service.NewAPIKeyService(nil, nil, nil, nil, nil, nil, cfg), nil, nil, nil, nil, cfg)
			c, recorder := newAstraProFailoverContext(t, `{"model":"gpt-6.3-astra","input":"hello","reasoning":{"effort":"none"}}`)
			c.Request.Header.Set("User-Agent", "codex_cli_rs/0.149.0")
			key := c.MustGet(string(middleware.ContextKeyAPIKey)).(*service.APIKey)
			key.ReasoningEffort = forced
			h.Responses(c)
			_, _, bodies := upstream.snapshot()
			if forced == "none" {
				require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
				require.Contains(t, recorder.Body.String(), "does not support reasoning effort")
				require.Empty(t, bodies)
				require.Empty(t, usage.created)
				return
			}
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
			require.Len(t, bodies, 1)
			require.Equal(t, forced, gjson.GetBytes(bodies[0], "reasoning.effort").String())
			require.Contains(t, recorder.Body.String(), "resp_codex_none")
			require.Len(t, usage.created, 1)
		})
	}
}
