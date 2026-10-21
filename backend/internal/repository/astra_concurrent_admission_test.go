package repository

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/stretchr/testify/require"
)

func concurrentAstraWrapper() *astraRoutingUpstream {
	cfg := &config.Config{}
	cfg.Gateway.CodexGatewayPin = pinConfig()
	return &astraRoutingUpstream{cfg: cfg}
}

func seedConcurrentAstraRoute(t *testing.T, s *astraRoutingUpstream, value string) {
	t.Helper()
	now := time.Now()
	route := codexGatewayRouteFromResponse(pinResponse("__oailb="+value+"; Path=/; Secure; Max-Age=3600"), "/backend-api/codex/responses", now)
	s.current(t.Context()).recordSource(299, now, route, true)
}

func receiveAstraAdmission(t *testing.T, results <-chan error) error {
	t.Helper()
	select {
	case err := <-results:
		return err
	case <-time.After(3 * time.Second):
		t.Fatal("admission did not finish")
		return nil
	}
}

func TestAstraConcurrentPreparationSharesResult(t *testing.T) {
	for _, success := range []bool{true, false} {
		t.Run(map[bool]string{true: "success", false: "failure"}[success], func(t *testing.T) {
			s := concurrentAstraWrapper()
			entered, release := make(chan struct{}), make(chan struct{})
			var calls atomic.Int32
			s.SetAstraGatewayPreparer(func(context.Context, int64) error {
				if calls.Add(1) == 1 {
					close(entered)
					<-release
				}
				if success {
					seedConcurrentAstraRoute(t, s, "shared")
					return nil
				}
				return errors.New("offline")
			})
			results := make(chan error, 5)
			go func() { results <- s.PrepareAstraGateway(t.Context()) }()
			<-entered
			for range 4 {
				go func() { results <- s.PrepareAstraGateway(t.Context()) }()
			}
			select {
			case err := <-results:
				close(release)
				t.Fatalf("premature admission: %v", err)
			case <-time.After(40 * time.Millisecond):
			}
			close(release)
			for range 5 {
				err := receiveAstraAdmission(t, results)
				if success {
					require.NoError(t, err)
				} else {
					require.EqualError(t, err, "no_qualified_source_route")
				}
			}
			want := int32(1)
			if !success {
				want = int32(len(pinConfig().SourceAccountIDs))
			}
			require.Equal(t, want, calls.Load())
		})
	}
}

func TestAstraPreparationWaiterCancellationAndConfigurationChange(t *testing.T) {
	for _, change := range []string{"cancel", "config"} {
		t.Run(change, func(t *testing.T) {
			s := concurrentAstraWrapper()
			entered, release := make(chan struct{}), make(chan struct{})
			var once sync.Once
			s.SetAstraGatewayPreparer(func(context.Context, int64) error {
				once.Do(func() { close(entered) })
				<-release
				return errors.New("offline")
			})
			leader, follower := make(chan error, 1), make(chan error, 1)
			go func() { leader <- s.PrepareAstraGateway(t.Context()) }()
			<-entered
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			go func() { follower <- s.PrepareAstraGateway(ctx) }()
			select {
			case err := <-follower:
				close(release)
				t.Fatalf("premature admission: %v", err)
			case <-time.After(30 * time.Millisecond):
			}
			if change == "cancel" {
				cancel()
				require.ErrorIs(t, receiveAstraAdmission(t, follower), context.Canceled)
			} else {
				s.mu.Lock()
				s.pool = nil
				s.mu.Unlock()
			}
			close(release)
			if change == "config" {
				require.EqualError(t, receiveAstraAdmission(t, follower), "configuration_changed")
				require.EqualError(t, receiveAstraAdmission(t, leader), "configuration_changed")
			} else {
				require.EqualError(t, receiveAstraAdmission(t, leader), "no_qualified_source_route")
			}
		})
	}
}

func TestAstraTargetWaitRejectsChangedRoute(t *testing.T) {
	s := concurrentAstraWrapper()
	seedConcurrentAstraRoute(t, s, "old")
	pool := s.current(t.Context())
	pool.targetProbeMu.Lock()
	var probes atomic.Int32
	s.delegate = gatewayPinDelegate{call: func(*http.Request, string, int64, int, *tlsfingerprint.Profile) (*http.Response, error) {
		probes.Add(1)
		return pinResponse(""), nil
	}}
	results := make(chan error, 1)
	go func() {
		_, _, _, release, err := s.targetRouteOnce(pinRequest(t), "", 300, 1, nil)
		release()
		results <- err
	}()
	select {
	case err := <-results:
		pool.targetProbeMu.Unlock()
		t.Fatalf("premature admission: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	seedConcurrentAstraRoute(t, s, "new")
	pool.targetProbeMu.Unlock()
	require.EqualError(t, receiveAstraAdmission(t, results), "configuration_changed")
	require.Zero(t, probes.Load(), "stale waiting route must never reach the upstream")
}

func TestAstraContextMutexCancelledWaiterDoesNotAcquire(t *testing.T) {
	var lock astraContextMutex
	lock.Lock()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, lock.LockContext(ctx), context.Canceled)
	lock.Unlock()
	require.NoError(t, lock.LockContext(t.Context()))
	lock.Unlock()
}
