package service

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestVM2APIWorkersDoNotReenterLeasedAccountAfterGenerationChange(t *testing.T) {
	r := newVM2APIWorkerTestRepo("same", "same", "other")
	r.queue[1].Binding.AccountID, r.queue[1].Lease.AccountID = 1, 1
	r.queue[1].Binding.Generation, r.queue[1].Lease.Generation = 2, 2
	var active, calls atomic.Int32
	release := make(chan struct{})
	var once sync.Once
	t.Cleanup(func() { once.Do(func() { close(release) }) })
	runVM2APIWorkerTest(t, r, func(ctx context.Context, w *VM2APIWork) error {
		if w.Binding.AccountID != 1 {
			return nil
		}
		calls.Add(1)
		if active.Add(1) != 1 {
			return errors.New("account entered concurrently")
		}
		defer active.Add(-1)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	require.Equal(t, int64(3), receiveVM2APIWorkerResult(t, r).id)
	require.Eventually(t, func() bool { return calls.Load() == 1 }, time.Second, time.Millisecond)
	once.Do(func() { close(release) })
	for i := 0; i < 2; i++ {
		require.Empty(t, receiveVM2APIWorkerResult(t, r).message)
	}
	require.Equal(t, int32(2), calls.Load())
}

func TestVM2APIWorkersStopWaitsForEveryCanceledAccount(t *testing.T) {
	r := newVM2APIWorkerTestRepo("same", "same")
	started, canceled := make(chan struct{}, 2), make(chan struct{}, 2)
	release, stopped := make(chan struct{}), make(chan struct{})
	r.inspect = func(ctx context.Context, _ int64) (*VM2APIAccountBinding, error) {
		started <- struct{}{}
		<-ctx.Done()
		canceled <- struct{}{}
		<-release
		return nil, ctx.Err()
	}
	s := NewVM2APIService(r, vm2apiTestEncryptor{})
	var once sync.Once
	t.Cleanup(func() { once.Do(func() { close(release) }); s.Stop() })
	s.Start()
	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("account was not dispatched")
		}
	}
	go func() { s.Stop(); close(stopped) }()
	for i := 0; i < 2; i++ {
		select {
		case <-canceled:
		case <-time.After(time.Second):
			t.Fatal("Stop did not cancel every account")
		}
	}
	select {
	case <-stopped:
		t.Fatal("Stop returned before account cleanup")
	default:
	}
	once.Do(func() { close(release) })
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("Stop did not wait for all workers")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	require.Empty(t, r.leased)
}

func TestVM2APIWorkersExpireOneAccountWithoutCancelingAnother(t *testing.T) {
	r := newVM2APIWorkerTestRepo("same", "same")
	s := NewVM2APIService(r, vm2apiTestEncryptor{})
	p := s.workerPool()
	p.jobTimeout, p.pollInterval = 20*time.Millisecond, time.Millisecond
	p.process = func(ctx context.Context, w *VM2APIWork) error {
		if w.Binding.AccountID == 1 {
			<-ctx.Done()
			return ctx.Err()
		}
		w.Binding.ObservedState = "ready"
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); p.run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	results := map[int64]vm2apiWorkerTestResult{}
	for i := 0; i < 2; i++ {
		result := receiveVM2APIWorkerResult(t, r)
		results[result.id] = result
	}
	require.Contains(t, results[1].message, "timeout")
	require.Empty(t, results[2].message)
}
