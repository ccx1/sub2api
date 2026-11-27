package service

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type astraStoredTicketRepo struct {
	AccountRepository
	accounts map[int64]*Account
	failSave bool
}

func (r *astraStoredTicketRepo) GetByID(_ context.Context, id int64) (*Account, error) {
	if a := r.accounts[id]; a != nil {
		return cloneOpenAICodexTicketAccount(a), nil
	}
	return nil, ErrAccountNotFound
}

func (r *astraStoredTicketRepo) GetCodexTicketAccountSnapshot(ctx context.Context, id int64) (*Account, error) {
	return r.GetByID(ctx, id)
}

func (r *astraStoredTicketRepo) UpdateExtra(_ context.Context, id int64, patch map[string]any) error {
	if r.failSave {
		return errors.New("test persistence failure")
	}
	for key, value := range patch {
		r.accounts[id].Extra[key] = value
	}
	return nil
}

func astraStoredTicketFixture(t *testing.T, send func(*http.Request) (*http.Response, error)) (*OpenAIGatewayService, *astraStoredTicketRepo) {
	t.Helper()
	cfg := config.OpenAICodexTicketConfig{Enabled: true, Models: []string{"gpt-6-astra"}, TargetLength: 780,
		TTLSeconds: 120, HarvestProxyURL: "http://harvest.example:8080", FailClosed: true,
		RefreshStrategy: config.CodexTicketRefreshReplace}
	svc := ticketTestService(t, cfg, &codexTicketFuncUpstream{do: send})
	svc.cfg.Gateway.CodexGatewayPin = config.CodexGatewayPinConfig{Enabled: true,
		SourceAccountIDs: []int64{1}, TargetAccountIDs: []int64{2}, IPAffinity: true}
	repo := &astraStoredTicketRepo{accounts: map[int64]*Account{}}
	for _, id := range []int64{1, 2} {
		a := ticketTestAccount(id)
		a.Extra = map[string]any{}
		if id == 2 {
			a.Credentials = map[string]any{"access_token": "target-token", "chatgpt_account_id": "target-workspace"}
		}
		repo.accounts[id] = a
	}
	svc.accountRepo = repo
	return svc, repo
}

func astraStoredTicketResponse(state string) *http.Response {
	response := codexTicketCompletedResponse("gpt-6-astra", state)
	response.Header.Add("Set-Cookie", "__oailb=route-a; Path=/; Secure; Max-Age=600")
	response.Header.Add("Set-Cookie", "__cflb=lb-a; Path=/; Secure; Max-Age=600")
	return response
}

func TestAstraStoredTicketsBorrowDuringCollectionAndRestoreWholeBundle(t *testing.T) {
	var requests []*http.Request
	sourceState := fakeCodexTicketState(780)
	targetState := openAICodexTicketStatePrefix + strings.Repeat("T", 780-len(openAICodexTicketStatePrefix))
	svc, repo := astraStoredTicketFixture(t, func(req *http.Request) (*http.Response, error) {
		requests = append(requests, req.Clone(req.Context()))
		if req.Header.Get("Authorization") == "Bearer target-token" {
			return astraStoredTicketResponse(targetState), nil
		}
		return astraStoredTicketResponse(sourceState), nil
	})
	svc.harvestVerifiedOpenAICodexTicket(t.Context(), repo.accounts[1], "gpt-6-astra")
	source := svc.lookupOpenAICodexTicket(repo.accounts[1], "gpt-6-astra")
	require.NotNil(t, source)
	require.NotNil(t, source.Astra)
	before := len(requests)
	svc.harvestVerifiedOpenAICodexTicket(t.Context(), repo.accounts[2], "gpt-6-astra")
	require.Greater(t, len(requests), before)
	first := requests[before]
	require.Equal(t, "Bearer target-token", first.Header.Get("Authorization"))
	require.Equal(t, "target-workspace", first.Header.Get("ChatGPT-Account-ID"))
	require.Equal(t, sourceState, first.Header.Get(openAICodexTurnStateHeader))
	require.Contains(t, first.Header.Get("Cookie"), "__oailb=route-a")
	target := svc.lookupOpenAICodexTicket(repo.accounts[2], "gpt-6-astra")
	require.NotNil(t, target)
	require.NotNil(t, target.Astra)
	require.Equal(t, int64(1), target.Astra.SourceAccountID)
	require.Equal(t, targetState, target.State)
	h := http.Header{"Authorization": []string{"Bearer target-token"}, "Chatgpt-Account-Id": []string{"target-workspace"}, "Cookie": []string{"client=must-be-removed"}}
	before = len(requests)
	proxy, release, err := svc.ApplyStoredAstraTarget(t.Context(), h, 2, "sse")
	require.NoError(t, err)
	release()
	require.Equal(t, "http://harvest.example:8080", proxy)
	require.Equal(t, targetState, h.Get(openAICodexTurnStateHeader))
	require.Equal(t, target.SessionID, h.Get("session_id"))
	require.Contains(t, h.Get("Cookie"), "__oailb=route-a")
	require.NotContains(t, h.Get("Cookie"), "client=")
	require.Equal(t, "Bearer target-token", h.Get("Authorization"))
	require.Len(t, requests, before, "business reuse must not mint or verify tickets")
}

func TestAstraStoredTicketsDoNotPublishAfterSelectionChanges(t *testing.T) {
	var svc *OpenAIGatewayService
	svc, repo := astraStoredTicketFixture(t, func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("Authorization") == "Bearer target-token" {
			svc.cfg.Gateway.CodexGatewayPin.SourceAccountIDs = []int64{99}
		}
		return astraStoredTicketResponse(fakeCodexTicketState(780)), nil
	})
	svc.harvestVerifiedOpenAICodexTicket(t.Context(), repo.accounts[1], "gpt-6-astra")
	svc.harvestVerifiedOpenAICodexTicket(t.Context(), repo.accounts[2], "gpt-6-astra")
	require.Nil(t, svc.lookupOpenAICodexTicket(repo.accounts[2], "gpt-6-astra"))
}

func TestAstraStoredTicketsRespectFailureAndVMIsolation(t *testing.T) {
	calls := 0
	svc, repo := astraStoredTicketFixture(t, func(*http.Request) (*http.Response, error) {
		calls++
		return astraStoredTicketResponse(fakeCodexTicketState(780)), nil
	})
	repo.failSave = true
	svc.harvestVerifiedOpenAICodexTicket(t.Context(), repo.accounts[1], "gpt-6-astra")
	require.Nil(t, svc.lookupOpenAICodexTicket(repo.accounts[1], "gpt-6-astra"))
	repo.failSave = false
	repo.accounts[1].Extra[AccountExecutionModeExtraKey] = AccountExecutionModeVM2API
	before := calls
	require.Error(t, svc.PrepareStoredAstraSources(t.Context()))
	require.Equal(t, before, calls)
	h := http.Header{"Authorization": []string{"Bearer target-token"}, "Chatgpt-Account-Id": []string{"target-workspace"}}
	_, release, err := svc.ApplyStoredAstraTarget(t.Context(), h, 2, "sse")
	require.Error(t, err)
	release()
	require.Equal(t, before, calls)
}

func TestAstraStoredTicketMaterialExpiryAndDeepCopy(t *testing.T) {
	now := time.Now()
	ticket := &openAICodexTicket{State: fakeCodexTicketState(780), Length: 780, ExpiresAt: now.Add(time.Hour),
		Astra: &astraTicketMaterial{ExpiresAt: now.Add(-time.Second), Headers: http.Header{"User-Agent": []string{"original"}},
			Cookies: []*http.Cookie{{Name: "__oailb", Value: "original"}}}}
	require.False(t, ticket.valid(now, 780))
	copy := codexTicketLeaf(ticket)
	copy.Astra.Headers.Set("User-Agent", "changed")
	copy.Astra.Cookies[0].Value = "changed"
	require.Equal(t, "original", ticket.Astra.Headers.Get("User-Agent"))
	require.Equal(t, "original", ticket.Astra.Cookies[0].Value)
}
