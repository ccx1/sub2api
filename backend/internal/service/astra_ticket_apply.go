package service

import (
	"context"
	"errors"
	"net/http"
	"time"
)

func (s *OpenAIGatewayService) applyStoredAstraBusinessRequest(req *http.Request, account *Account) (string, bool, error) {
	ctx := req.Context()
	if !s.UnifiedAstraTicketsEnabled(ctx) || IsNativeQualityProbe(ctx) ||
		!openAICPSAllowsRequestTickets(account) {
		return "", false, nil
	}
	receipt, _ := ctx.Value(openAICodexTicketReceiptKey{}).(*openAICodexTicketReceipt)
	if receipt == nil || receipt.ticket.Model != OpenAICodexStateProbeDefaultModel ||
		receipt.ticket.Astra == nil && AstraTicketBorrowingDisabled(ctx) {
		return "", false, nil
	}
	if containsAstraAccount(s.cfg.AstraRouting(ctx).CookiePool.SourceAccountIDs, account.ID) {
		ticket := &receipt.ticket
		if ticket.Astra == nil || ticket.Astra.SelectionKey != s.astraSelectionKey(ctx) || !ticket.valid(time.Now(), 780) {
			return "", false, ErrOpenAICodexTicketUnavailable
		}
		if _, err := s.restoreAstraTicketProxy(ctx, account, ticket.Astra, account.ID); err != nil {
			return "", false, err
		}
		ticket.applyHeaders(req.Header)
		return ticket.Astra.ProxyURL, true, nil
	}
	if !containsAstraAccount(s.cfg.AstraRouting(ctx).CookiePool.TargetAccountIDs, account.ID) {
		return "", false, nil
	}
	proxy, release, err := s.ApplyStoredAstraTarget(ctx, req.Header, account.ID, "sse")
	release()
	return proxy, err == nil, err
}

func (s *OpenAIGatewayService) ApplyStoredAstraTarget(ctx context.Context, h http.Header, id int64, protocol string) (string, func(), error) {
	release := func() {}
	if !s.UnifiedAstraTicketsEnabled(ctx) || !containsAstraAccount(s.cfg.AstraRouting(ctx).CookiePool.TargetAccountIDs, id) {
		return "", release, errors.New("configuration_changed")
	}
	if err := ctx.Err(); err != nil {
		return "", release, err
	}
	if protocol != "sse" {
		return "", release, ErrOpenAICodexTicketUnavailable
	}
	a, err := s.astraTicketAccount(ctx, id)
	if err != nil {
		return "", release, err
	}
	ticket := s.storedAstraTicket(ctx, a)
	if receipt, ok := ctx.Value(openAICodexTicketReceiptKey{}).(*openAICodexTicketReceipt); ok && receipt != nil && receipt.account.ID == id {
		if receipt.ticket.AccountID != id || !receipt.ticket.usable(time.Now(), a, s.openAICodexTicketConfigForAccount(ctx, a)) {
			return "", release, ErrOpenAICodexTicketUnavailable
		}
		ticket = &receipt.ticket
	}
	if ticket == nil || ticket.Astra == nil || !ticket.valid(time.Now(), 780) || ticket.Astra.SelectionKey != s.astraSelectionKey(ctx) {
		return "", release, ErrOpenAICodexTicketUnavailable
	}
	if h.Get("Authorization") == "" || h.Get("ChatGPT-Account-ID") != a.GetCredential("chatgpt_account_id") {
		return "", release, errors.New("configuration_changed")
	}
	source := a
	if sourceID := ticket.Astra.SourceAccountID; sourceID > 0 {
		if !containsAstraAccount(s.cfg.AstraRouting(ctx).CookiePool.SourceAccountIDs, sourceID) {
			return "", release, ErrAstraDonorUnavailable
		}
		source, err = s.astraTicketAccount(ctx, sourceID)
		if err != nil || ValidateExclusiveAstraDonor(ctx, s.accountRepo, source) != nil {
			return "", release, ErrAstraDonorUnavailable
		}
	}
	if _, err = s.restoreAstraTicketProxy(ctx, source, ticket.Astra, id); err != nil {
		return "", release, err
	}
	ticket.applyHeaders(h)
	return ticket.Astra.ProxyURL, release, nil
}

func (s *OpenAIGatewayService) StoredAstraSnapshot(ctx context.Context) AstraGatewayRuntime {
	settings := s.cfg.AstraRouting(ctx)
	result := AstraGatewayRuntime{GeneratedAt: time.Now(), Revision: settings.Revision,
		Sources: []AstraRouteStatus{}, Targets: []AstraRouteStatus{}, WS: []AstraWSStatus{}}
	project := func(id int64, target bool) AstraRouteStatus {
		row := AstraRouteStatus{AccountID: id, State: "waiting", Reason: "target_not_verified"}
		a, err := s.astraTicketAccount(ctx, id)
		if err != nil {
			row.Reason = "account_unavailable"
			return row
		}
		ticket := s.storedAstraTicket(ctx, a)
		if ticket == nil {
			return row
		}
		row.State, row.Reason = "candidate", "source_passed_pending_target"
		if target {
			row.State, row.Reason = "ready", "target_probe_passed"
		}
		expires := ticket.hardExpiresAt()
		row.CheckedAt, row.ExpiresAt = &ticket.CapturedAt, &expires
		row.RemainingSeconds = int64(time.Until(expires).Seconds())
		return row
	}
	for _, id := range settings.CookiePool.SourceAccountIDs {
		result.Sources = append(result.Sources, project(id, false))
	}
	for _, id := range settings.CookiePool.TargetAccountIDs {
		row := project(id, true)
		result.Targets = append(result.Targets, row)
		if row.State == "ready" {
			result.ReadyRoutes++
		}
	}
	return result
}
