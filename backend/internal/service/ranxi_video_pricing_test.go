//go:build unit

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type ranxiVideoPricingRepo struct {
	GroupRepository
	group *Group
	err   error
	calls int
}

func (r *ranxiVideoPricingRepo) GetByIDLite(context.Context, int64) (*Group, error) {
	r.calls++
	return r.group, r.err
}

func ranxiVideoPricingFixture(mode BillingMode, exact bool) (*OpenAIGatewayService, *APIKey, *openAIRecordUsageLogRepoStub, *settlementRecordRepo) {
	logs, ledger := &openAIRecordUsageLogRepoStub{inserted: true}, &settlementRecordRepo{}
	svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(logs, ledger, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
	gid, fallback, fourK := int64(32), 1.51, 6.03
	pricing := &ChannelModelPricing{BillingMode: mode, PerRequestPrice: &fallback}
	if exact {
		pricing.Intervals = []PricingInterval{{TierLabel: "4k", PerRequestPrice: &fourK}}
	}
	cache := newEmptyChannelCache()
	cache.channelByGroupID[gid] = &Channel{ID: gid, Status: StatusActive}
	cache.pricingByGroupModel[channelModelKey{groupID: gid, model: "seedance-2.5"}] = pricing
	cache.loadedAt = time.Now()
	channels := &ChannelService{}
	channels.cache.Store(cache)
	svc.channelService, svc.resolver = channels, NewModelPricingResolver(channels, svc.billingService)
	key := &APIKey{ID: 10, User: &User{ID: 20}, GroupID: &gid, Group: &Group{ID: gid, Platform: PlatformOpenAI, RateMultiplier: 1}}
	return svc, key, logs, ledger
}

func ranxiVideoResult(resolution string) *OpenAIForwardResult {
	return &OpenAIForwardResult{RequestID: "ranxi-video", Model: "seedance-2.5", ResponseID: openAIVideoTaskPrefix + "2014b840-5350-4000-8000-100f38f89d5c",
		VideoCount: 2, VideoDurationSeconds: 30, VideoResolution: resolution, Duration: time.Second}
}

func TestRanxiVideoExact4KChannelPrecedesLegacyPrices(t *testing.T) {
	for _, mode := range []BillingMode{BillingModeVideo, BillingModePerRequest, BillingModeImage} {
		for _, fresh := range []bool{false, true} {
			svc, key, _, _ := ranxiVideoPricingFixture(mode, true)
			legacy := 0.11
			group := &Group{ID: *key.GroupID, Platform: PlatformOpenAI, VideoPrice480P: &legacy,
				VideoModelPrices: map[string]map[string]float64{"seedance-2.5": {"480p": 0.44}}}
			if fresh {
				svc.channelService.groupRepo = &ranxiVideoPricingRepo{group: group}
			} else {
				key.Group = group
			}
			original := key.Group
			want := 12.06
			if mode == BillingModeVideo {
				want *= 30
			}
			cost := svc.calculateOpenAIVideoCost(context.Background(), "seedance-2.5", key, ranxiVideoResult("4k"), 1.25)
			require.InDelta(t, want, cost.TotalCost, 1e-9)
			require.InDelta(t, want*1.25, cost.ActualCost, 1e-9)
			require.Same(t, original, key.Group)
			if mode != BillingModeImage {
				quote, err := svc.QuoteOpenAIVideo(context.Background(), key, "seedance-2.5", "4k")
				require.NoError(t, err)
				quoted, err := quote.CompletionCost(30)
				require.NoError(t, err)
				require.InDelta(t, want, quoted*2, 1e-9)
			}
		}
	}
}

func TestRanxiVideoQuoteAndSettlementLegacyFallback(t *testing.T) {
	for _, resolution := range []string{"480p", "720p", "1080p", "4k"} {
		svc, key, _, _ := ranxiVideoPricingFixture(BillingModeVideo, resolution != "4k")
		legacy := 0.11
		key.Group.VideoPrice480P, key.Group.VideoPrice720P, key.Group.VideoPrice1080P = &legacy, &legacy, &legacy
		quote, err := svc.QuoteOpenAIVideo(context.Background(), key, "seedance-2.5", resolution)
		require.NoError(t, err)
		quoted, err := quote.CompletionCost(30)
		require.NoError(t, err)
		cost := svc.calculateOpenAIVideoCost(context.Background(), "seedance-2.5", key, ranxiVideoResult(resolution), 1)
		require.InDelta(t, 6.6, cost.TotalCost, 1e-9)
		require.InDelta(t, quoted*2, cost.TotalCost, 1e-9)
	}
}

func TestRanxiVideoGroupPerRequestQuoteMatchesSettlement(t *testing.T) {
	svc, key, _, _ := ranxiVideoPricingFixture(BillingModeVideo, true)
	legacy, perRequest := 0.11, 2.5
	key.Group.VideoPrice480P = &legacy
	key.Group.ModelPricing = []ChannelModelPricing{{Models: []string{"seedance-2.5"}, BillingMode: BillingModePerRequest, PerRequestPrice: &perRequest}}
	quote, err := svc.QuoteOpenAIVideo(context.Background(), key, "seedance-2.5", "4k")
	require.NoError(t, err)
	quoted, err := quote.CompletionCost(30)
	require.NoError(t, err)
	cost := svc.calculateOpenAIVideoCost(context.Background(), "seedance-2.5", key, ranxiVideoResult("4k"), 1)
	require.InDelta(t, 5, cost.TotalCost, 1e-9)
	require.InDelta(t, quoted*2, cost.TotalCost, 1e-9)
}

func TestRanxiVideoFreshGroupPriceKeepsFrozenMultiplier(t *testing.T) {
	for _, independent := range []bool{false, true} {
		svc, key, logs, ledger := ranxiVideoPricingFixture(BillingModeVideo, true)
		svc.settingService = &SettingService{groupUsagePolicy: &GroupUsagePolicyService{}}
		discount, accountRate := 0.4, 2.0
		key.Group.RateMultiplier, key.Group.UsageQualifiedRate, key.Group.UsagePolicyEvaluated = 2, &discount, true
		key.Group.VideoRateIndependent, key.Group.VideoRateMultiplier = independent, 0.25
		account := &Account{ID: 30, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, GroupRateMultiplier: &accountRate}
		price := 1.0
		fresh := &Group{ID: *key.GroupID, Platform: PlatformOpenAI, RateMultiplier: 99, VideoRateIndependent: true, VideoRateMultiplier: 88,
			ModelPricing: []ChannelModelPricing{{Platform: PlatformOpenAI, Models: []string{"seedance-2.5"}, BillingMode: BillingModeVideo, PerRequestPrice: &price}}}
		repo := &ranxiVideoPricingRepo{group: fresh}
		svc.channelService.groupRepo = repo
		original := key.Group
		quote, err := svc.QuoteOpenAIVideo(context.Background(), key, "seedance-2.5", "4k")
		require.NoError(t, err)
		require.NoError(t, svc.FreezeVideoTariffMultiplier(context.Background(), key, account, quote))
		wantRate := 0.8
		if independent {
			wantRate = 0.25
		}
		require.InDelta(t, wantRate, *quote.RateMultiplier, 1e-9)
		price = 2
		result := ranxiVideoResult("4k")
		result.VideoRateMultiplier = quote.RateMultiplier
		require.NoError(t, svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{Result: result, APIKey: key, User: key.User, Account: account}))
		require.InDelta(t, 120, logs.lastLog.TotalCost, 1e-9)
		require.InDelta(t, 120*wantRate, logs.lastLog.ActualCost, 1e-9)
		require.InDelta(t, 120*wantRate, ledger.command.BalanceCost, 1e-9)
		require.Equal(t, "4k", *logs.lastLog.VideoResolution)
		require.Equal(t, 30, *logs.lastLog.VideoDurationSeconds)
		require.Same(t, original, key.Group)
		require.Equal(t, discount, *key.Group.UsageQualifiedRate)
		require.True(t, key.Group.UsagePolicyEvaluated)
	}
}

func TestRanxiVideoRefreshFailureAndNativeDefaults(t *testing.T) {
	svc, key, _, _ := ranxiVideoPricingFixture(BillingModeVideo, true)
	legacy := 0.11
	key.Group.VideoPrice480P = &legacy
	svc.channelService.groupRepo = &ranxiVideoPricingRepo{err: errors.New("database unavailable")}
	result := ranxiVideoResult("4k")
	result.ResponseID = "native-xai-task"
	cost := svc.calculateOpenAIVideoCost(context.Background(), "seedance-2.5", key, result, 1)
	require.InDelta(t, 3.3, cost.TotalCost, 1e-9)
	require.Equal(t, VideoBillingResolution480P, result.VideoBillingResolution())
	require.Equal(t, 15, result.VideoBillingDuration())
}

func TestRanxiVideoAcceptedQuoteKeepsPriceAndDiscount(t *testing.T) {
	svc, key, logs, ledger := ranxiVideoPricingFixture(BillingModeVideo, true)
	svc.settingService = &SettingService{groupUsagePolicy: &GroupUsagePolicyService{}}
	discount := 0.4
	key.Group.UsageQualifiedRate, key.Group.UsagePolicyEvaluated = &discount, true
	account := &Account{ID: 30, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	quote, err := svc.QuoteOpenAIVideo(context.Background(), key, "seedance-2.5", "4k")
	require.NoError(t, err)
	require.NoError(t, svc.FreezeVideoTariffMultiplier(context.Background(), key, account, quote))
	base, err := quote.CompletionCost(30)
	require.NoError(t, err)
	result := ranxiVideoResult("4k")
	result.VideoCount, result.VideoBaseCost, result.VideoRateMultiplier = 1, &base, quote.RateMultiplier
	result.VideoTariffFingerprint = quote.Fingerprint()
	changed := 999.0
	svc.channelService.groupRepo = &ranxiVideoPricingRepo{group: &Group{ID: *key.GroupID, RateMultiplier: 99,
		ModelPricing: []ChannelModelPricing{{Models: []string{"seedance-2.5"}, BillingMode: BillingModeVideo, PerRequestPrice: &changed}}}}
	require.NoError(t, svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{Result: result, APIKey: key, User: key.User, Account: account}))
	require.InDelta(t, 180.9, logs.lastLog.TotalCost, 1e-9)
	require.InDelta(t, 72.36, logs.lastLog.ActualCost, 1e-9)
	require.InDelta(t, 72.36, ledger.command.BalanceCost, 1e-9)
}

type ranxiVideoPendingCapture struct {
	GatewayCache
	body []byte
}

func (c *ranxiVideoPendingCapture) SetGrokVideoPendingBilling(_ context.Context, _ string, body []byte, _ time.Duration) error {
	c.body = append([]byte(nil), body...)
	return nil
}

func TestRanxiVideoPendingKeeps4KAndDuration(t *testing.T) {
	cache := &ranxiVideoPendingCapture{}
	svc := &OpenAIGatewayService{cache: cache}
	err := svc.StoreGrokVideoPendingBilling(context.Background(), ranxiVideoResult("4k").ResponseID, 1, 2,
		GrokVideoPendingBilling{Model: "seedance-2.5", VideoResolution: "4k", VideoDurationSeconds: 30})
	require.NoError(t, err)
	require.Equal(t, "4k", gjson.GetBytes(cache.body, "video_resolution").String())
	require.Equal(t, int64(30), gjson.GetBytes(cache.body, "video_duration_seconds").Int())
}
