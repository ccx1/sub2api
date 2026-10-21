package service

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestOpenAICPSTicketGatesPreserveNormalAndHarvestParticipation(t *testing.T) {
	for _, test := range []struct {
		name                                          string
		cps, tickets, global, accountEnabled, blocked bool
	}{
		{"normal", false, false, true, true, true},
		{"cps_ticket_off", true, false, true, true, false},
		{"cps_ticket_on", true, true, true, true, true},
		{"global_off", true, true, false, true, false},
		{"account_ticket_off", true, true, true, false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			cfg := config.OpenAICodexTicketConfig{Enabled: test.global, Models: []string{"gpt-6-astra"}, FailClosed: true}
			account := ticketTestAccount(41)
			account.Extra = map[string]any{OpenAICPSEnabledExtraKey: test.cps, OpenAICPSTicketEnabledExtraKey: test.tickets, OpenAICodexTicketEnabledExtraKey: test.accountEnabled}
			svc := ticketTestService(t, cfg, nil)
			require.Equal(t, test.blocked, svc.openAICodexTicketBlocksAccountContext(context.Background(), account, "gpt-6-astra"))
			require.Equal(t, test.blocked, svc.openAICodexTicketBlocksAccount(account, "gpt-6-astra"))
			req, err := http.NewRequest(http.MethodPost, chatgptCodexURL, nil)
			require.NoError(t, err)
			err = svc.applyOpenAICodexTicketRequest(account, "gpt-6-astra", req)
			if test.blocked {
				require.ErrorIs(t, err, ErrOpenAICodexTicketUnavailable)
			} else {
				require.NoError(t, err)
			}
			require.Empty(t, req.Header.Get("x-codex-turn-state"))
			require.Empty(t, req.Header.Get("Cookie"))
			require.Equal(t, test.accountEnabled, OpenAICodexTicketAccountEnabled(account), "CPS 请求开关不改变后台票据资格")
			if test.global && test.accountEnabled {
				require.Len(t, OpenAICodexTicketStatuses(account, cfg, time.Now()), 1)
			}
		})
	}
}

func TestOpenAICPSTicketGateUsesRawModel(t *testing.T) {
	account := ticketTestAccount(41)
	account.Extra = map[string]any{OpenAICPSEnabledExtraKey: true}
	account.Credentials["model_mapping"] = map[string]any{"gpt-6-astra": "gpt-5.5"}
	svc := ticketTestService(t, config.OpenAICodexTicketConfig{}, nil)
	require.Equal(t, "gpt-6-astra", svc.openAICodexTicketOutboundModel(account, "gpt-6-astra", false))
	account.Extra[OpenAICPSEnabledExtraKey] = false
	require.Equal(t, "gpt-5.5", svc.openAICodexTicketOutboundModel(account, "gpt-6-astra", false))
}

func TestOpenAICPSTicketInjectionOnlyWhenEnabled(t *testing.T) {
	account := ticketTestAccount(41)
	account.Extra = map[string]any{OpenAICPSEnabledExtraKey: true, OpenAICPSTicketEnabledExtraKey: false}
	svc := ticketTestService(t, config.OpenAICodexTicketConfig{Enabled: true, Models: []string{"gpt-6-astra"}, TargetLength: 292, TTLSeconds: 3600, FailClosed: true}, nil)
	state := fakeCodexTicketState(292)
	svc.storeOpenAICodexTicket(context.Background(), account, &openAICodexTicket{AccountID: 41, Model: "gpt-6-astra", State: state, Length: 292, CapturedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)})
	for _, enabled := range []bool{false, true} {
		account.Extra[OpenAICPSTicketEnabledExtraKey] = enabled
		req, err := http.NewRequest(http.MethodPost, chatgptCodexURL, nil)
		require.NoError(t, err)
		require.NoError(t, svc.applyOpenAICodexTicketRequest(account, "gpt-6-astra", req))
		if enabled {
			require.Equal(t, state, req.Header.Get(openAICodexTurnStateHeader))
		} else {
			require.Empty(t, req.Header.Get(openAICodexTurnStateHeader))
			require.Nil(t, req.Context().Value(openAICodexTicketReceiptKey{}))
		}
	}
}
