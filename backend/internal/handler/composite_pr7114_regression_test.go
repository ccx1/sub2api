//go:build unit

package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// 本地换组后按实际选中组计价：目标渠道存在时不得丢失或误用主组渠道，
// 目标组未配置渠道时按既有规则计价，且不修改原认证快照。
func TestClaudeCodeOnlyFallback_PreservesSelectedGroupChannelAttribution(t *testing.T) {
	for _, scenario := range []struct {
		name    string
		channel bool
		rename  string
	}{
		{name: "target_without_channel"},
		{name: "target_with_channel", channel: true},
		{name: "target_with_model_rename", channel: true, rename: "claude-opus-4-5"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			withTargetChannel := scenario.channel
			wantBillingModel := "claude-sonnet-4-5"
			wantBillingSource := service.BillingModelSourceRequested
			if scenario.rename != "" {
				wantBillingModel = scenario.rename
				wantBillingSource = service.BillingModelSourceChannelMapped
			}
			gin.SetMode(gin.TestMode)

			primaryID := int64(8301)
			fallbackID := int64(8302)
			primaryGroup := &service.Group{
				ID:              primaryID,
				Name:            "ant-primary-ch",
				Platform:        service.PlatformAnthropic,
				Status:          service.StatusActive,
				Hydrated:        true,
				ClaudeCodeOnly:  true,
				FallbackGroupID: &fallbackID,
			}
			fallbackGroup := &service.Group{
				ID:       fallbackID,
				Name:     "ant-fallback-no-ch",
				Platform: service.PlatformAnthropic,
				Status:   service.StatusActive,
				Hydrated: true,
			}

			fallbackAcc := &service.Account{
				ID:          8310,
				Name:        "ant-fb-acc",
				Platform:    service.PlatformAnthropic,
				Type:        service.AccountTypeAPIKey,
				Status:      service.StatusActive,
				Schedulable: true,
				Concurrency: 2,
				GroupIDs:    []int64{fallbackID},
				Credentials: map[string]any{
					"api_key":       "sk-ant-fb",
					"base_url":      "https://anthropic-fb.example",
					"model_mapping": map[string]any{"claude-sonnet-4-5": "claude-haiku-4-5", "claude-opus-4-5": "claude-opus-4-5"},
				},
			}

			cfg := &config.Config{RunMode: config.RunModeSimple}
			cfg.Security = config.SecurityConfig{URLAllowlist: config.URLAllowlistConfig{Enabled: false}}

			gwUpstream := &compositePoolFakeUpstream{
				respond: func(_ compositePoolUpstreamCall, _ int) *http.Response {
					return anthropicMessagesOKResponse()
				},
			}
			groupRepo := &multiGroupStubRepo{byID: map[int64]*service.Group{
				primaryID:  primaryGroup,
				fallbackID: fallbackGroup,
			}}
			schedCache := &platformScopedSchedulerCache{fakeSchedulerCache{accounts: []*service.Account{fallbackAcc}}}
			snap := service.NewSchedulerSnapshotService(schedCache, nil, nil, nil, nil)
			bs := service.NewBillingService(cfg, nil)
			usageRepo := &compositePoolUsageLogRepo{}

			channels := []service.Channel{{
				ID:                 991,
				Status:             service.StatusActive,
				GroupIDs:           []int64{primaryID},
				BillingModelSource: service.BillingModelSourceRequested,
			}}
			if withTargetChannel {
				targetChannel := service.Channel{
					ID: 992, Status: service.StatusActive, GroupIDs: []int64{fallbackID},
					BillingModelSource: wantBillingSource,
				}
				if scenario.rename != "" {
					targetChannel.ModelMapping = map[string]map[string]string{
						service.PlatformAnthropic: {"claude-sonnet-4-5": scenario.rename},
					}
				}
				channels = append(channels, targetChannel)
			}
			channelSvc := service.NewChannelService(&poolAttemptFakeChannelRepo{
				channels: channels,
				platforms: map[int64]string{
					primaryID:  service.PlatformAnthropic,
					fallbackID: service.PlatformAnthropic,
				},
			}, nil, nil, nil, nil)
			targetMapping, _ := channelSvc.ResolveChannelMappingAndRestrict(context.Background(), &fallbackID, "claude-sonnet-4-5")
			if withTargetChannel {
				require.EqualValues(t, 992, targetMapping.ChannelID, "fixture实际渠道解析必须命中目标组")
				require.Equal(t, wantBillingSource, targetMapping.BillingModelSource)
				require.Equal(t, scenario.rename != "", targetMapping.Mapped, "有渠道与发生重命名必须分别验证")
				require.Equal(t, wantBillingModel, targetMapping.MappedModel)
			} else {
				require.Zero(t, targetMapping.ChannelID)
			}
			resolver := service.NewModelPricingResolver(channelSvc, bs)

			gwSvc := service.NewGatewayService(
				nil, groupRepo, usageRepo, nil, nil, nil, nil, nil, cfg, snap, nil, bs, nil, nil, nil,
				gwUpstream, service.NewDeferredService(nil, nil, 0), nil, nil, nil, nil, nil, nil, channelSvc, resolver, nil, nil, nil,
			)
			billingCache := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
			t.Cleanup(billingCache.Stop)

			h := &GatewayHandler{
				gatewayService:      gwSvc,
				billingCacheService: billingCache,
				concurrencyHelper:   NewConcurrencyHelper(service.NewConcurrencyService(&fakeConcurrencyCache{}), SSEPingFormatClaude, 0),
				maxAccountSwitches:  3,
				cfg:                 cfg,
			}

			body := `{"model":"claude-sonnet-4-5","max_tokens":32,"messages":[{"role":"user","content":"hi"}]}`
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Request.Header.Set("User-Agent", "curl/8.0")
			apiKey := &service.APIKey{
				ID: 1, UserID: 1, Key: "sk-official-primary-channel", Status: service.StatusActive, GroupID: &primaryID, Group: primaryGroup,
				User: &service.User{ID: 1, Status: service.StatusActive, Concurrency: 5, AllowedGroups: []int64{primaryID}},
			}
			h.apiKeyService = newGatewaySelectionAuthService(cfg, apiKey)
			c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), ctxkey.Group, primaryGroup))
			c.Set(string(middleware2.ContextKeyAPIKey), apiKey)
			c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: 1, Concurrency: 5})

			h.Messages(c)

			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			logs := usageRepo.snapshot()
			require.Len(t, logs, 1)
			require.NotNil(t, logs[0].GroupID)
			require.Equal(t, fallbackID, *logs[0].GroupID, "授权、调度与实际计费必须属于同一选中组")
			require.Equal(t, primaryID, *apiKey.GroupID, "原认证快照不能因请求换组而被修改")
			if withTargetChannel {
				require.NotNil(t, logs[0].ChannelID, "目标组配置渠道后不得清空渠道归属")
				require.EqualValues(t, 992, *logs[0].ChannelID)
				require.NotEqualValues(t, 991, *logs[0].ChannelID, "不得误用主组渠道")
				require.Equal(t, wantBillingModel, logs[0].Model, "遵从目标渠道独立配置的计费来源")
			} else {
				require.Nil(t, logs[0].ChannelID, "目标组未配渠道时不得借用主组渠道")
				require.Equal(t, "claude-sonnet-4-5", logs[0].Model, "无目标渠道时保持已识别公开模型的既有计费语义")
			}
		})
	}
}

// P0-2 回归（2）：ClaudeCodeOnly 降级到配置了显式 CompositeModelRoute（改写 UpstreamModel）
// 的 composite 分组时，首账号 500 后的第 2 轮选号必须按改写后的模型继续选中备号完成 failover。
func TestClaudeCodeOnlyFallback_ExplicitCompositeRouteSecondAttemptFailoverSucceeds(t *testing.T) {
	gin.SetMode(gin.TestMode)

	primaryID := int64(8401)
	fallbackID := int64(8402)
	primaryGroup := &service.Group{
		ID:              primaryID,
		Name:            "ant-primary",
		Platform:        service.PlatformAnthropic,
		Status:          service.StatusActive,
		Hydrated:        true,
		ClaudeCodeOnly:  true,
		FallbackGroupID: &fallbackID,
	}
	fallbackGroup := &service.Group{
		ID:       fallbackID,
		Name:     "comp-explicit-route",
		Platform: service.PlatformComposite,
		Status:   service.StatusActive,
		Hydrated: true,
	}

	acc1 := &service.Account{
		ID:          8411,
		Name:        "ant-acc-1-429",
		Platform:    service.PlatformAnthropic,
		Type:        service.AccountTypeAPIKey,
		Status:      service.StatusActive,
		Schedulable: true,
		Concurrency: 2,
		Priority:    1,
		GroupIDs:    []int64{fallbackID},
		Credentials: map[string]any{
			"api_key":       "sk-ant-1",
			"base_url":      "https://anthropic-1.example",
			"model_mapping": map[string]any{"claude-haiku-4-5": "claude-haiku-4-5"},
		},
	}
	acc2 := &service.Account{
		ID:          8412,
		Name:        "ant-acc-2-ok",
		Platform:    service.PlatformAnthropic,
		Type:        service.AccountTypeAPIKey,
		Status:      service.StatusActive,
		Schedulable: true,
		Concurrency: 2,
		Priority:    2,
		GroupIDs:    []int64{fallbackID},
		Credentials: map[string]any{
			"api_key":       "sk-ant-2",
			"base_url":      "https://anthropic-2.example",
			"model_mapping": map[string]any{"claude-haiku-4-5": "claude-haiku-4-5"},
		},
	}

	cfg := &config.Config{RunMode: config.RunModeSimple}
	cfg.Security = config.SecurityConfig{URLAllowlist: config.URLAllowlistConfig{Enabled: false}}

	gwUpstream := &compositePoolFakeUpstream{
		respond: func(call compositePoolUpstreamCall, _ int) *http.Response {
			if call.AccountID == acc1.ID {
				return &http.Response{
					StatusCode: http.StatusInternalServerError,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"type":"error","error":{"type":"api_error","message":"upstream 500"}}`)),
				}
			}
			return anthropicMessagesOKResponse()
		},
	}
	groupRepo := &multiGroupStubRepo{byID: map[int64]*service.Group{
		primaryID:  primaryGroup,
		fallbackID: fallbackGroup,
	}}
	schedCache := &platformScopedSchedulerCache{fakeSchedulerCache{accounts: []*service.Account{acc1, acc2}}}
	snap := service.NewSchedulerSnapshotService(schedCache, nil, nil, nil, nil)
	bs := service.NewBillingService(cfg, nil)
	usageRepo := &compositePoolUsageLogRepo{}
	sonnetInputPrice, sonnetOutputPrice := 3e-6, 15e-6
	channelSvc := service.NewChannelService(&poolAttemptFakeChannelRepo{
		channels: []service.Channel{{
			ID: 993, Status: service.StatusActive, GroupIDs: []int64{fallbackID},
			BillingModelSource: service.BillingModelSourceRequested,
			ModelPricing: []service.ChannelModelPricing{{
				Platform: service.PlatformAnthropic, Models: []string{"claude-sonnet-4-5"},
				BillingMode: service.BillingModeToken, InputPrice: &sonnetInputPrice, OutputPrice: &sonnetOutputPrice,
			}},
		}},
		platforms: map[int64]string{primaryID: service.PlatformAnthropic, fallbackID: service.PlatformComposite},
	}, nil, nil, nil, nil)

	compositeResolver := service.NewCompositeRouteResolver(&compositeWSRouteRepo{routes: []service.CompositeModelRoute{{
		ID:             1,
		GroupID:        fallbackID,
		PublicModel:    "claude-sonnet-4-5",
		MatchType:      service.CompositeRouteMatchExact,
		TargetPlatform: service.PlatformAnthropic,
		UpstreamModel:  "claude-haiku-4-5",
		Endpoint:       service.CompositeRouteEndpointAny,
		Enabled:        true,
	}}})
	rateLimitSvc := service.NewRateLimitService(nil, nil, cfg, nil, nil)
	gwSvc := service.NewGatewayService(
		nil, groupRepo, usageRepo, nil, nil, nil, nil, nil, cfg, snap, nil, bs, rateLimitSvc, nil, nil,
		gwUpstream, service.NewDeferredService(nil, nil, 0), nil, nil, nil, nil, nil, nil, channelSvc, service.NewModelPricingResolver(channelSvc, bs), compositeResolver, nil, nil,
	)
	billingCache := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(billingCache.Stop)

	h := &GatewayHandler{
		gatewayService:      gwSvc,
		billingCacheService: billingCache,
		concurrencyHelper:   NewConcurrencyHelper(service.NewConcurrencyService(&fakeConcurrencyCache{}), SSEPingFormatClaude, 0),
		maxAccountSwitches:  3,
		cfg:                 cfg,
	}

	body := `{"model":"claude-sonnet-4-5","max_tokens":32,"messages":[{"role":"user","content":"hi"}]}`
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.Header.Set("User-Agent", "curl/8.0")
	apiKey := &service.APIKey{
		ID: 1, UserID: 1, Key: "sk-official-route-failover", Status: service.StatusActive, GroupID: &primaryID, Group: primaryGroup,
		User: &service.User{ID: 1, Status: service.StatusActive, Concurrency: 5, Balance: 10, AllowedGroups: []int64{primaryID}},
	}
	h.apiKeyService = newGatewaySelectionAuthService(cfg, apiKey)
	c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), ctxkey.Group, primaryGroup))
	c.Set(string(middleware2.ContextKeyAPIKey), apiKey)
	c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: 1, Concurrency: 5})
	probe, _ := gin.CreateTestContext(httptest.NewRecorder())
	probe.Request = c.Request.Clone(c.Request.Context())
	routeCtx := service.WithCompositeRouteDecision(c.Request.Context(), service.CompositeRouteDecision{
		Matched: true, GroupID: fallbackID, Source: "route", TargetPlatform: service.PlatformAnthropic,
		PublicModel: "claude-sonnet-4-5", UpstreamModel: "claude-haiku-4-5",
	})
	_, _, routeMapping, _, _, switched := h.syncSelectionEffectiveGroup(probe, apiKey, apiKey,
		c.Request.Context(), service.ChannelMappingResult{ChannelID: 991}, "claude-sonnet-4-5", false,
		newCompositePoolPlatformDenials(), &service.AccountSelectionResult{EffectiveGroup: fallbackGroup, SelectionCtx: routeCtx})
	require.True(t, switched)
	require.True(t, routeMapping.Mapped, "显式route重写标记不能被无模型重命名的渠道清空")
	require.Equal(t, "claude-haiku-4-5", routeMapping.MappedModel)
	require.EqualValues(t, 993, routeMapping.ChannelID)
	require.Equal(t, service.BillingModelSourceRequested, routeMapping.BillingModelSource)
	require.NotNil(t, channelSvc.GetChannelModelPricing(routeCtx, fallbackID, "claude-sonnet-4-5"), "Composite requested模型必须有显式渠道价卡")

	h.Messages(c)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	calls := gwUpstream.snapshot()
	require.Len(t, calls, 2, "must try acc1 (500) then fail over to acc2 using rewritten UpstreamModel")
	require.Equal(t, acc1.ID, calls[0].AccountID)
	require.Equal(t, acc2.ID, calls[1].AccountID)
	for _, call := range calls {
		require.Equal(t, "claude-haiku-4-5", gjson.GetBytes(call.Body, "model").String())
	}
	logs := usageRepo.snapshot()
	require.Len(t, logs, 1)
	require.NotNil(t, logs[0].ChannelID)
	require.EqualValues(t, 993, *logs[0].ChannelID)
	require.Equal(t, "claude-haiku-4-5", logs[0].Model)
	require.Equal(t, "claude-sonnet-4-5", logs[0].RequestedModel)
	require.NotNil(t, logs[0].UpstreamModel)
	require.Equal(t, "claude-haiku-4-5", *logs[0].UpstreamModel)
	require.InDelta(t, 12*sonnetInputPrice, logs[0].InputCost, 1e-12, "输入成本必须使用目标渠道Sonnet价卡")
	require.InDelta(t, 5*sonnetOutputPrice, logs[0].OutputCost, 1e-12, "输出成本必须使用目标渠道Sonnet价卡")
	require.NotNil(t, logs[0].GroupID)
	require.Equal(t, fallbackID, *logs[0].GroupID)
}

// P1-5 回归：ResponsesWebSocket 在 composite 组模型解析为跨平台账号池（如 ["deepseek", "openai"]
// 或 ["grok", "openai"]）时，收窄到支持 WS 的平台正常建连并保留公开模型名，不再误关 1008。
func TestOpenAIResponsesWebSocket_CompositePoolNarrowsAndConnects(t *testing.T) {
	for _, candidates := range [][]string{
		{service.PlatformDeepseek, service.PlatformOpenAI},
		{service.PlatformGrok, service.PlatformOpenAI},
	} {
		t.Run(strings.Join(candidates, "+"), func(t *testing.T) {
			resolver := service.NewCompositeRouteResolver(nil)
			resolver.SetModelOwnershipResolver(func(context.Context, int64, string) (service.CompositeModelOwnership, error) {
				return service.CompositeModelOwnership{
					Matched:               true,
					CandidatePlatforms:    candidates,
					RequiredClaimStrength: service.CompositeClaimExplicit,
				}, nil
			})
			got := runOpenAIResponsesWebSocketUsageLogCase(t, openAIResponsesWSUsageLogCase{
				firstPayload:        `{"type":"response.create","model":"gpt-5.4","input":"hi"}`,
				secondPayload:       `{"type":"response.create","input":"again"}`,
				group:               compositeWSGroup("gpt-5.4"),
				accountPlatform:     service.PlatformOpenAI,
				ingressMode:         service.OpenAIWSIngressModePassthrough,
				compositeResolver:   resolver,
				accountModelMapping: map[string]any{"gpt-5.4": "gpt-5.4"},
			})
			require.Len(t, got.upstreamPayloads, 2)
			for i, payload := range got.upstreamPayloads {
				require.Equal(t, "gpt-5.4", gjson.GetBytes(payload, "model").String())
				require.Equal(t, "gpt-5.4", got.logs[i].RequestedModel)
			}
		})
	}
}
