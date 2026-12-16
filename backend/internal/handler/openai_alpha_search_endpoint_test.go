package handler

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type alphaSearchLoopbackUpstream struct {
	service.HTTPUpstream
	client *http.Client
	calls  []int64
}

func (u *alphaSearchLoopbackUpstream) Do(r *http.Request, _ string, accountID int64, _ int) (*http.Response, error) {
	u.calls = append(u.calls, accountID)
	r.Header.Set("X-Fixture-Account", strconv.FormatInt(accountID, 10))
	return u.client.Do(r)
}

func alphaSearchLoopbackHandler(t *testing.T, upstream service.HTTPUpstream, base string) (*OpenAIGatewayHandler, *openAIWSFailoverHandlerAccountRepoStub, *openAIWSUsageHandlerUsageLogRepoStub) {
	t.Helper()
	repo := &openAIWSFailoverHandlerAccountRepoStub{}
	for i := int64(1); i <= 2; i++ {
		account := newPinnedCodexAccount(i, service.StatusActive, true, false)
		account.Concurrency = 0
		account.Credentials["base_url"] = base
		account.Credentials["pool_mode"] = true
		account.Credentials["pool_mode_retry_status_codes"] = []any{404, 405, 500, 502}
		repo.accounts = append(repo.accounts, account)
	}
	cfg := &config.Config{RunMode: config.RunModeSimple}
	usage := &openAIWSUsageHandlerUsageLogRepoStub{created: make(chan *service.UsageLog, 8)}
	billing := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(billing.Stop)
	gateway := service.NewOpenAIGatewayService(repo, nil, usage, nil, nil, nil, nil, nil, cfg,
		nil, nil, service.NewBillingService(cfg, nil), service.NewRateLimitService(repo, nil, cfg, nil, nil), billing, upstream,
		&service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
	h := NewOpenAIGatewayHandler(gateway, service.NewConcurrencyService(nil), billing, &service.APIKeyService{}, nil, nil, nil, nil, cfg)
	h.maxAccountSwitches = 3
	return h, repo, usage
}

func newAlphaSearchLoopbackRequest() (*gin.Context, *httptest.ResponseRecorder) {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/alpha/search", strings.NewReader(`{"model":"gpt-5.6-sol","commands":{"search_query":[{"q":"fixture"}]}}`))
	group := &service.Group{ID: 42, Platform: service.PlatformOpenAI}
	c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{ID: 1, GroupID: &group.ID, Group: group, User: &service.User{ID: 2}})
	c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2})
	return c, rec
}

func TestAlphaSearchEndpointRejectionHandlerActualHTTPFailoverAndExhaustion(t *testing.T) {
	for _, status := range []int{404, 405, 500, 502} {
		for _, success := range []bool{false, true} {
			t.Run(strconv.Itoa(status)+"/success="+strconv.FormatBool(success), func(t *testing.T) {
				const failure = `{"error":{"message":"channel does not support /v1/alpha/search"}}`
				server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					require.Equal(t, "/v1/alpha/search", r.URL.Path)
					if success && r.Header.Get("X-Fixture-Account") == "2" {
						w.Header().Set("Content-Type", "application/json")
						_, _ = io.WriteString(w, alphaSearchSuccess)
						return
					}
					w.Header().Set("Content-Type", "application/problem+json")
					w.WriteHeader(status)
					_, _ = io.WriteString(w, failure)
				}))
				defer server.Close()
				upstream := &alphaSearchLoopbackUpstream{client: server.Client()}
				h, repo, usage := alphaSearchLoopbackHandler(t, upstream, server.URL)
				for range 3 {
					c, rec := newAlphaSearchLoopbackRequest()
					h.AlphaSearch(c)
					if success {
						require.Equal(t, http.StatusOK, rec.Code)
						require.JSONEq(t, alphaSearchSuccess, rec.Body.String())
					} else {
						require.Equal(t, status, rec.Code)
						require.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"))
						require.JSONEq(t, failure, rec.Body.String())
					}
				}
				require.Equal(t, []int64{1, 2, 1, 2, 1, 2}, upstream.calls)
				require.Empty(t, repo.rateLimitedIDs)
				if success {
					require.Len(t, usage.created, 3)
					for range 3 {
						require.Equal(t, int64(2), (<-usage.created).AccountID)
					}
				} else {
					require.Empty(t, usage.created)
				}
			})
		}
	}
}
