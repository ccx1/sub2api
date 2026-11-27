package service

import "context"

// 统一借票恢复采集会话；不参与借票的本地票据继续沿用原身份策略。

func (s *OpenAIGatewayService) harvestPinnedSessionForModel(ctx context.Context, account *Account, model string) string {
	if account == nil || model != OpenAICodexStateProbeDefaultModel || !s.UnifiedAstraTicketsEnabled(ctx) {
		return ""
	}
	if ticket := s.storedAstraTicket(ctx, account); ticket != nil {
		return ticket.SessionID
	}
	return ""
}

func (s *OpenAIGatewayService) harvestPinsCodexIdentity(ctx context.Context, account *Account, model string) bool {
	return s.harvestPinnedSessionForModel(ctx, account, model) != ""
}
