package service

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type retiredModeForwardCase struct {
	name, path, body string
	forward          func(*OpenAIGatewayService, *gin.Context, *Account, []byte) (*OpenAIForwardResult, error)
}

func retiredModeForwardCases() []retiredModeForwardCase {
	return []retiredModeForwardCase{
		{
			name: "responses", path: "/v1/responses",
			body: `{"model":"local-alias","stream":false,"input":[{"role":"user","content":"hello"}]}`,
			forward: func(s *OpenAIGatewayService, c *gin.Context, a *Account, body []byte) (*OpenAIForwardResult, error) {
				return s.Forward(c.Request.Context(), c, a, body)
			},
		},
		{
			name: "chat", path: "/v1/chat/completions",
			body: `{"model":"local-alias","stream":false,"messages":[{"role":"user","content":"hello"}]}`,
			forward: func(s *OpenAIGatewayService, c *gin.Context, a *Account, body []byte) (*OpenAIForwardResult, error) {
				return s.ForwardAsChatCompletions(c.Request.Context(), c, a, body, "", "")
			},
		},
		{
			name: "messages", path: "/v1/messages",
			body: `{"model":"local-alias","max_tokens":16,"stream":false,"messages":[{"role":"user","content":"hello"}]}`,
			forward: func(s *OpenAIGatewayService, c *gin.Context, a *Account, body []byte) (*OpenAIForwardResult, error) {
				return s.ForwardAsAnthropic(c.Request.Context(), c, a, body, "", "")
			},
		},
	}
}

func retiredModeForwardAccount() *Account {
	proxyID := int64(81)
	return &Account{
		ID: 781, Platform: PlatformOpenAI, Type: AccountTypeOAuth,
		Status: StatusActive, Schedulable: true, Concurrency: 1, ProxyID: &proxyID,
		Proxy: &Proxy{ID: proxyID, Protocol: "http", Host: "proxy.invalid", Port: 9081},
		Credentials: map[string]any{
			"access_token": "oauth-retired-token", "chatgpt_account_id": "retired-workspace",
			"model_mapping": map[string]any{"local-alias": "gpt-5.5"},
		},
		Extra: map[string]any{
			"openai_cps_enabled": true, "openai_cps_ticket_enabled": false,
			"openai_cps_cookie_state": map[string]any{"cookies": []any{"retired-cookie-secret"}},
		},
	}
}

func TestRetiredModeOAuthForwardsThroughOrdinaryProtocols(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, test := range retiredModeForwardCases() {
		for _, status := range []int{http.StatusOK, http.StatusBadRequest} {
			t.Run(test.name+"/"+http.StatusText(status), func(t *testing.T) {
				testRetiredModeOAuthForward(t, test, status)
			})
		}
	}
}

func testRetiredModeOAuthForward(t *testing.T, test retiredModeForwardCase, status int) {
	t.Helper()
	response := openAICompatSSECompletedResponse("resp_retired", "gpt-5.5")
	if status != http.StatusOK {
		response = &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(`{"error":{"type":"invalid_request_error","message":"retired upstream rejection"}}`))}
	}
	upstream := &httpUpstreamRecorder{resp: response}
	service := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream}
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, test.path, bytes.NewBufferString(test.body))
	c.Request.Header.Set("Content-Type", "application/json")
	result, err := test.forward(service, c, retiredModeForwardAccount(), []byte(test.body))
	require.Len(t, upstream.requests, 1)
	require.Equal(t, chatgptCodexURL, upstream.lastReq.URL.String())
	require.Equal(t, "http://proxy.invalid:9081", upstream.lastProxyURL)
	require.Equal(t, "Bearer oauth-retired-token", upstream.lastReq.Header.Get("Authorization"))
	require.Equal(t, "retired-workspace", upstream.lastReq.Header.Get("Chatgpt-Account-Id"))
	require.Empty(t, upstream.lastReq.Header.Get("Cookie"))
	require.Empty(t, upstream.lastReq.Header.Get("Content-Encoding"))
	require.Equal(t, "gpt-5.5", gjson.GetBytes(upstream.lastBody, "model").String())
	require.NotContains(t, string(upstream.lastBody), "retired-cookie-secret")
	if status != http.StatusOK {
		require.Error(t, err)
		require.Nil(t, result)
		return
	}
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Equal(t, 5, result.Usage.InputTokens)
	require.Equal(t, 2, result.Usage.OutputTokens)
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Contains(t, recorder.Body.String(), "ok")
}

func TestRetiredModeDoesNotChangeWebsocketTransportCompatibility(t *testing.T) {
	account := retiredModeForwardAccount()
	request := openAIWSAcquireRequest{Account: account, ProxyURL: account.Proxy.URL(), Headers: http.Header{"Authorization": {"Bearer oauth-retired-token"}}}
	retired := normalizeOpenAIWSTransportCompatibility(request)
	account.Extra = nil
	require.Equal(t, normalizeOpenAIWSTransportCompatibility(request), retired)
	require.NoError(t, (&OpenAIGatewayService{}).checkOpenAIWSBinding(account, "gpt-5.5", (&OpenAIGatewayService{}).bindOpenAIWSHandshake(account, "gpt-5.5", nil)))
}
