package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type strictSessionFixtureCache struct {
	*schedulerTestGatewayCache
	winner int64
}

func (c *strictSessionFixtureCache) CompareAndSwapSessionAccountID(_ context.Context, _ int64, swap SessionAccountBindingSwap) (bool, error) {
	if c.winner > 0 {
		c.sessionBindings[swap.SessionHash] = c.winner
		return false, nil
	}
	current := c.sessionBindings[swap.SessionHash]
	if current != 0 && current != swap.ExpectedAccountID && current != swap.AccountID {
		return false, nil
	}
	c.sessionBindings[swap.SessionHash] = swap.AccountID
	return true, nil
}

func newQwenStrictFixture() (*OpenAIGatewayService, *defaultOpenAIAccountScheduler, *strictSessionFixtureCache, OpenAIAccountScheduleRequest) {
	group := int64(9)
	accounts := []Account{
		{ID: 1, Platform: PlatformQwen, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, GroupIDs: []int64{group}, Concurrency: 1, Credentials: map[string]any{qwenStrictSessionCredential: true}},
		{ID: 2, Platform: PlatformQwen, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, GroupIDs: []int64{group}, Concurrency: 1},
	}
	cache := &strictSessionFixtureCache{schedulerTestGatewayCache: &schedulerTestGatewayCache{sessionBindings: map[string]int64{"openai:session": 1}}}
	svc := &OpenAIGatewayService{accountRepo: schedulerTestOpenAIAccountRepo{accounts: accounts}, cache: cache, cfg: &config.Config{},
		concurrencyService: NewConcurrencyService(schedulerTestConcurrencyCache{acquireResults: map[int64]bool{1: false, 2: true}})}
	req := OpenAIAccountScheduleRequest{GroupID: &group, Platform: PlatformQwen, SessionHash: "session", RequestedModel: "qwen-plus", RequiredTransport: OpenAIUpstreamTransportHTTPSSE}
	return svc, newDefaultOpenAIAccountScheduler(svc, nil).(*defaultOpenAIAccountScheduler), cache, req
}

func TestQwenStrictAffinityWaitsAndDoesNotFailover(t *testing.T) {
	svc, scheduler, cache, req := newQwenStrictFixture()
	selection, decision, err := scheduler.Select(context.Background(), req)
	require.NoError(t, err)
	require.Equal(t, int64(1), selection.Account.ID)
	require.NotNil(t, selection.WaitPlan)
	require.True(t, decision.StickySessionHit)
	req.ExcludedIDs = map[int64]struct{}{1: {}}
	selection, _, err = scheduler.Select(context.Background(), req)
	require.ErrorIs(t, err, ErrNoAvailableAccounts)
	require.Nil(t, selection)
	require.Equal(t, int64(1), cache.sessionBindings["openai:session"])
	req.ExcludedIDs = nil
	selection, _, err = svc.selectAccountWithSchedulerOnce(context.Background(), req.GroupID, "", req.SessionHash, req.RequestedModel, nil, req.RequiredTransport, "", "", false, PlatformQwen, false, false)
	require.NoError(t, err, "关闭高级调度仍须保留Qwen会话归属")
	require.Equal(t, int64(1), selection.Account.ID)
}

func TestQwenStrictAffinityMissingIdentityOrAtomicCacheFailsClosed(t *testing.T) {
	for _, scenario := range []string{"identity", "cache", "conflict"} {
		t.Run(scenario, func(t *testing.T) {
			svc, scheduler, cache, req := newQwenStrictFixture()
			svc.cfg.Gateway.OpenAIScheduler.StrictSessionAffinityGroupIDs = []int64{*req.GroupID}
			switch scenario {
			case "identity":
				req.SessionHash = ""
			case "cache":
				svc.cache = cache.schedulerTestGatewayCache
			case "conflict":
				cache.winner = 2
			}
			selection, _, err := scheduler.Select(context.Background(), req)
			require.Error(t, err)
			require.True(t, errors.Is(err, ErrNoAvailableAccounts))
			require.Nil(t, selection)
		})
	}
}

func TestQwenNativeContinuationRequiresOriginalResponseOwner(t *testing.T) {
	for _, scenario := range []string{"without_header", "conflict", "missing", "cache_disabled"} {
		t.Run(scenario, func(t *testing.T) {
			svc, scheduler, cache, req := newQwenStrictFixture()
			repo := svc.accountRepo.(schedulerTestOpenAIAccountRepo)
			repo.accounts[0].Credentials[qwenSessionCacheCredential] = true
			req.PreviousResponseID = "resp_qwen_previous"
			require.NoError(t, svc.getOpenAIWSStateStore().BindResponseAccount(t.Context(), *req.GroupID, req.PreviousResponseID, 1, time.Hour))
			switch scenario {
			case "without_header":
				req.SessionHash = ""
			case "conflict":
				cache.sessionBindings["openai:session"] = 2
			case "missing":
				req.PreviousResponseID = "resp_qwen_unknown"
			case "cache_disabled":
				repo.accounts[0].Credentials[qwenSessionCacheCredential] = false
			}
			selection, _, err := scheduler.Select(t.Context(), req)
			if scenario == "without_header" {
				require.NoError(t, err)
				require.Equal(t, int64(1), selection.Account.ID)
				require.NotNil(t, selection.WaitPlan)
			} else {
				require.Error(t, err)
				require.Nil(t, selection)
			}
		})
	}
}
