package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
)

func (s *OpenAIGatewayService) runCodexTicketCoverageLoop(ctx context.Context) {
	ticker := time.NewTicker(codexTicketCoverageInterval)
	defer ticker.Stop()
	for {
		cycle, cancel := context.WithTimeout(ctx, 4*time.Second)
		s.observeCodexTicketCoverage(cycle)
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *OpenAIGatewayService) observeCodexTicketCoverage(ctx context.Context) {
	if s.accountRepo == nil {
		return
	}
	cfg := s.openAICodexTicketConfigContext(ctx)
	if !cfg.Enabled {
		s.openaiCodexTicketCoverage.observe(time.Now(), "disabled", nil)
		return
	}
	accounts, err := s.accountRepo.ListByPlatform(ctx, PlatformOpenAI)
	if err != nil || ctx.Err() != nil {
		s.openaiCodexTicketCoverage.interrupt()
		return
	}
	accounts = append([]Account(nil), accounts...)
	sort.Slice(accounts, func(i, j int) bool { return accounts[i].ID < accounts[j].ID })
	now := time.Now()
	until := make(map[int64]time.Time)
	hash := sha256.New()
	_ = json.NewEncoder(hash).Encode(cfg)
	for i := range accounts {
		if ctx.Err() != nil {
			s.openaiCodexTicketCoverage.interrupt()
			return
		}
		account := &accounts[i]
		if !isOpenAICodexTicketAccount(account) || !openAICodexTicketHarvestEnabled(account) || !openAICPSAllowsRequestTickets(account) || !codexTicketCoverageSupportsModel(account, cfg) {
			continue
		}
		effective := resolveCodexTicketCredentialConfig(account, cfg)
		_ = json.NewEncoder(hash).Encode(struct {
			ID            int64
			Tier, Binding string
			Config        config.OpenAICodexTicketConfig
		}{account.ID, openAICodexTicketSubscriptionTier(account), openAICodexTicketAccountBinding(account), effective})
		until[account.ID] = s.codexTicketCoverageReadyUntil(account, effective, now)
	}
	if ctx.Err() != nil {
		s.openaiCodexTicketCoverage.interrupt()
		return
	}
	s.openaiCodexTicketCoverage.observe(now, hex.EncodeToString(hash.Sum(nil)), until)
}

func codexTicketCoverageSupportsModel(account *Account, cfg config.OpenAICodexTicketConfig) bool {
	for _, model := range cfg.Models {
		model = normalizeOpenAICodexTicketModel(model)
		if model != "" && isOpenAICodexTicketAccount(account, model) {
			return true
		}
	}
	return false
}

func (s *OpenAIGatewayService) codexTicketCoverageReadyUntil(account *Account, cfg config.OpenAICodexTicketConfig, now time.Time) time.Time {
	var expiry time.Time
	for _, model := range cfg.Models {
		model = normalizeOpenAICodexTicketModel(model)
		if model == "" || !isOpenAICodexTicketAccount(account, model) {
			continue
		}
		ticket := s.lookupOpenAICodexTicketForUse(account, model, cfg)
		if ticket == nil || !ticket.usable(now, account, cfg) {
			continue
		}
		end := ticket.effectiveExpiresAt(cfg)
		if config.CodexTicketUsageAgedEnabled(cfg) {
			end = ticket.historicalExpires(cfg)
			if end.IsZero() {
				// 未使用历史票没有业务倒计时，只预测下一采样区间，不启动首用。
				end = now.Add(codexTicketCoverageInterval)
			}
		}
		if end.After(expiry) {
			expiry = end
		}
	}
	return expiry
}
