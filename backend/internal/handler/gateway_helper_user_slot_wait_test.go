package handler

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestWaitForQueuedUserSlotWaitsAndReleasesQueue(t *testing.T) {
	cache := &helperConcurrencyCacheStub{userSeq: []bool{false, true}, waitAllowed: true}
	helper := NewConcurrencyHelper(service.NewConcurrencyService(cache), SSEPingFormatNone, time.Second)
	release, err := helper.waitForQueuedUserSlot(context.Background(), 7, 3, 2*time.Second)
	require.NoError(t, err)
	require.NotNil(t, release)
	require.Equal(t, 2, cache.userAcquireCalls)
	require.Equal(t, 1, cache.waitIncrementCalls)
	require.Equal(t, 1, cache.waitDecrementCalls)
	require.Equal(t, service.CalculateMaxWait(3)-3, cache.waitMaxWait)
	release()
	require.Equal(t, 1, cache.userReleaseCalls)
	require.Empty(t, cache.apiKeyTrackIDs)
}

func TestWaitForQueuedUserSlotTimesOut(t *testing.T) {
	cache := &helperConcurrencyCacheStub{waitAllowed: true}
	helper := NewConcurrencyHelper(service.NewConcurrencyService(cache), SSEPingFormatNone, time.Second)
	release, err := helper.waitForQueuedUserSlot(context.Background(), 7, 3, 250*time.Millisecond)
	require.Nil(t, release)
	var concurrencyErr *ConcurrencyError
	require.ErrorAs(t, err, &concurrencyErr)
	require.True(t, concurrencyErr.IsTimeout)
	require.Equal(t, "user", concurrencyErr.SlotType)
	require.GreaterOrEqual(t, cache.userAcquireCalls, 1)
	require.Equal(t, 1, cache.waitDecrementCalls)
	require.Zero(t, cache.userReleaseCalls)
}

func TestWaitForQueuedUserSlotRejectsFullQueue(t *testing.T) {
	cache := &helperConcurrencyCacheStub{waitAllowed: false}
	helper := NewConcurrencyHelper(service.NewConcurrencyService(cache), SSEPingFormatNone, time.Second)
	release, err := helper.waitForQueuedUserSlot(context.Background(), 7, 3, time.Second)
	require.Nil(t, release)
	var queueFullErr *WaitQueueFullError
	require.ErrorAs(t, err, &queueFullErr)
	require.Equal(t, "user", queueFullErr.SlotType)
	require.Zero(t, cache.userAcquireCalls)
	require.Equal(t, 1, cache.waitIncrementCalls)
	require.Zero(t, cache.waitDecrementCalls)
}

func TestWaitForQueuedUserSlotHonorsCancellation(t *testing.T) {
	cache := &helperConcurrencyCacheStub{waitAllowed: true}
	helper := NewConcurrencyHelper(service.NewConcurrencyService(cache), SSEPingFormatNone, time.Second)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(150*time.Millisecond, cancel)
	release, err := helper.waitForQueuedUserSlot(ctx, 7, 3, 10*time.Second)
	require.Nil(t, release)
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, 1, cache.waitDecrementCalls)
}
