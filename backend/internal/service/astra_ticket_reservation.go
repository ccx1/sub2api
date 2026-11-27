package service

import (
	"context"
	"errors"
)

func (s *OpenAIGatewayService) reserveStoredAstraHarvest(ctx context.Context, account *Account, model string, seed *astraTicketSeed) (context.Context, openAICodexTicketProxy, error) {
	material := seed.ticket.Astra
	policy, err := s.codexTicketProxyPolicy(ctx, account)
	proxy := openAICodexTicketProxy{url: material.ProxyURL, proxyID: material.ProxyID, policy: policy}
	if err != nil {
		return ctx, proxy, err
	}
	if seed.proxy != nil {
		proxy.proxyName = seed.proxy.Name
	}
	if err := s.checkCodexTicketBusinessIdle(ctx, account); err != nil {
		return ctx, proxy, err
	}
	scheduler, shared := s.accountRepo.(CodexTicketScheduler)
	if !shared {
		return ctx, proxy, nil
	}
	cfg := s.openAICodexTicketConfigContext(ctx)
	if cfg.TicketProtection().ProxyIPProtectionEnabled && seed.proxy == nil && material.ProxyURL != "" {
		return ctx, proxy, errors.New("codex ticket IP protection requires a managed harvest proxy")
	}
	request := CodexTicketReserveRequest{AccountID: account.ID, Model: model, Models: s.codexTicketPendingModels(ctx, account, cfg),
		Config: cfg, Strategy: account.CodexTicketProxyStrategy(), Manual: isCodexTicketManualRetry(ctx),
		FixedProxy: seed.proxy, Selection: ProxyPoolSelection{AccountID: account.ID}, AllowDirectOnEmpty: material.ProxyURL == ""}
	reservation, err := s.reserveCodexTicketWithManualWait(ctx, scheduler, request)
	if err != nil || reservation == nil {
		if err == nil {
			err = errors.New("codex ticket reservation unavailable")
		}
		return ctx, proxy, err
	}
	return context.WithValue(ctx, codexTicketScheduleKey{}, &codexTicketSchedule{scheduler: scheduler, reservation: reservation}), proxy, nil
}
