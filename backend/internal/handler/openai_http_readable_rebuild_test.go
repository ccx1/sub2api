//go:build unit

package handler

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const httpReadableRebuildInput = `{"model":"gpt-6-astra","input":[{"role":"user","content":"readable user request"},{"type":"agent_message","author":"fixture-parent","recipient":"fixture-child","content":[{"type":"input_text","text":"fixture envelope"},{"type":"encrypted_content","encrypted_content":"fixture-opaque-reference"}]}]}`

type httpReadableRebuildCapture struct {
	mu       sync.Mutex
	requests []string
	owners   []string
}

func (r *httpReadableRebuildCapture) record(req *http.Request) int {
	body, _ := io.ReadAll(req.Body)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.requests = append(r.requests, string(body))
	r.owners = append(r.owners, req.Header.Get("Authorization"))
	return len(r.requests)
}

func newHTTPReadableRebuildHandler(t *testing.T, enabled bool) (*OpenAIGatewayHandler, []service.Account, *httpReadableRebuildCapture, *contentModerationHandlerSettingRepo) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	captured := &httpReadableRebuildCapture{}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		generation := captured.record(req)
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"id":"resp_readable_fixture_%d","status":"completed","model":"gpt-6-astra","output":[],"usage":{"input_tokens":20,"output_tokens":1}}`, generation)
	}))
	t.Cleanup(provider.Close)
	target, err := url.Parse(provider.URL)
	require.NoError(t, err)
	accounts := []service.Account{
		{ID: 51, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, Status: service.StatusActive, Schedulable: true, Priority: 0, GroupIDs: []int64{3131}, Credentials: map[string]any{"api_key": "fixture-owner-a", "base_url": "https://fixture.example"}},
		{ID: 52, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, Status: service.StatusActive, Schedulable: false, Priority: 1, GroupIDs: []int64{3131}, Credentials: map[string]any{"api_key": "fixture-owner-b", "base_url": "https://fixture.example"}},
	}
	repo := openAIImagesFailoverAccountRepo{accounts: accounts}
	settings := &contentModerationHandlerSettingRepo{values: map[string]string{
		service.SettingKeyOpenAI409OmitEncryptedHistoryEnabled: fmt.Sprint(enabled),
	}}
	cfg := &config.Config{RunMode: config.RunModeSimple}
	cfg.Default.RateMultiplier = 1
	upstream := moderationLoopbackUpstream{&nativeImageRouteUpstream{target: target, client: provider.Client()}}
	set := service.NewSettingService(settings, nil)
	billing := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(billing.Stop)
	gateway := service.NewOpenAIGatewayService(repo, nil, nil, nil, nil, nil, nil, nil, cfg, nil, nil, service.NewBillingService(cfg, nil), nil, billing, upstream, &service.DeferredService{}, nil, nil, nil, nil, nil, set, nil)
	t.Cleanup(gateway.CloseOpenAIWSPool)
	h := NewOpenAIGatewayHandler(gateway, service.NewConcurrencyService(nil), billing, service.NewAPIKeyService(nil, nil, nil, nil, nil, nil, cfg), nil, nil, nil, nil, cfg)
	return h, accounts, captured, settings
}

func performHTTPReadableRebuild(t *testing.T, handler *OpenAIGatewayHandler) *httptest.ResponseRecorder {
	t.Helper()
	c, recorder := newOpenAIResponsesFailoverTestContext(t, context.Background())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(httpReadableRebuildInput))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.Header.Set("Session_id", "readable-rebuild-fixture-session")
	key, ok := middleware2.GetAPIKeyFromContext(c)
	require.True(t, ok)
	key.UserID = key.User.ID
	handler.Responses(c)
	return recorder
}

func TestHTTPReadableRebuildReselectsOnlyBeforeAnyUpstreamDispatch(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprint(enabled), func(t *testing.T) {
			handler, accounts, captured, _ := newHTTPReadableRebuildHandler(t, enabled)
			first := performHTTPReadableRebuild(t, handler)
			require.Equal(t, http.StatusOK, first.Code, first.Body.String())
			require.Len(t, captured.requests, 1)
			require.Equal(t, "Bearer fixture-owner-a", captured.owners[0])
			accounts[0].Schedulable, accounts[1].Schedulable = false, true
			second := performHTTPReadableRebuild(t, handler)
			if !enabled {
				require.Len(t, captured.requests, 1, "disabled policy must retain original ownership and send no new generation")
				require.Equal(t, http.StatusConflict, second.Code, second.Body.String())
				return
			}
			require.Equal(t, http.StatusOK, second.Code, second.Body.String())
			require.Len(t, captured.requests, 2)
			require.Equal(t, "Bearer fixture-owner-b", captured.owners[1])
			require.NotContains(t, captured.requests[1], "fixture-opaque-reference")
			require.Contains(t, captured.requests[1], "readable user request")
			require.False(t, accounts[0].Schedulable, "rebuilding never reenables the manually stopped account")
		})
	}
}

func TestHTTPReadableRebuildRunsRestoredBodyAuditBeforeReselection(t *testing.T) {
	handler, accounts, captured, settings := newHTTPReadableRebuildHandler(t, true)
	first := performHTTPReadableRebuild(t, handler)
	require.Equal(t, http.StatusOK, first.Code, first.Body.String())
	accounts[0].Schedulable, accounts[1].Schedulable = false, true
	var auditBodies []string
	audit := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		auditBodies = append(auditBodies, string(body))
		score := "0.01"
		if len(auditBodies) > 1 {
			score = "0.99"
		}
		_, _ = fmt.Fprintf(w, `{"results":[{"category_scores":{"sexual":%s}}]}`, score)
	}))
	t.Cleanup(audit.Close)
	settings.values[service.SettingKeyRiskControlEnabled] = "true"
	settings.values[service.SettingKeyContentModerationConfig] = fmt.Sprintf(`{"enabled":true,"mode":"pre_block","all_groups":true,"sample_rate":100,"base_url":%q,"api_keys":["fixture"],"thresholds":{"sexual":0.5}}`, audit.URL)
	handler.contentModerationService = service.NewContentModerationService(settings, &contentModerationHandlerTestRepo{}, nil, nil, nil, nil, nil, nil)
	second := performHTTPReadableRebuild(t, handler)
	require.Equal(t, http.StatusForbidden, second.Code, second.Body.String())
	require.Len(t, captured.requests, 1, "restored audit denial must precede the new generation")
	require.Len(t, auditBodies, 2, "the restored request must not reuse the pre-rebuild audit-completed flag")
	require.Contains(t, gjson.Get(auditBodies[1], "input").String(), "readable user request")
}
