//go:build unit

package service

import (
	"context"
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

type fableCASRecoveryRepo struct {
	fableRecoveryRepo
	cleared bool
	scope   string
	reason  string
}

func (r *fableCASRecoveryRepo) ClearModelRateLimitIfReason(_ context.Context, _ int64, scope, reason string) (bool, error) {
	r.scope, r.reason = scope, reason
	return r.cleared, nil
}

func TestFableRecoveryKeepsConcurrentDifferentReason(t *testing.T) {
	repo := &fableCASRecoveryRepo{}
	account := newFableRecoveryAccount(anthropicFableWindowReason, nil)
	require.False(t, recoverAnthropicFableWindowLimit(context.Background(), repo, account, 0))
	require.Equal(t, anthropicFableRateLimitKey, repo.scope)
	require.Equal(t, anthropicFableWindowReason, repo.reason)
	require.Empty(t, repo.clearedScopes)
	require.True(t, account.isRateLimitActiveForKey(anthropicFableRateLimitKey))
}

func TestFableRecoveryRejectsNonFiniteUtilization(t *testing.T) {
	for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		repo := &fableCASRecoveryRepo{cleared: true}
		account := newFableRecoveryAccount(anthropicFableWindowReason, nil)
		require.False(t, recoverAnthropicFableWindowLimit(context.Background(), repo, account, value))
		require.Empty(t, repo.scope)
		require.True(t, account.isRateLimitActiveForKey(anthropicFableRateLimitKey))
	}
}
