package service

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestVM2APIResetPreservesSnapshotAndStableOperation(t *testing.T) {
	var ids []string
	vm, account, _ := vm2apiQuotaFixture(t, PlatformOpenAI, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		id := r.Header.Get("Idempotency-Key")
		require.NotEmpty(t, id)
		require.Equal(t, id, body["redeem_request_id"])
		ids = append(ids, id)
		_, _ = w.Write([]byte(`{"ok":true,"data":{"code":"ok","windows_reset":2,"windows":[],"reset_credits":{"available_count":0},"fetched_at":"2026-10-23T00:00:00Z"}}`))
	})
	ctx, cancel, err := OpenAIQuotaResetRequestContext(context.Background(), "same-confirmation")
	require.NoError(t, err)
	defer cancel()
	for range 2 {
		result, err := vm.ResetOpenAIQuota(ctx, account)
		require.NoError(t, err)
		require.True(t, result.PostResetQuotaKnown)
		require.NotNil(t, result.PostResetQuota)
		require.Zero(t, result.PostResetQuota.RateLimitResetCredits.AvailableCount)
	}
	require.Len(t, ids, 2)
	require.Equal(t, ids[0], ids[1])
	require.Equal(t, "reset_openai_quota", vm2apiRequestStage(http.MethodPost, "/api/panel/vms/slot/openai-quota/reset"))
	require.Equal(t, 70*time.Second, vm2apiCallTimeout("reset_openai_quota"))
}

func TestVM2APIResetPostReadFailureIsStillSuccess(t *testing.T) {
	for _, reply := range []string{
		`{"code":"ok","windows_reset":2,"windows":[],"warning":"reset_credit_cache_refresh_failed"}`,
		`{"code":"success","windows_reset":2,"windows":[],"fetched_at":"invalid"}`,
		`{"code":"ok","windows_reset":2,"windows":"malformed-snapshot"}`,
	} {
		vm, account, _ := vm2apiQuotaFixture(t, PlatformOpenAI, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"ok":true,"data":` + reply + `}`))
		})
		result, err := vm.ResetOpenAIQuota(context.Background(), account)
		require.NoError(t, err)
		require.True(t, result.PostResetQuotaKnown)
		require.Nil(t, result.PostResetQuota)
		require.Equal(t, 2, result.WindowsReset)
	}
}

func TestVM2APIResetLostResponseIsUnconfirmed(t *testing.T) {
	vm, account, _ := vm2apiQuotaFixture(t, PlatformOpenAI, func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		require.NoError(t, err)
		_ = conn.Close()
	})
	_, err := vm.ResetOpenAIQuota(context.Background(), account)
	require.ErrorIs(t, err, ErrOpenAIQuotaResetUnconfirmed)
}

func TestOpenAIResetContextKeepsIdentityAfterClientCancellation(t *testing.T) {
	parent, cancelParent := context.WithCancel(context.Background())
	ctx, cancel, err := OpenAIQuotaResetRequestContext(parent, "one-confirmation")
	require.NoError(t, err)
	defer cancel()
	cancelParent()
	require.NoError(t, ctx.Err())
	one, err := openAIQuotaResetRequestID(ctx, 1)
	require.NoError(t, err)
	two, err := openAIQuotaResetRequestID(ctx, 2)
	require.NoError(t, err)
	require.NotEqual(t, one, two)
	_, _, err = OpenAIQuotaResetRequestContext(ctx, "invalid key")
	require.ErrorIs(t, err, ErrIdempotencyKeyInvalid)
}
