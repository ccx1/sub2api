package service

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestAstraStoredTicketsCancellationAndRestart(t *testing.T) {
	svc, repo := astraStoredTicketFixture(t, func(*http.Request) (*http.Response, error) {
		return astraStoredTicketResponse(fakeCodexTicketState(780)), nil
	})
	svc.harvestVerifiedOpenAICodexTicket(t.Context(), repo.accounts[1], OpenAICodexStateProbeDefaultModel)
	svc.harvestVerifiedOpenAICodexTicket(t.Context(), repo.accounts[2], OpenAICodexStateProbeDefaultModel)
	restarted, _ := astraStoredTicketFixture(t, func(*http.Request) (*http.Response, error) { t.Fatal("business must not collect"); return nil, nil })
	restarted.accountRepo = repo
	h := http.Header{}
	h.Set("Authorization", "Bearer target-token")
	h.Set("ChatGPT-Account-ID", "target-workspace")
	proxy, release, err := restarted.ApplyStoredAstraTarget(t.Context(), h, 2, "sse")
	require.NoError(t, err)
	release()
	require.NotEmpty(t, proxy)
	require.Contains(t, h.Get("Cookie"), "route-a")
	snapshot, err := restarted.applyOpenAICodexTicketSnapshot(t.Context(), repo.accounts[2], OpenAICodexStateProbeDefaultModel, h)
	require.NoError(t, err)
	require.ErrorIs(t, codexTicketWSReceiptFromSnapshot(snapshot).validate(time.Now()), ErrOpenAICodexTicketUnavailable)
	_, release, err = restarted.ApplyStoredAstraTarget(t.Context(), h, 2, "websocket")
	require.ErrorIs(t, err, ErrOpenAICodexTicketUnavailable, "SSE proof cannot qualify a WS ticket")
	release()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, release, err = restarted.ApplyStoredAstraTarget(ctx, h, 2, "sse")
	require.ErrorIs(t, err, context.Canceled)
	release()
}

func TestAstraStoredTicketsBorrowFailureFallsBackToSelfCollection(t *testing.T) {
	borrowed, own := 0, 0
	svc, repo := astraStoredTicketFixture(t, func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("Authorization") == "Bearer target-token" {
			if req.Header.Get(openAICodexTurnStateHeader) != "" && borrowed == 0 {
				borrowed++
				return &http.Response{StatusCode: 502, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"error":"unavailable"}`))}, nil
			}
			own++
		}
		return astraStoredTicketResponse(fakeCodexTicketState(780)), nil
	})
	svc.harvestVerifiedOpenAICodexTicket(t.Context(), repo.accounts[1], OpenAICodexStateProbeDefaultModel)
	svc.harvestVerifiedOpenAICodexTicket(withCodexTicketManualRetry(t.Context()), repo.accounts[2], OpenAICodexStateProbeDefaultModel)
	require.Equal(t, 1, borrowed)
	require.Greater(t, own, 0)
	ticket := svc.storedAstraTicket(t.Context(), repo.accounts[2])
	require.NotNil(t, ticket)
	require.Zero(t, ticket.Astra.SourceAccountID)
}

func TestAstraStoredHTTPContractSimulation(t *testing.T) {
	base := os.Getenv("SUB2API_ASTRA_SIMULATION_URL")
	if base == "" {
		t.Skip("set SUB2API_ASTRA_SIMULATION_URL to the local Postman simulation")
	}
	svc, repo := astraStoredTicketFixture(t, func(req *http.Request) (*http.Response, error) {
		endpoint, err := url.Parse(base + req.URL.Path)
		require.NoError(t, err)
		copy := req.Clone(req.Context())
		copy.URL, copy.Host = endpoint, endpoint.Host
		return http.DefaultClient.Do(copy)
	})
	svc.harvestVerifiedOpenAICodexTicket(t.Context(), repo.accounts[1], OpenAICodexStateProbeDefaultModel)
	svc.harvestVerifiedOpenAICodexTicket(t.Context(), repo.accounts[2], OpenAICodexStateProbeDefaultModel)
	require.NotNil(t, svc.storedAstraTicket(t.Context(), repo.accounts[2]))
	require.Equal(t, config.CodexTicketRefreshReplace, svc.openAICodexTicketConfig().RefreshStrategy)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, chatgptCodexURL, strings.NewReader(`{"model":"gpt-6-astra","stream":true}`))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer target-token")
	req.Header.Set("ChatGPT-Account-ID", "target-workspace")
	require.NoError(t, svc.applyOpenAICodexTicketRequest(repo.accounts[2], OpenAICodexStateProbeDefaultModel, req))
	resp, err := svc.doOpenAIUpstream(req, "must-not-select-another-exit", repo.accounts[2])
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	_, err = io.Copy(io.Discard, resp.Body)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	req, err = http.NewRequestWithContext(t.Context(), http.MethodPost, chatgptCodexURL, strings.NewReader("{}"))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer tok")
	req.Header.Set("ChatGPT-Account-ID", "acc-1")
	require.NoError(t, svc.applyOpenAICodexTicketRequest(repo.accounts[1], OpenAICodexStateProbeDefaultModel, req))
	proxy, applied, err := svc.applyStoredAstraBusinessRequest(req, repo.accounts[1])
	require.NoError(t, err)
	require.True(t, applied)
	require.Equal(t, "http://harvest.example:8080", proxy)
}
