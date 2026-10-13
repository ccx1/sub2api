package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVM2APIInferenceHeadersAndPath(t *testing.T) {
	for _, basePath := range []string{"", "/v1", "/gateway", "/gateway/v1/"} {
		t.Run(basePath, func(t *testing.T) {
			request, err := vm2apiInferenceRequest(context.Background(), &VM2APIResolvedAccount{BaseURL: "http://127.0.0.1:8080" + basePath, APIKey: "vm-scoped", VMID: "vm-7"}, "/v1/messages", []byte(`{}`), http.Header{
				"Authorization": []string{"Bearer client-key"}, "X-Api-Key": []string{"client-key"}, "Cookie": []string{"oauth-cookie"},
				"X-Codex-Ticket": []string{"stale-ticket"}, "Anthropic-Beta": []string{"prompt-caching-2024-07-31"},
			})
			require.NoError(t, err)
			require.Equal(t, "Bearer vm-scoped", request.Header.Get("Authorization"))
			for _, key := range []string{"X-Api-Key", "Cookie", "X-Codex-Ticket"} {
				require.Empty(t, request.Header.Get(key))
			}
			require.Equal(t, "2023-06-01", request.Header.Get("Anthropic-Version"))
			if basePath == "" || basePath == "/v1" {
				require.Equal(t, "/v1/messages", request.URL.Path)
			} else {
				require.Equal(t, "/gateway/v1/messages", request.URL.Path)
			}
		})
	}
}

func TestVM2APIInferenceRejectsRedirectAndMissingBinding(t *testing.T) {
	var redirected atomic.Int32
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { redirected.Add(1) }))
	defer destination.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
	}))
	defer origin.Close()
	service := &VM2APIService{resolveAccountOverride: func(context.Context, *Account) (*VM2APIResolvedAccount, error) {
		return &VM2APIResolvedAccount{BaseURL: origin.URL, APIKey: "scoped", VMID: "vm-1"}, nil
	}}
	resp, err := service.forwardInference(context.Background(), nil, "/v1/responses", []byte(`{}`), nil)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusTemporaryRedirect, resp.StatusCode)
	require.Zero(t, redirected.Load())
	for _, resolved := range []*VM2APIResolvedAccount{nil, {BaseURL: origin.URL, VMID: "vm-1"}, {BaseURL: origin.URL, APIKey: "key"}, {BaseURL: "http://user:password@127.0.0.1", APIKey: "key", VMID: "vm-1"}} {
		_, err := vm2apiInferenceRequest(context.Background(), resolved, "/v1/responses", nil, nil)
		require.Error(t, err)
	}
}

func TestVM2APIDirectOAuthAndTicketGuards(t *testing.T) {
	account := vm2apiForwardTestAccount(PlatformOpenAI)
	_, err := (&OpenAITokenProvider{}).GetAccessToken(context.Background(), account)
	require.ErrorIs(t, err, ErrVM2APIDirectExecution)
	_, err = (&OpenAIOAuthService{}).RefreshAccountToken(context.Background(), account)
	require.ErrorIs(t, err, ErrVM2APIDirectExecution)
	require.False(t, (&OpenAITokenRefresher{}).CanRefresh(account))
	require.False(t, openAICodexTicketHarvestEnabled(account))
	_, err = (&OpenAIGatewayService{}).buildOpenAICodexTicketProbeRequest(context.Background(), openAICodexTicketProbeInput{Account: account})
	require.ErrorIs(t, err, ErrVM2APIDirectExecution)
	_, err = (&OpenAIGatewayService{}).buildUpstreamRequest(context.Background(), nil, account, nil, "", false, "", false)
	require.ErrorIs(t, err, ErrVM2APIDirectExecution)
	account.Platform = PlatformAnthropic
	_, err = (&ClaudeTokenProvider{}).GetAccessToken(context.Background(), account)
	require.ErrorIs(t, err, ErrVM2APIDirectExecution)
	_, err = (&OAuthService{}).RefreshAccountToken(context.Background(), account)
	require.ErrorIs(t, err, ErrVM2APIDirectExecution)
	require.False(t, (&ClaudeTokenRefresher{}).CanRefresh(account))
	_, _, err = (&GatewayService{}).buildUpstreamRequest(context.Background(), nil, account, nil, "", "", "", false, false)
	require.ErrorIs(t, err, ErrVM2APIDirectExecution)
}
