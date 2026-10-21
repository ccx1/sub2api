package service

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

type channelMonitorV3GatewayRouter struct {
	gateway     *GatewayService
	openai      *OpenAIGatewayService
	concurrency *ConcurrencyService
}

func (r *channelMonitorV3GatewayRouter) route(ctx context.Context, group *Group, model string, excluded map[int64]struct{}) (*channelMonitorV3ProbeRoute, error) {
	if group.ModelAllowlistEnabled() && !group.ModelAllowlist.Allows(model) {
		return nil, fmt.Errorf("model_not_supported: group model restriction")
	}
	platform, upstreamModel := group.Platform, model
	if platform == PlatformComposite {
		decision, matched, err := r.gateway.resolveCompositeRouteDecision(ctx, group, model, CompositeRouteEndpointAny)
		if err != nil {
			return nil, err
		}
		if !matched {
			return nil, ErrNoAvailableAccounts
		}
		ctx = WithCompositeRouteDecision(ctx, decision)
		platform = decision.TargetPlatform
		if rewritten := strings.TrimSpace(decision.UpstreamModel); rewritten != "" {
			upstreamModel = rewritten
		}
	}
	var selection *AccountSelectionResult
	var err error
	if domain.UsesOpenAIGateway(platform) {
		selection, _, err = r.openai.SelectAccountWithSchedulerForCapability(ctx, &group.ID, "", "", upstreamModel, excluded,
			OpenAIUpstreamTransportAny, OpenAIEndpointCapabilityChatCompletions, false, false, true, NormalizeOpenAICompatiblePlatform(platform))
	} else {
		selection, err = r.gateway.SelectAccountWithLoadAwareness(ctx, &group.ID, "", upstreamModel, excluded, "", 0)
	}
	if err != nil {
		return nil, err
	}
	if selection == nil || selection.Account == nil {
		return nil, ErrNoAvailableAccounts
	}
	release, err := r.holdSlot(ctx, selection)
	if err != nil {
		return nil, err
	}
	return &channelMonitorV3ProbeRoute{account: selection.Account, model: upstreamModel, release: release}, nil
}

func (r *channelMonitorV3GatewayRouter) holdSlot(ctx context.Context, selection *AccountSelectionResult) (func(), error) {
	if selection.Acquired {
		return channelMonitorV3ReleaseOnce(selection.ReleaseFunc), nil
	}
	if selection.WaitPlan == nil || r.concurrency == nil {
		return nil, fmt.Errorf("no_available_account: concurrency unavailable")
	}
	plan := selection.WaitPlan
	wait := 10 * time.Second
	if plan.Timeout > 0 && plan.Timeout < wait {
		wait = plan.Timeout
	}
	waitCtx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	for {
		acquired, err := r.concurrency.AcquireAccountSlot(waitCtx, plan.AccountID, plan.MaxConcurrency)
		if err != nil {
			return nil, err
		}
		if acquired != nil && acquired.Acquired {
			return channelMonitorV3ReleaseOnce(acquired.ReleaseFunc), nil
		}
		timer := time.NewTimer(100 * time.Millisecond)
		select {
		case <-waitCtx.Done():
			timer.Stop()
			return nil, waitCtx.Err()
		case <-timer.C:
		}
	}
}

func channelMonitorV3ReleaseOnce(release func()) func() {
	var once sync.Once
	return func() {
		if release != nil {
			once.Do(release)
		}
	}
}
