//go:build unit

package service

import (
	"context"
	"io"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	pkghttputil "github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/stretchr/testify/require"
)

func TestOpenAISSEReadPumpRespectsConfiguredEventLimit(t *testing.T) {
	body := io.NopCloser(strings.NewReader("data: {\"type\":\"response.completed\"}\n\n"))
	cfg := &config.Config{Gateway: config.GatewayConfig{SSEEventMaxBytes: 16}}
	pump := newOpenAISSEReadPump(body, 1024, cfg)
	defer pump.Close()
	require.False(t, pump.Next(context.Background(), 0, nil, nil))
	require.ErrorIs(t, pump.Err(), errSSETransportLimit)
}

func TestUpstreamDrainPreservesCapacityOwnerAndClientBudget(t *testing.T) {
	for _, leaseLost := range []bool{false, true} {
		t.Run(map[bool]string{false: "client budget", true: "lease loss"}[leaseLost], func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				client, cancelClient := context.WithCancel(context.Background())
				defer cancelClient()
				ctx, stopOwner := WithAPIKeyAdmissionOwner(client)
				defer stopOwner()
				detached, releaseBuilder := detachUpstreamContext(ctx, time.Second)
				releaseBuilder()
				attempt, releaseAttempt := pkghttputil.NewUpstreamAttemptContext(detached, 0)
				defer releaseAttempt()
				cancelClient()
				synctest.Wait()
				require.NoError(t, attempt.Err(), "client disconnect keeps the bounded usage drain alive")
				if leaseLost {
					owner, ok := apiKeyAdmissionOwnerFromContext(ctx)
					require.True(t, ok)
					owner.cancel(ErrAPIKeySlotLeaseLost)
					synctest.Wait()
					require.ErrorIs(t, context.Cause(attempt), ErrAPIKeySlotLeaseLost)
					return
				}
				time.Sleep(1100 * time.Millisecond)
				synctest.Wait()
				require.ErrorIs(t, attempt.Err(), context.Canceled, "usage drain cannot outlive its total budget")
			})
		})
	}
}
