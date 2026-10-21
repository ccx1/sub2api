package service

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestCodexTicketCoverageCountsOnlyObservedIntervals(t *testing.T) {
	var tracker codexTicketCoverageTracker
	start := time.Unix(100, 0)
	tracker.observe(start, "one", map[int64]time.Time{1: start.Add(2 * time.Second), 2: {}})
	require.Nil(t, tracker.snapshot().AveragePercent)
	tracker.observe(start.Add(5*time.Second), "one", map[int64]time.Time{1: {}, 2: start.Add(time.Minute)})
	snapshot := tracker.snapshot()
	require.Equal(t, 2, snapshot.AccountCount)
	require.Equal(t, float64(2), snapshot.Accounts[1].ReadySeconds)
	require.Equal(t, float64(3), snapshot.Accounts[1].MissingSeconds)
	require.InDelta(t, 20, *snapshot.AveragePercent, 0.001)
	tracker.observe(start.Add(time.Minute), "one", map[int64]time.Time{1: {}, 2: {}})
	require.Equal(t, snapshot.Accounts[1].MissingSeconds, tracker.snapshot().Accounts[1].MissingSeconds, "sampling gaps must not invent missing time")
	tracker.interrupt()
	tracker.observe(start.Add(65*time.Second), "one", map[int64]time.Time{1: {}, 2: {}})
	require.Equal(t, snapshot.Accounts[1].MissingSeconds, tracker.snapshot().Accounts[1].MissingSeconds)
	tracker.observe(start.Add(70*time.Second), "two", map[int64]time.Time{1: {}})
	require.Nil(t, tracker.snapshot().AveragePercent, "scope/policy changes start a fresh observation window")
	require.Len(t, tracker.snapshot().Accounts, 1)
}

func TestCodexTicketCoverageSnapshotIsIndependent(t *testing.T) {
	var tracker codexTicketCoverageTracker
	start := time.Unix(100, 0)
	tracker.observe(start, "one", map[int64]time.Time{1: start.Add(time.Minute)})
	tracker.observe(start.Add(5*time.Second), "one", map[int64]time.Time{1: start.Add(time.Minute)})
	snapshot := tracker.snapshot()
	*snapshot.AveragePercent = 1
	row := snapshot.Accounts[1]
	*row.Percent = 2
	delete(snapshot.Accounts, 1)
	require.Equal(t, float64(100), *tracker.snapshot().AveragePercent)
	require.Equal(t, float64(100), *tracker.snapshot().Accounts[1].Percent)
}

func TestCodexTicketCoverageUsesLocalCredentialAndUsagePolicies(t *testing.T) {
	for _, kind := range []string{"state", "team", "cookie", "historical_unused", "historical_used", "historical_young", "consumed", "expired"} {
		t.Run(kind, func(t *testing.T) {
			now := time.Now()
			account := ticketTestAccount(41)
			cfg := config.NormalizeOpenAICodexTicketConfig(config.OpenAICodexTicketConfig{Enabled: true, Models: []string{usageTestModel}, FailClosed: true})
			ticket := usageTestTicket("U", time.Hour, now)
			switch kind {
			case "team":
				account.Credentials["plan_type"] = "team"
				ticket.State, ticket.Length = fakeCodexTicketState(332), 332
			case "cookie":
				gateway, existing, _ := codexCookiePendingEntryFixture(t, config.CodexTicketCredentialCookie)
				cfg = gateway.openAICodexTicketConfigForAccount(t.Context(), existing)
				ticket = gateway.lookupOpenAICodexTicket(existing, usageTestModel)
			case "historical_unused", "historical_used", "historical_young":
				cfg = historicalTestConfig(2)
				ticket.CapturedAt = now.Add(-8 * 24 * time.Hour)
				if kind == "historical_used" {
					ticket.HistoricalUsedAt = now
				}
				if kind == "historical_young" {
					ticket.CapturedAt = now
				}
			case "consumed":
				cfg.ConsumeAfterUse = true
				ticket.consumed = true
			case "expired":
				ticket.ExpiresAt = now.Add(-time.Second)
			}
			gateway := usageTestService(t, cfg, ticket)
			until := gateway.codexTicketCoverageReadyUntil(account, cfg, now)
			if kind == "historical_young" || kind == "consumed" || kind == "expired" {
				require.True(t, until.IsZero())
			} else {
				require.True(t, until.After(now))
			}
			stored := gateway.lookupOpenAICodexTicket(account, usageTestModel)
			require.Equal(t, ticket.HistoricalUsedAt, stored.HistoricalUsedAt, "sampling cannot start a first-use window")
		})
	}
}

type ticketCoverageRepo struct {
	AccountRepository
	accounts []Account
	err      error
	calls    atomic.Int32
}

func (r *ticketCoverageRepo) ListByPlatform(context.Context, string) ([]Account, error) {
	r.calls.Add(1)
	return r.accounts, r.err
}

func TestCodexTicketCoverageCollectorHonorsParticipationAndDoesNotQueryOnRead(t *testing.T) {
	active, disabled, optedOut, sharedPaused := ticketTestAccount(41), ticketTestAccount(42), ticketTestAccount(43), ticketTestAccount(44)
	disabled.Schedulable = false
	optedOut.Extra = map[string]any{OpenAICodexTicketEnabledExtraKey: false}
	sharedPaused.Extra = map[string]any{SharedPoolOwnerKey: int64(9), SharedPoolEnabledKey: false}
	repo := &ticketCoverageRepo{accounts: []Account{*active, *disabled, *optedOut, *sharedPaused}}
	svc := usageTestService(t, config.OpenAICodexTicketConfig{Models: []string{usageTestModel}}, usageTestTicket("U", time.Hour, time.Now()))
	svc.accountRepo = repo
	svc.observeCodexTicketCoverage(t.Context())
	snapshot := svc.CodexTicketCoverageSnapshot()
	require.Len(t, snapshot.Accounts, 1)
	require.Contains(t, snapshot.Accounts, int64(41))
	require.EqualValues(t, 1, repo.calls.Load())
	_, err := json.Marshal(snapshot)
	require.NoError(t, err)
	require.EqualValues(t, 1, repo.calls.Load(), "snapshot/API reads must not query or collect")
	repo.err = errors.New("offline")
	svc.observeCodexTicketCoverage(t.Context())
	require.Equal(t, snapshot.UpdatedAt, svc.CodexTicketCoverageSnapshot().UpdatedAt)
	svc.cfg.Gateway.OpenAICodexTicket.Enabled = false
	svc.observeCodexTicketCoverage(t.Context())
	require.Empty(t, svc.CodexTicketCoverageSnapshot().Accounts)
}

func TestCodexTicketCoverageLifecycleRunsAndStopsWithHarvester(t *testing.T) {
	repo := &ticketCoverageRepo{}
	svc := ticketTestService(t, config.OpenAICodexTicketConfig{Enabled: true}, nil)
	svc.accountRepo = repo
	svc.StartOpenAICodexTicketHarvester()
	require.Eventually(t, func() bool { return svc.CodexTicketCoverageSnapshot().UpdatedAt != nil }, time.Second, time.Millisecond)
	svc.StopOpenAICodexTicketHarvester()
	updated := svc.CodexTicketCoverageSnapshot().UpdatedAt
	require.NotNil(t, updated)
	require.GreaterOrEqual(t, repo.calls.Load(), int32(1))
	svc.StartOpenAICodexTicketHarvester()
	require.Equal(t, updated, svc.CodexTicketCoverageSnapshot().UpdatedAt, "a stopped lifecycle must not silently restart sampling")
}

func TestCodexTicketCoverageSamplingNeverConsumesInventoryOrStartsHistoricalUse(t *testing.T) {
	for _, historical := range []bool{false, true} {
		now := time.Now()
		cfg := config.NormalizeOpenAICodexTicketConfig(config.OpenAICodexTicketConfig{Enabled: true, Models: []string{usageTestModel}, ConsumeAfterUse: true})
		if historical {
			cfg = historicalTestConfig(2)
		}
		ticket := usageTestTicket("U", 8*24*time.Hour, now)
		svc := usageTestService(t, cfg, ticket)
		account := ticketTestAccount(41)
		repo := &ticketCoverageRepo{accounts: []Account{*account}}
		svc.accountRepo = repo
		before, err := json.Marshal(svc.openaiCodexTicketsValue(account.ID, usageTestModel))
		require.NoError(t, err)
		for range 3 {
			svc.observeCodexTicketCoverage(t.Context())
		}
		after, err := json.Marshal(svc.openaiCodexTicketsValue(account.ID, usageTestModel))
		require.NoError(t, err)
		require.JSONEq(t, string(before), string(after))
		require.Nil(t, svc.codexTicketConsumptionIndex(account.ID, false))
		require.Zero(t, svc.lookupOpenAICodexTicketForUse(account, usageTestModel, cfg).HistoricalUsedAt)
	}
}

func (s *OpenAIGatewayService) openaiCodexTicketsValue(accountID int64, model string) any {
	raw, _ := s.openaiCodexTickets.Load(openAICodexTicketKey(accountID, model))
	return raw
}
