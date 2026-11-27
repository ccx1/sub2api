package service

import (
	"context"
	"time"
)

type astraHarvestOutcomeKey struct{}
type astraHarvestOutcome struct {
	success bool
	reason  string
}

type astraSeedCooldownKey struct {
	target, source int64
	selection      string
}

// 一轮最多借用一个来源；不成功时由原自采链补采，沿用同一轮的预算和冷却。
func (s *OpenAIGatewayService) harvestVerifiedOpenAICodexTicket(ctx context.Context, account *Account, model string) {
	var seed *astraTicketSeed
	if account != nil && model == OpenAICodexStateProbeDefaultModel {
		seed = s.storedAstraSeed(ctx, account)
	}
	outcome := &astraHarvestOutcome{}
	attemptCtx := context.WithValue(ctx, astraHarvestOutcomeKey{}, outcome)
	attemptCtx = context.WithValue(attemptCtx, astraTicketSeedKey{}, seed)
	s.harvestVerifiedOpenAICodexTicketAttempt(attemptCtx, account, model)
	if seed == nil || outcome.success || ctx.Err() != nil || seed.selection != s.astraSelectionKey(ctx) {
		return
	}
	switch outcome.reason {
	case "controls_changed", "publish_failed", "borrow_material_invalid", "verification_deferred", "":
		return
	}
	key := astraSeedCooldownKey{account.ID, seed.account.ID, seed.selection}
	delay := codexTicketBackoffDelay(1, s.openAICodexTicketConfigContext(ctx))
	s.astraSeedCooldown.Range(func(key, value any) bool {
		if deadline, ok := value.(time.Time); !ok || !time.Now().Before(deadline) {
			s.astraSeedCooldown.Delete(key)
		}
		return true
	})
	s.astraSeedCooldown.Store(key, time.Now().Add(delay))
	// 释放借采租约后再进入自采，不能并发持有同账号的两份采集租约。
	s.harvestVerifiedOpenAICodexTicketAttempt(context.WithValue(ctx, astraTicketSeedKey{}, (*astraTicketSeed)(nil)), account, model)
}
