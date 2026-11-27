//go:build unit

package handler

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type probeHTTPUpstream struct {
	service.HTTPUpstream
	client *http.Client
}

func (u probeHTTPUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	return u.client.Do(req)
}
func (u probeHTTPUpstream) DoWithTLS(req *http.Request, proxy string, id int64, concurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, proxy, id, concurrency)
}

func runMinimumChargeHandler(t *testing.T, endpoint, upstream string, repo *imageSettlementHTTPRepo) (*httptest.ResponseRecorder, *imageSettlementUsageRepo, int32) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		require.Equal(t, "/v1/messages", r.URL.Path)
		require.Equal(t, "test-key", r.Header.Get("X-Api-Key"))
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		require.Contains(t, string(body), "claude-sonnet-4.5")
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Request-Id", "minimum-actual-handler")
		_, _ = io.WriteString(w, upstream)
	}))
	t.Cleanup(server.Close)
	cfg := &config.Config{}
	cfg.Gateway.StreamDataIntervalTimeout = 1
	gid := int64(9300)
	group := &service.Group{ID: gid, Hydrated: true, Platform: service.PlatformAnthropic, Status: service.StatusActive, RateMultiplier: 1}
	account := &service.Account{ID: 9301, Platform: service.PlatformAnthropic, Type: service.AccountTypeAPIKey, Status: service.StatusActive, Schedulable: true, Concurrency: 1,
		Credentials: map[string]any{"api_key": "test-key", "base_url": server.URL}, AccountGroups: []service.AccountGroup{{AccountID: 9301, GroupID: gid}},
		Extra: map[string]any{service.AccountProbePenaltyExtraKey: map[string]any{"enabled": true, "minimum_charge": .001}}}
	snapshot := service.NewSchedulerSnapshotService(&fakeSchedulerCache{accounts: []*service.Account{account}}, nil, nil, nil, nil)
	logs := &imageSettlementUsageRepo{}
	billingCache := service.NewBillingCacheService(newHandlerInflightCache(100), nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(billingCache.Stop)
	gw := service.NewGatewayService(nil, &fakeGroupRepo{group: group}, logs, repo, nil, nil, nil, nil, cfg, snapshot, nil, service.NewBillingService(cfg, nil), nil, nil, nil, probeHTTPUpstream{client: server.Client()}, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	h := &GatewayHandler{gatewayService: gw, billingCacheService: billingCache, apiKeyService: service.NewAPIKeyService(nil, nil, nil, nil, nil, nil, cfg), cfg: cfg, maxAccountSwitches: 1,
		concurrencyHelper: NewConcurrencyHelper(service.NewConcurrencyService(&fakeConcurrencyCache{}), SSEPingFormatClaude, 0)}
	body := `{"model":"claude-sonnet-4.5","stream":true,"messages":[{"role":"user","content":"hello"}]}`
	if endpoint == "responses" {
		body = `{"model":"claude-sonnet-4.5","stream":true,"input":"hello"}`
	}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/"+endpoint, bytes.NewBufferString(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.Header.Set("Anthropic-Version", "2023-06-01")
	key := &service.APIKey{ID: 9302, UserID: 9303, GroupID: &gid, Group: group, User: &service.User{ID: 9303, Balance: 100}, Quota: 100}
	c.Set(string(middleware.ContextKeyAPIKey), key)
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 9303})
	switch endpoint {
	case "messages":
		h.Messages(c)
	case "chat/completions":
		h.ChatCompletions(c)
	default:
		h.Responses(c)
	}
	return rec, logs, calls.Load()
}

func TestProbePenaltyThreeActualHandlerProtocols(t *testing.T) {
	for _, endpoint := range []string{"messages", "chat/completions", "responses"} {
		for _, failure := range []bool{false, true} {
			t.Run(endpoint+map[bool]string{false: "/committed", true: "/rollback"}[failure], func(t *testing.T) {
				repo := &imageSettlementHTTPRepo{}
				if failure {
					repo.failure = errors.New("synthetic settlement rollback")
				}
				rec, logs, calls := runMinimumChargeHandler(t, endpoint, compatStreamUsagePartialStream+compatStreamUsageCompletion, repo)
				require.Equal(t, int32(1), calls)
				require.Contains(t, rec.Body.String(), "partial")
				if failure {
					require.Zero(t, repo.settlement)
					require.NotContains(t, rec.Body.String(), "billing_equivalent")
					require.Contains(t, rec.Body.String(), "do not automatically retry")
				} else {
					require.Equal(t, 1, repo.settlement)
					require.Equal(t, .001, repo.lastCmd.BalanceCost)
					require.Equal(t, .001, repo.lastCmd.APIKeyQuotaCost)
					require.Equal(t, 7, logs.lastLog.OutputTokens)
					require.Equal(t, 12, logs.lastLog.InputTokens)
					require.Contains(t, rec.Body.String(), `"usage_kind":"billing_equivalent"`)
					require.Contains(t, rec.Body.String(), `"actual_cost":0.001`)
				}
			})
		}
	}
}

func TestProbePenaltyIncompleteActualHandlersKeepPartialCost(t *testing.T) {
	for _, endpoint := range []string{"messages", "chat/completions", "responses"} {
		t.Run(endpoint, func(t *testing.T) {
			repo := &imageSettlementHTTPRepo{}
			rec, logs, calls := runMinimumChargeHandler(t, endpoint, compatStreamUsagePartialStream, repo)
			require.Equal(t, int32(1), calls)
			require.Equal(t, 1, repo.settlement)
			require.Greater(t, repo.lastCmd.BalanceCost, 0.0)
			require.Less(t, repo.lastCmd.BalanceCost, .001)
			require.NotContains(t, rec.Body.String(), "billing_equivalent")
			require.Contains(t, rec.Body.String(), "partial")
			require.Nil(t, logs.lastLog.CustomerCostDetails)
		})
	}
}

func TestProbePenaltySettlementConfirmationDoesNotMaskCancellation(t *testing.T) {
	w, rec := probeTestWriter(t, false)
	_, err := w.WriteString(`{"type":"message","usage":{"input_tokens":10,"output_tokens":13}}`)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result := probeTestResult()
	err = settleProbePenaltyResponse(ctx, w, result, func(recordCtx context.Context) error {
		require.NoError(t, recordCtx.Err())
		return errors.New("unknown commit")
	})
	require.Error(t, err)
	require.Contains(t, rec.Body.String(), "do not automatically retry")
	require.False(t, strings.Contains(rec.Body.String(), "billing_equivalent"))
}
