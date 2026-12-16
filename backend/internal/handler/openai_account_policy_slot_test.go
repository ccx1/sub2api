//go:build unit

package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

type accountPolicySlotCache struct {
	concurrencyCacheMock
	attempts atomic.Int32
	entered  atomic.Int32
	left     atomic.Int32
	acquire  func(int32) bool
}

func (c *accountPolicySlotCache) AcquireAccountSlot(context.Context, int64, int, string) (bool, error) {
	return c.acquire(c.attempts.Add(1)), nil
}

func (c *accountPolicySlotCache) IncrementAccountWaitCount(context.Context, int64, int) (bool, error) {
	c.entered.Add(1)
	return true, nil
}

func (c *accountPolicySlotCache) DecrementAccountWaitCount(context.Context, int64) error {
	c.left.Add(1)
	return nil
}

type accountPolicySlotStickyCache struct {
	service.GatewayCache
	writes atomic.Int32
}

func (c *accountPolicySlotStickyCache) GetSessionAccountID(context.Context, int64, string) (int64, error) {
	return 0, service.ErrStickySessionNotFound
}

func (c *accountPolicySlotStickyCache) SetSessionAccountID(context.Context, int64, string, int64, time.Duration) error {
	c.writes.Add(1)
	return nil
}

type accountPolicySlotFixture struct {
	handler       *OpenAIGatewayHandler
	c             *gin.Context
	recorder      *httptest.ResponseRecorder
	cache         *accountPolicySlotCache
	sticky        *accountPolicySlotStickyCache
	selection     *service.AccountSelectionResult
	changed       atomic.Bool
	revalidations atomic.Int32
}

func newAccountPolicySlotFixture(t *testing.T, restricted bool) *accountPolicySlotFixture {
	t.Helper()
	f := &accountPolicySlotFixture{cache: &accountPolicySlotCache{}, sticky: &accountPolicySlotStickyCache{}}
	f.cache.acquire = func(int32) bool { return true }
	gateway := service.NewOpenAIGatewayService(nil, nil, nil, nil, nil, nil, nil, f.sticky, &config.Config{},
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	f.handler = &OpenAIGatewayHandler{gatewayService: gateway,
		concurrencyHelper: NewConcurrencyHelper(service.NewConcurrencyService(f.cache), SSEPingFormatClaude, 0)}
	f.selection = &service.AccountSelectionResult{Account: &service.Account{ID: 7, Platform: service.PlatformOpenAI,
		Type: service.AccountTypeAPIKey, Status: service.StatusActive, Schedulable: true, GroupIDs: []int64{50}},
		WaitPlan: &service.AccountWaitPlan{AccountID: 7, MaxConcurrency: 2, Timeout: 2 * time.Second, MaxWaiting: 2}}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	t.Cleanup(cancel)
	if restricted {
		groupID := int64(50)
		ctx = service.WithAPIKeyGroupConstraint(ctx, &service.APIKey{GroupID: &groupID, AllowedAccountIDs: []int64{7}})
		ctx = service.WithAPIKeyQueueAuthRevalidator(ctx, func(context.Context) (int, error) {
			f.revalidations.Add(1)
			if f.changed.Load() {
				return 0, service.NewAPIKeyQueueAuthRejected(infraerrors.Forbidden("API_KEY_ACCOUNT_CHANGED", "API key account policy changed; retry"))
			}
			return 0, nil
		})
	}
	f.recorder = httptest.NewRecorder()
	f.c, _ = gin.CreateTestContext(f.recorder)
	f.c.Request = httptest.NewRequest(http.MethodPost, "/v1/alpha/search", nil).WithContext(ctx)
	return f
}

func (f *accountPolicySlotFixture) attempt() (func(), openAISlotAcquireResult) {
	groupID := int64(50)
	started := false
	return f.handler.acquireResponsesAccountSlot(f.c, &groupID, "policy-slot-session", f.selection, false, &started, zap.NewNop())
}

func assertAccountPolicySlotRejected(t *testing.T, f *accountPolicySlotFixture, release func(), result openAISlotAcquireResult) {
	t.Helper()
	require.Equal(t, openAISlotAcquireFailed, result)
	require.Nil(t, release)
	require.Equal(t, http.StatusForbidden, f.recorder.Code)
	require.Equal(t, int32(1), atomic.LoadInt32(&f.cache.releaseAccountCalled))
	require.Zero(t, f.sticky.writes.Load(), "未通过名单终检不得绑定新粘性账号")
	require.Equal(t, int32(1), f.revalidations.Load())
}

func TestOpenAIAccountPolicySlotEagerRevalidatesAndReleases(t *testing.T) {
	f := newAccountPolicySlotFixture(t, true)
	f.changed.Store(true)
	f.selection.Acquired = true
	f.selection.ReleaseFunc = func() { atomic.AddInt32(&f.cache.releaseAccountCalled, 1) }
	release, result := f.attempt()
	assertAccountPolicySlotRejected(t, f, release, result)
	require.Zero(t, f.cache.attempts.Load(), "eager 槽不能重新申请")
}

func TestOpenAIAccountPolicySlotQuickRevalidatesAfterAcquisition(t *testing.T) {
	f := newAccountPolicySlotFixture(t, true)
	f.cache.acquire = func(int32) bool {
		f.changed.Store(true)
		return true
	}
	release, result := f.attempt()
	assertAccountPolicySlotRejected(t, f, release, result)
	require.Equal(t, int32(1), f.cache.attempts.Load())
	require.Zero(t, f.cache.entered.Load())
}

type accountPolicySlotOutcome struct {
	release func()
	result  openAISlotAcquireResult
}

func (f *accountPolicySlotFixture) attemptAndForward(upstream string) <-chan accountPolicySlotOutcome {
	done := make(chan accountPolicySlotOutcome, 1)
	go func() {
		release, result := f.attempt()
		if result == openAISlotAcquireOK {
			if response, err := http.Get(upstream); err == nil {
				_ = response.Body.Close()
			}
		}
		done <- accountPolicySlotOutcome{release: release, result: result}
	}()
	return done
}

func TestOpenAIAccountPolicySlotWaitRejectsChangedPolicyBeforeUpstream(t *testing.T) {
	f := newAccountPolicySlotFixture(t, true)
	waiting := make(chan struct{})
	resume := make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-resume:
		default:
			close(resume)
		}
	})
	f.cache.acquire = func(attempt int32) bool {
		if attempt == 2 {
			close(waiting)
		}
		if attempt < 3 {
			return false
		}
		<-resume
		return true
	}
	var upstreamCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		upstreamCalls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	done := f.attemptAndForward(upstream.URL)
	select {
	case <-waiting:
		f.changed.Store(true)
		close(resume)
	case <-f.c.Request.Context().Done():
		t.Fatal("账号槽未进入等待路径")
	}
	select {
	case result := <-done:
		assertAccountPolicySlotRejected(t, f, result.release, result.result)
	case <-f.c.Request.Context().Done():
		t.Fatal("账号槽等待没有结束")
	}
	require.GreaterOrEqual(t, f.cache.attempts.Load(), int32(3))
	require.Equal(t, int32(1), f.cache.entered.Load())
	require.Equal(t, int32(1), f.cache.left.Load())
	require.Zero(t, upstreamCalls.Load(), "名单变更后不得发送上游")
}

func TestOpenAIAccountPolicySlotKeepsOriginalAccountAndGroupIntersection(t *testing.T) {
	for _, tc := range []struct {
		name    string
		id      int64
		groupID int64
	}{
		{"account outside original list", 8, 50},
		{"account left original group", 7, 51},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newAccountPolicySlotFixture(t, true)
			f.selection.Account.ID, f.selection.Account.GroupIDs = tc.id, []int64{tc.groupID}
			release, result := f.attempt()
			assertAccountPolicySlotRejected(t, f, release, result)
			require.Contains(t, f.recorder.Body.String(), "API_KEY_ACCOUNT_FORBIDDEN")
		})
	}
}

func TestOpenAIAccountPolicySlotUnrestrictedLegacyPathStillWorks(t *testing.T) {
	f := newAccountPolicySlotFixture(t, false)
	release, result := f.attempt()
	require.Equal(t, openAISlotAcquireOK, result)
	require.NotNil(t, release)
	require.Zero(t, f.revalidations.Load())
	require.Zero(t, f.recorder.Body.Len())
	require.Equal(t, int32(1), f.sticky.writes.Load())
	release()
	release()
	require.Equal(t, int32(1), atomic.LoadInt32(&f.cache.releaseAccountCalled))
}
