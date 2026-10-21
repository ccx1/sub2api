package service

import (
	"context"
	"maps"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestOpenAICPSTurnAdmissionSkipsMissingTicketOnlyWhenDisabled(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		account := ticketTestAccount(41)
		account.Extra = map[string]any{OpenAICPSEnabledExtraKey: true, OpenAICPSTicketEnabledExtraKey: enabled}
		repo := &turnAdmissionRepo{account: account}
		svc := ticketTestService(t, config.OpenAICodexTicketConfig{Enabled: true, Models: []string{"gpt-6-astra"}, FailClosed: true}, nil)
		svc.accountRepo = repo
		_, err := svc.admitOpenAITurn(context.Background(), nil, account, "gpt-6-astra")
		if enabled {
			require.ErrorIs(t, err, ErrOpenAICodexTicketUnavailable)
		} else {
			require.NoError(t, err)
		}
		require.Equal(t, 1, repo.reads)
	}
}

func TestOpenAICPSTurnModeChangeRequiresRebind(t *testing.T) {
	for _, key := range accountImportCPSKeys {
		selected := ticketTestAccount(41)
		selected.Extra = map[string]any{OpenAICPSEnabledExtraKey: true, OpenAICPSTicketEnabledExtraKey: false}
		latest := *selected
		latest.Extra = maps.Clone(selected.Extra)
		latest.Extra[key] = !latest.Extra[key].(bool)
		svc := &OpenAIGatewayService{accountRepo: &turnAdmissionRepo{account: &latest}}
		_, err := svc.admitOpenAITurn(context.Background(), nil, selected, "gpt-5.5")
		var denied *OpenAITurnAdmissionError
		require.ErrorAs(t, err, &denied)
		require.Equal(t, "account_binding_changed", denied.Reason)
	}
}
