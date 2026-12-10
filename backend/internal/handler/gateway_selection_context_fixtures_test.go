//go:build unit

package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type gatewaySelectionAuthRepo struct {
	service.APIKeyRepository
	key *service.APIKey
	err error
}

type gatewaySelectionSettings struct{ service.SettingRepository }

func (gatewaySelectionSettings) GetValue(context.Context, string) (string, error) {
	return "", service.ErrSettingNotFound
}

func (r *gatewaySelectionAuthRepo) GetByKeyForAuth(context.Context, string) (*service.APIKey, error) {
	return r.key, r.err
}

func newGatewaySelectionAuthService(cfg *config.Config, key *service.APIKey) *service.APIKeyService {
	return service.NewAPIKeyService(&gatewaySelectionAuthRepo{key: key}, nil, nil, nil, nil, nil, cfg)
}

type gatewaySelectionSlots struct {
	*fakeConcurrencyCache
	acquired, released  []int64
	users, userReleases int
}

func (s *gatewaySelectionSlots) AcquireAccountSlot(_ context.Context, id int64, _ int, _ string) (bool, error) {
	s.acquired = append(s.acquired, id)
	return true, nil
}

func (s *gatewaySelectionSlots) ReleaseAccountSlot(_ context.Context, id int64, _ string) error {
	s.released = append(s.released, id)
	return nil
}

func (s *gatewaySelectionSlots) AcquireUserSlot(context.Context, int64, int, string) (bool, error) {
	s.users++
	return true, nil
}

func (s *gatewaySelectionSlots) ReleaseUserSlot(context.Context, int64, string) error {
	s.userReleases++
	return nil
}

type gatewaySelectionSubscriptions struct {
	service.UserSubscriptionRepository
	value  *service.UserSubscription
	groups []int64
}

func (r *gatewaySelectionSubscriptions) GetActiveByUserIDAndGroupID(_ context.Context, _, groupID int64) (*service.UserSubscription, error) {
	r.groups = append(r.groups, groupID)
	if r.value == nil {
		return nil, service.ErrSubscriptionNotFound
	}
	return r.value, nil
}

type gatewaySelectionUsers struct {
	service.UserRepository
	user *service.User
}

func (r *gatewaySelectionUsers) GetByID(context.Context, int64) (*service.User, error) {
	return r.user, nil
}

type gatewaySelectionQuotas struct {
	service.UserPlatformQuotaRepository
	platforms []string
}

func (r *gatewaySelectionQuotas) GetByUserPlatform(_ context.Context, userID int64, platform string) (*service.UserPlatformQuotaRecord, error) {
	r.platforms = append(r.platforms, platform)
	if platform != service.PlatformAnthropic {
		return nil, nil
	}
	zero := float64(0)
	now := time.Now()
	return &service.UserPlatformQuotaRecord{UserID: userID, Platform: platform, DailyLimitUSD: &zero, DailyWindowStart: &now}, nil
}

type gatewaySelectionDeniedModels struct {
	service.UserGroupRateRepository
	values map[int64][]string
}

func (r *gatewaySelectionDeniedModels) GetDeniedModelsByUserID(context.Context, int64) (map[int64][]string, error) {
	return r.values, nil
}
func (r *gatewaySelectionDeniedModels) GetDeniedModelsByUserAndGroup(_ context.Context, _, groupID int64) ([]string, error) {
	return r.values[groupID], nil
}

type gatewaySelectionUpstream struct {
	service.HTTPUpstream
	calls                  int
	group                  *service.Group
	body                   []byte
	target, public, mapped string
}

func (u *gatewaySelectionUpstream) DoWithTLS(req *http.Request, _ string, _ int64, _ int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	u.calls++
	u.group, _ = req.Context().Value(ctxkey.Group).(*service.Group)
	u.target, _ = service.ResolvedTargetPlatformFromContext(req.Context())
	u.public, _ = service.RequestedPublicModelFromContext(req.Context())
	u.mapped, _ = service.ResolvedUpstreamModelFromContext(req.Context())
	var err error
	u.body, err = io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: http.StatusBadRequest, Header: http.Header{},
		Body: io.NopCloser(strings.NewReader(`{"error":{"message":"fixture upstream rejection"}}`))}, nil
}

type gatewaySelectionFixture struct {
	h                *GatewayHandler
	c                *gin.Context
	response         *httptest.ResponseRecorder
	source, fallback *service.Group
	key              *service.APIKey
	auth             *gatewaySelectionAuthRepo
	slots            *gatewaySelectionSlots
	upstream         *gatewaySelectionUpstream
	subscriptions    *gatewaySelectionSubscriptions
}

type gatewaySelectionEndpoint struct {
	name, path, body string
	run              func(*GatewayHandler, *gin.Context)
}

func gatewaySelectionEndpoints() []gatewaySelectionEndpoint {
	return []gatewaySelectionEndpoint{
		{"messages", "/v1/messages", `{"model":"claude-sonnet-4-5","max_tokens":10,"messages":[{"role":"user","content":"hello"}]}`, (*GatewayHandler).Messages},
		{"chat", "/v1/chat/completions", `{"model":"claude-sonnet-4-5","messages":[{"role":"user","content":"hello"}]}`, (*GatewayHandler).ChatCompletions},
		{"responses", "/v1/responses", `{"model":"claude-sonnet-4-5","input":"hello"}`, (*GatewayHandler).Responses},
	}
}

func newGatewaySelectionFixture(t *testing.T, endpoint gatewaySelectionEndpoint) *gatewaySelectionFixture {
	t.Helper()
	fallbackID := int64(34102)
	source := &service.Group{ID: 34101, Hydrated: true, Platform: service.PlatformAnthropic, Status: service.StatusActive, ClaudeCodeOnly: true, FallbackGroupID: &fallbackID}
	fallback := &service.Group{ID: fallbackID, Hydrated: true, Platform: service.PlatformAnthropic, Status: service.StatusActive, IsExclusive: true}
	key := &service.APIKey{ID: 34104, UserID: 34103, Key: "sk-selection-fixture", Status: service.StatusActive,
		GroupID: &source.ID, Group: source, AllowLongContext: true,
		User: &service.User{ID: 34103, Status: service.StatusActive, Balance: 100, Concurrency: 2, AllowedGroups: []int64{source.ID}}}
	account := &service.Account{ID: 34107, Platform: service.PlatformAnthropic, Type: service.AccountTypeAPIKey, Status: service.StatusActive, Schedulable: true, Concurrency: 1,
		Credentials: map[string]any{"api_key": "fixture-key", "base_url": "https://fixture.example"}, GroupIDs: []int64{fallbackID},
		AccountGroups: []service.AccountGroup{{AccountID: 34107, GroupID: fallbackID}}}
	scheduler := &groupScopedSchedulerCache{fakeSchedulerCache: &fakeSchedulerCache{accounts: []*service.Account{account}}}
	slots := &gatewaySelectionSlots{fakeConcurrencyCache: &fakeConcurrencyCache{}}
	concurrency := service.NewConcurrencyService(slots)
	upstream := &gatewaySelectionUpstream{}
	cfg := &config.Config{RunMode: config.RunModeSimple}
	settings := service.NewSettingService(gatewaySelectionSettings{}, cfg)
	groups := &groupMapRepo{fakeGroupRepo: &fakeGroupRepo{}, groups: map[int64]*service.Group{source.ID: source, fallback.ID: fallback}}
	subscriptions := &gatewaySelectionSubscriptions{}
	channel := service.NewChannelService(&openAIWSUsageHandlerChannelRepoStub{channels: []service.Channel{
		{ID: 34110, Status: service.StatusActive, GroupIDs: []int64{source.ID}, ModelMapping: map[string]map[string]string{service.PlatformAnthropic: {"claude-sonnet-4-5": "claude-haiku-4-5"}}},
		{ID: 34111, Status: service.StatusActive, GroupIDs: []int64{fallback.ID}, ModelMapping: map[string]map[string]string{service.PlatformAnthropic: {"claude-sonnet-4-5": "claude-opus-4-5"}}},
	}, groupPlatforms: map[int64]string{source.ID: source.Platform, fallback.ID: fallback.Platform}}, nil, nil, nil, nil)
	gw := service.NewGatewayService(nil, groups, nil, nil, nil, subscriptions, nil, nil, cfg,
		service.NewSchedulerSnapshotService(scheduler, nil, nil, nil, nil), concurrency,
		service.NewBillingService(cfg, nil), nil, nil, nil, upstream, &service.DeferredService{}, nil, nil, nil, nil, settings, nil, channel, nil, nil, nil, nil)
	billing := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(billing.Stop)
	auth := &gatewaySelectionAuthRepo{key: key}
	h := &GatewayHandler{gatewayService: gw, billingCacheService: billing, cfg: cfg, maxAccountSwitches: 1,
		apiKeyService:     service.NewAPIKeyService(auth, nil, nil, nil, nil, nil, cfg),
		concurrencyHelper: NewConcurrencyHelper(concurrency, SSEPingFormatClaude, 0)}
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodPost, endpoint.path, strings.NewReader(endpoint.body)).WithContext(context.WithValue(context.Background(), ctxkey.Group, source))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set(string(middleware2.ContextKeyAPIKey), key)
	c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: key.UserID, Concurrency: 2})
	return &gatewaySelectionFixture{h: h, c: c, response: response, source: source, fallback: fallback, key: key, auth: auth, slots: slots, upstream: upstream, subscriptions: subscriptions}
}
