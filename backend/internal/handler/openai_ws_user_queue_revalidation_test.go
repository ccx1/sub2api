package handler

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	coderws "github.com/coder/websocket"
	"github.com/stretchr/testify/require"
)

func startWSUserQueueRevalidation(t *testing.T) (*wsRevalidationHarness, func()) {
	t.Helper()
	key := wsRevalidationKey(1, true, []string{"gpt-5.4"}, true)
	key.User.Concurrency, key.AllowLongContext = 1, true
	h := newWSRevalidationHarness(t, key, service.APIKeyQueuePolicy{MaxWaiting: 4, Timeout: 5 * time.Second}, service.OpenAIWSIngressModePassthrough)
	holder, err := h.concurrency.AcquireUserSlot(context.Background(), key.UserID, 1)
	require.NoError(t, err)
	require.True(t, holder.Acquired)
	release := sync.OnceFunc(holder.ReleaseFunc)
	t.Cleanup(release)
	h.sendTurn(`{"type":"response.create","model":"gpt-5.4","input":"queued","stream":true}`)
	require.Eventually(t, func() bool {
		loads, loadErr := h.concurrency.GetUsersLoadBatch(context.Background(), []service.UserWithConcurrency{{ID: key.UserID, MaxConcurrency: 1}})
		return loadErr == nil && loads[key.UserID] != nil && loads[key.UserID].WaitingCount == 1
	}, 3*time.Second, 10*time.Millisecond)
	return h, release
}

func TestOpenAIWSUserQueueRevalidatesPermissionsBeforeFirstSend(t *testing.T) {
	for _, name := range []string{"unchanged", "key disabled", "group model revoked"} {
		t.Run(name, func(t *testing.T) {
			h, releaseHolder := startWSUserQueueRevalidation(t)
			updated := wsRevalidationKey(1, true, []string{"gpt-5.4"}, true)
			updated.User.Concurrency, updated.AllowLongContext = 1, true
			switch name {
			case "key disabled":
				updated.Status = service.StatusDisabled
			case "group model revoked":
				updated.Group.ModelAllowlist.Models = []string{"gpt-5.1"}
			}
			h.repo.set(updated)
			releaseHolder()
			if name == "unchanged" {
				h.requireCompleted(5 * time.Second)
				require.Equal(t, 1, h.upstream.frameCount())
			} else {
				reason := "disabled"
				if name == "group model revoked" {
					reason = "not available for this group"
				}
				h.requireClosed(coderws.StatusPolicyViolation, reason)
				require.Zero(t, h.upstream.frameCount(), "revoked queued turn must not reach upstream")
			}
			require.Eventually(t, func() bool {
				active, waiting := h.queueStats()
				loads, err := h.concurrency.GetUsersLoadBatch(context.Background(), []service.UserWithConcurrency{{ID: updated.UserID, MaxConcurrency: 1}})
				return err == nil && active == 0 && waiting == 0 && loads[updated.UserID].CurrentConcurrency == 0
			}, 3*time.Second, 10*time.Millisecond, "user and Key reservations must be released")
		})
	}
}
