package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type accountTicketUpstream struct {
	do func(*http.Request, string, *tlsfingerprint.Profile) (*http.Response, error)
}

func (u *accountTicketUpstream) Do(r *http.Request, p string, _ int64, _ int) (*http.Response, error) {
	return u.do(r, p, nil)
}
func (u *accountTicketUpstream) DoWithTLS(r *http.Request, p string, _ int64, _ int, profile *tlsfingerprint.Profile) (*http.Response, error) {
	return u.do(r, p, profile)
}

func TestAccountTestStoredTicketUsesFinalMappedModel(t *testing.T) {
	for _, mode := range []string{AccountTestModeDefault, "pelican", AccountTestModeCompact} {
		t.Run(mode, func(t *testing.T) {
			gateway, account, ticket, _ := ticketWatchdogFixture(t)
			account.Credentials["model_mapping"] = map[string]any{"test-alias": ticket.Model}
			account.Extra = map[string]any{AntiDegradationExtraKey: true, "tls_fingerprint_builtin": "nodejs24"}
			proxy := &Proxy{ID: 7, Protocol: "http", Host: "business.invalid", Port: 8080}
			account.ProxyID, account.Proxy = &proxy.ID, proxy
			calls := 0
			upstream := &accountTicketUpstream{do: func(req *http.Request, actualProxy string, profile *tlsfingerprint.Profile) (*http.Response, error) {
				calls++
				require.Equal(t, ticket.State, req.Header.Get(openAICodexTurnStateHeader))
				require.Equal(t, proxy.URL(), actualProxy)
				require.NotNil(t, profile)
				require.True(t, gateway.codexTicketRequestBound(req, account))
				require.True(t, AstraTicketBorrowingDisabled(req.Context()))
				require.Error(t, gateway.checkCodexTicketBusinessIdle(t.Context(), account))
				body, err := io.ReadAll(req.Body)
				require.NoError(t, err)
				require.Equal(t, ticket.Model, gjson.GetBytes(body, "model").String())
				response := codexTicketCompletedResponse(ticket.Model, "")
				if mode == AccountTestModeCompact {
					response.Body = io.NopCloser(strings.NewReader(compactProbeSSESuccessBody))
				}
				return response, nil
			}}
			gateway.httpUpstream = upstream
			svc := &AccountTestService{openaiGatewayService: gateway, httpUpstream: upstream}
			ctx, _ := newTestContext()
			if mode == "pelican" {
				ctx.Request = ctx.Request.WithContext(withPelicanTestOptions(ctx.Request.Context(), pelicanTestOptions{prompt: "synthetic quality prompt", reasoningEffort: "high"}))
			}
			testMode := mode
			if mode == "pelican" {
				testMode = AccountTestModeDefault
			}
			require.NoError(t, svc.testOpenAIAccountConnection(ctx, account, "test-alias", "", testMode))
			require.Equal(t, 1, calls)
			require.NoError(t, gateway.checkCodexTicketBusinessIdle(t.Context(), account))
		})
	}
}

func TestAccountTestStoredCookieBundleAndLifecycle(t *testing.T) {
	for _, mode := range []string{config.CodexTicketCredentialCookie, config.CodexTicketCredentialCookieState} {
		t.Run(mode, func(t *testing.T) {
			gateway, account, _ := codexCookiePendingEntryFixture(t, mode)
			body := `{"model":"gpt-6-astra","stream":true}`
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, chatgptCodexAPIURL, strings.NewReader(body))
			require.NoError(t, err)
			calls := 0
			upstream := &accountTicketUpstream{do: func(sent *http.Request, _ string, _ *tlsfingerprint.Profile) (*http.Response, error) {
				calls++
				require.Equal(t, "ticket_session=initial-private", sent.Header.Get("Cookie"))
				require.True(t, gateway.codexTicketRequestBound(sent, account))
				require.Error(t, gateway.checkCodexTicketBusinessIdle(t.Context(), account))
				payload, err := io.ReadAll(sent.Body)
				require.NoError(t, err)
				require.Equal(t, body, string(payload), "reading final model must preserve the request body")
				response := codexTicketCompletedResponse("gpt-6-astra", "")
				response.Header.Add("Set-Cookie", "ticket_session=candidate; Path=/backend-api; Secure; Max-Age=300")
				return response, nil
			}}
			svc := &AccountTestService{openaiGatewayService: gateway, httpUpstream: upstream}
			manager := &PluginManager{}
			manager.route.Store(&pluginRoute{pluginID: 1, rolloutPercent: 100, unavailable: "unexpected plugin routing"})
			svc.pluginManager = manager
			response, err := svc.doOpenAIAccountTestUpstream(req, "", account, true)
			require.NoError(t, err)
			require.Equal(t, 1, calls)
			require.NotNil(t, gateway.pendingCodexTicketCookies(account.ID, "gpt-6-astra"))
			require.Error(t, gateway.checkCodexTicketBusinessIdle(t.Context(), account))
			require.NoError(t, response.Body.Close())
			require.NoError(t, response.Body.Close())
			require.NoError(t, gateway.checkCodexTicketBusinessIdle(t.Context(), account))
		})
	}
}

func TestAccountTestTicketAdmissionAndObservationBoundary(t *testing.T) {
	for _, outcome := range []string{"missing", "expired", "disabled", "other_model", "source", "native_quality", "transport_error"} {
		t.Run(outcome, func(t *testing.T) {
			gateway, account, ticket, _ := ticketWatchdogFixture(t)
			ctx, model := t.Context(), ticket.Model
			switch outcome {
			case "missing":
				gateway.openaiCodexTickets.Delete(openAICodexTicketKey(account.ID, model))
			case "expired":
				ticket.ExpiresAt = time.Now().Add(-time.Second)
				gateway.openaiCodexTickets.Store(openAICodexTicketKey(account.ID, model), ticket)
			case "disabled":
				account.Extra = map[string]any{OpenAICodexTicketEnabledExtraKey: false}
			case "other_model":
				model = "other-model"
			case "source":
				ctx = WithAstraSourceAcquisition(ctx)
			case "native_quality":
				ctx = WithNativeQualityProbe(ctx)
			}
			calls := 0
			upstream := &accountTicketUpstream{do: func(sent *http.Request, _ string, _ *tlsfingerprint.Profile) (*http.Response, error) {
				calls++
				if outcome == "transport_error" {
					return nil, io.ErrUnexpectedEOF
				}
				require.Empty(t, sent.Header.Get(openAICodexTurnStateHeader))
				return codexTicketCompletedResponse(model, ""), nil
			}}
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, chatgptCodexAPIURL, strings.NewReader(`{"model":"`+model+`"}`))
			require.NoError(t, err)
			svc := &AccountTestService{openaiGatewayService: gateway, httpUpstream: upstream}
			resp, err := svc.doOpenAIAccountTestUpstream(req, "", account, true)
			switch outcome {
			case "missing", "expired":
				require.ErrorIs(t, err, ErrOpenAICodexTicketUnavailable)
				require.Zero(t, calls, "fail-closed never sends or harvests")
			case "transport_error":
				require.ErrorIs(t, err, io.ErrUnexpectedEOF)
				require.Equal(t, 1, calls, "never replay a sent test")
			default:
				require.NoError(t, err)
				require.Equal(t, 1, calls)
				require.NoError(t, resp.Body.Close())
			}
			require.NoError(t, gateway.checkCodexTicketBusinessIdle(context.Background(), account))
		})
	}
}

func TestAstraSourceAccountTestNeverMutatesAccountState(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusUnauthorized, http.StatusTooManyRequests} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			account := ticketTestAccount(41)
			repo := &openAIAccountTestRepo{}
			response := codexTicketCompletedResponse("gpt-6-astra", "")
			response.StatusCode = status
			response.Header.Set("X-Codex-Primary-Used-Percent", "98")
			response.Header.Set("X-Codex-Primary-Reset-After-Seconds", "120")
			svc := &AccountTestService{accountRepo: repo, httpUpstream: &httpUpstreamRecorder{resp: response}}
			ctx, _ := newTestContext()
			ctx.Request = ctx.Request.WithContext(WithAstraSourceAcquisition(t.Context()))
			err := svc.testOpenAIAccountConnection(ctx, account, "gpt-6-astra", "", AccountTestModeDefault)
			if status == http.StatusOK {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
			require.Empty(t, repo.updatedExtra)
			require.Zero(t, repo.setErrorID)
			require.Zero(t, repo.rateLimitedID)
		})
	}
}

func TestAstraSourceCompactTestNeverMutatesAccountState(t *testing.T) {
	account := ticketTestAccount(41)
	repo := &openAIAccountTestRepo{}
	response := codexTicketCompletedResponse("gpt-6-astra", "")
	response.StatusCode = http.StatusUnauthorized
	svc := &AccountTestService{accountRepo: repo, httpUpstream: &httpUpstreamRecorder{resp: response}}
	ctx, _ := newTestContext()
	ctx.Request = ctx.Request.WithContext(WithAstraSourceAcquisition(t.Context()))
	require.Error(t, svc.testOpenAICompactConnection(ctx, account, "gpt-6-astra"))
	require.Empty(t, repo.updatedExtra)
	require.Zero(t, repo.setErrorID)
	require.Zero(t, repo.rateLimitedID)
}
