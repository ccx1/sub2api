package service

import (
	"context"
	"errors"
	"math"
)

type openAIRPMSchedulingKey struct{}
type openAIRPMSchedulingState struct {
	exhausted bool
	available bool
	err       error
}

func withOpenAIRPMScheduling(ctx context.Context) context.Context {
	if _, ok := ctx.Value(openAIRPMSchedulingKey{}).(*openAIRPMSchedulingState); ok {
		return ctx
	}
	return context.WithValue(ctx, openAIRPMSchedulingKey{}, &openAIRPMSchedulingState{})
}

func openAIRPMSchedulingError(ctx context.Context, err error) error {
	state, _ := ctx.Value(openAIRPMSchedulingKey{}).(*openAIRPMSchedulingState)
	if state == nil || state.available || !errors.Is(err, ErrNoAvailableAccounts) {
		return err
	}
	if state.err != nil {
		return state.err
	}
	if state.exhausted {
		return ErrOpenAIRPMExhausted
	}
	return err
}

func (s *OpenAIGatewayService) openAIRPMSchedulingAllowed(ctx context.Context, account *Account, movable bool) bool {
	state, _ := ctx.Value(openAIRPMSchedulingKey{}).(*openAIRPMSchedulingState)
	if state != nil && state.err != nil && account.IsOpenAIOAuth() && account.GetBaseRPM() > 0 {
		return false
	}
	allowed, observed, err := s.OpenAIRPMSchedulable(ctx, account, movable)
	if state != nil {
		if err != nil {
			state.err = err
		}
		if observed.Enabled && observed.Current >= observed.Limit {
			state.exhausted = true
		}
		if allowed && err == nil && !movable {
			state.available = true
		}
	}
	return err == nil && allowed
}

func (s *OpenAIGatewayService) prefetchOpenAIRPMScheduling(ctx context.Context, accounts []Account) context.Context {
	ctx = withOpenAIRPMScheduling(ctx)
	prefetched, err := s.withOpenAIRPMPrefetch(ctx, accounts)
	if err != nil {
		state := ctx.Value(openAIRPMSchedulingKey{}).(*openAIRPMSchedulingState)
		state.err = err
		return ctx
	}
	return prefetched
}

func effectiveOpenAIRPMLoad(ctx context.Context, account *Account, load *AccountLoadInfo) *AccountLoadInfo {
	copy := *load
	copy.LoadRate = int(math.Round(openAIRPMEffectiveLoad(ctx, account, load.LoadRate)))
	return &copy
}

func openAIRPMComparePressure(ctx context.Context, left, right *Account) int {
	a, b := openAIRPMEffectiveLoad(ctx, left, 0), openAIRPMEffectiveLoad(ctx, right, 0)
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

func (s *OpenAIGatewayService) shouldYieldOpenAIRPMSticky(ctx context.Context, account *Account, sessionHash string) bool {
	if account == nil || !account.IsOpenAIOAuth() || account.GetBaseRPM() <= 0 ||
		preserveOpenAIGuardianParentBinding(ctx, sessionHash) || openAIAgentRecoveryBound(ctx) || ctx.Value(openAIEncryptedReasoningAffinityKey{}) == true {
		return false
	}
	return !s.openAIRPMSchedulingAllowed(ctx, account, true)
}
