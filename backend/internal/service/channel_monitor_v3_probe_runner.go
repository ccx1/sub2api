package service

import (
	"context"
	"fmt"
	"strings"
)

type channelMonitorV3ProbePlan struct {
	GroupID       int64
	ModelID       string
	PelicanConfig *PelicanTestConfig
}

type channelMonitorV3ProbeSample struct {
	Status       string
	ResponseText string
	ErrorMessage string
	AccountID    int64
	CostUSD      *float64
}

type channelMonitorV3ProbeRoute struct {
	account *Account
	model   string
	release func()
}

type channelMonitorV3ProbeRouter interface {
	route(context.Context, *Group, string, map[int64]struct{}) (*channelMonitorV3ProbeRoute, error)
}

// 仅复用调度与账号测试，不创建分组测试计划、不写用户用量或扣余额。
type ChannelMonitorV3ProbeRunner struct {
	groups     qualityJudgeGroups
	router     channelMonitorV3ProbeRouter
	runAccount func(context.Context, int64, string, *PelicanTestConfig) (*ScheduledTestResult, error)
	billing    *BillingService
}

func NewChannelMonitorV3ProbeRunner(groups GroupRepository, gateway *GatewayService, openai *OpenAIGatewayService, concurrency *ConcurrencyService, tests *AccountTestService, billing *BillingService) *ChannelMonitorV3ProbeRunner {
	return &ChannelMonitorV3ProbeRunner{
		groups:     groups,
		router:     &channelMonitorV3GatewayRouter{gateway: gateway, openai: openai, concurrency: concurrency},
		runAccount: tests.RunPelicanBackground,
		billing:    billing,
	}
}

func (s *ChannelMonitorV3ProbeRunner) runSample(ctx context.Context, plan *channelMonitorV3ProbePlan, group *Group) (result *channelMonitorV3ProbeSample) {
	result = &channelMonitorV3ProbeSample{Status: "failed"}
	ctx = context.WithValue(ctx, qualityProbeContextKey{}, true)
	excluded := make(map[int64]struct{})
	total, priced := 0.0, false
	defer func() {
		if recover() != nil {
			result.Status, result.ErrorMessage = "failed", "probe_failed: account test panic"
		}
		if priced {
			result.CostUSD = &total
		}
	}()
	for attempt := 0; attempt < 3 && ctx.Err() == nil; attempt++ {
		route, err := s.router.route(ctx, group, plan.ModelID, excluded)
		if err != nil {
			if result.ErrorMessage == "" {
				result.ErrorMessage = fmt.Sprintf("no_available_account: %v", err)
			}
			return result
		}
		sample, cost := s.runAccountSample(ctx, route, plan.PelicanConfig)
		if cost != nil {
			total += *cost
			priced = true
		}
		result.AccountID = route.account.ID
		result.Status, result.ResponseText, result.ErrorMessage = sample.Status, sample.ResponseText, sample.ErrorMessage
		if !channelMonitorV3RetryBeforeOutput(sample) {
			return result
		}
		excluded[route.account.ID] = struct{}{}
	}
	return result
}

func (s *ChannelMonitorV3ProbeRunner) runAccountSample(ctx context.Context, route *channelMonitorV3ProbeRoute, cfg *PelicanTestConfig) (sample *ScheduledTestResult, cost *float64) {
	if route.release != nil {
		defer route.release()
	}
	usage := &pelicanTestUsageCollector{model: route.account.GetMappedModel(route.model)}
	defer func() { cost = channelMonitorV3ProbeCost(usage, s.billing, route.account) }()
	sample, err := s.runAccount(context.WithValue(ctx, pelicanTestUsageKey{}, usage), route.account.ID, route.model, cfg)
	if err != nil {
		return &ScheduledTestResult{Status: "failed", ErrorMessage: err.Error()}, nil
	}
	if sample == nil {
		return &ScheduledTestResult{Status: "failed", ErrorMessage: "probe_failed: no result"}, nil
	}
	return sample, nil
}

func channelMonitorV3RetryBeforeOutput(sample *ScheduledTestResult) bool {
	if sample.Status == "success" || sample.ResponseText != "" {
		return false
	}
	switch sample.ErrorMessage {
	case "Model returned empty output", "Response exceeds 4 MiB capture limit", "Output exceeds 2 MiB history limit", pelicanErrMaxTokens:
		return false
	}
	return !strings.HasPrefix(sample.ErrorMessage, pelicanErrRefused)
}
