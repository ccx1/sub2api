//go:build unit

package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestPassthroughStructuredErrorsActualHTTP(t *testing.T) {
	for _, tc := range []struct {
		name, code, message, wantCode string
		rule, compact, custom         bool
	}{
		{"encrypted", "invalid_encrypted_content", "Encrypted content gAAAAA_private could not be verified", "invalid_encrypted_content", false, false, false},
		{"legacy encrypted", "thinking_signature_invalid", "Encrypted content gAAAAA_private could not be decrypted", "thinking_signature_invalid", false, false, false},
		{"context", "context_length_exceeded", "Input exceeds the context window at https://UPSTREAM.TEST/private?key=query-secret", "context_length_exceeded", false, false, false},
		{"rule", "previous_response_not_found", "Previous response missing for fixture-secret-token", "previous_response_not_found", true, false, false},
		{"custom rule", "invalid_encrypted_content", "Encrypted content gAAAAA_private could not be verified", "", true, false, true},
		{"compact encrypted", "invalid_encrypted_content", "Encrypted content gAAAAA_private could not be verified", "invalid_encrypted_content", false, true, false},
		{"compact capacity", "server_is_overloaded", "Selected model is at capacity", openAICapacityShedRetryableClientCode, true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testPassthroughErrorHTTP(t, tc.code, tc.message, tc.wantCode, tc.rule, tc.compact, tc.custom)
		})
	}
}

func testPassthroughErrorHTTP(t *testing.T, code, message, wantCode string, rule, compact, custom bool) {
	t.Helper()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		require.Equal(t, "Bearer fixture-secret-token", r.Header.Get("Authorization"))
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		require.Equal(t, "gpt-5.4", gjson.GetBytes(body, "model").String())
		w.Header().Set("Set-Cookie", "hidden=fixture")
		w.Header().Set("X-Admin-Debug", "private")
		w.Header().Set("Retry-After", "7")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = fmt.Fprintf(w, `{"error":{"type":"invalid_request_error","code":%q,"param":"input","message":%q,"internal":"never-expose"},"debug":"never-expose"}`, code, message)
	}))
	defer server.Close()
	target, err := url.Parse(server.URL)
	require.NoError(t, err)
	svc := &OpenAIGatewayService{
		cfg:          &config.Config{},
		httpUpstream: &sseLifecycleLoopbackUpstream{client: server.Client(), target: target},
	}
	account := &Account{ID: 903, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive,
		Schedulable: true, Concurrency: 1, Extra: map[string]any{"openai_passthrough": true},
		Credentials: map[string]any{"base_url": "https://upstream.test/private", "api_key": "fixture-secret-token"}}
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	path := "/v1/responses"
	if compact {
		path += "/compact"
	}
	body := []byte(`{"model":"gpt-5.4","input":"fixture"}`)
	c.Request = httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	if rule {
		rules := &ErrorPassthroughService{}
		r := &model.ErrorPassthroughRule{ID: 1, Enabled: true, ErrorCodes: []int{400}, Platforms: []string{PlatformOpenAI}, MatchMode: model.MatchModeAny, PassthroughCode: true, PassthroughBody: !custom, SkipMonitoring: true}
		if custom {
			value := "Contact fixture support"
			r.CustomMessage = &value
		}
		rules.setLocalCache([]*model.ErrorPassthroughRule{r})
		BindErrorPassthroughService(c, rules)
	}
	if compact {
		MarkOpenAICompactClientStream(c)
		stop := StartOpenAICompactSSEKeepalive(c, keepaliveTestInterval)
		defer stop()
		waitForKeepaliveBeats()
	}
	_, err = svc.Forward(context.Background(), c, account, body)
	require.Error(t, err)
	var failover *UpstreamFailoverError
	require.False(t, errors.As(err, &failover), "a deterministic rejection must not request replay")
	require.EqualValues(t, 1, calls.Load(), "the real HTTP caller must not retry the rejected body")
	require.Equal(t, StatusActive, account.Status)
	require.True(t, account.Schedulable)
	payload := recorder.Body.String()
	errorPath := "error"
	if compact {
		require.Equal(t, http.StatusOK, recorder.Code)
		events := parseCompactBridgeSSE(t, stripKeepaliveComments(payload))
		require.Len(t, events, 1)
		require.Equal(t, "response.failed", events[0][0])
		payload, errorPath = events[0][1], "response.error"
		require.Greater(t, gjson.Get(payload, "response.created_at").Int(), int64(0))
	} else {
		require.Equal(t, http.StatusBadRequest, recorder.Code)
		require.Equal(t, "7", recorder.Header().Get("Retry-After"))
	}
	require.Equal(t, wantCode, gjson.Get(payload, errorPath+".code").String())
	if custom {
		require.Equal(t, "Contact fixture support", gjson.Get(payload, errorPath+".message").String())
	} else {
		require.Equal(t, "input", gjson.Get(payload, errorPath+".param").String())
	}
	for _, secret := range []string{"gAAAAA_private", "fixture-secret-token", "query-secret", "upstream.test", "never-expose"} {
		require.NotContains(t, strings.ToLower(payload), strings.ToLower(secret))
	}
	require.Empty(t, recorder.Header().Get("Set-Cookie"))
	require.Empty(t, recorder.Header().Get("X-Admin-Debug"))
	if rule {
		require.Equal(t, true, c.GetBool(OpsSkipPassthroughKey))
	}
}

func TestPassthroughConfiguredURLSecretsActualHTTP(t *testing.T) {
	const baseURL = "https://relay-user:relay-password@relay.example/private-token/v1?key=route-secret"
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = fmt.Fprintf(w, `{"error":{"type":"invalid_request_error","code":"context_length_exceeded","param":%q,"message":%q}}`,
			baseURL, "Input exceeds the context window at "+baseURL+" password=relay-password key=route-secret path=/private-token/v1")
	}))
	defer server.Close()
	target, err := url.Parse(server.URL)
	require.NoError(t, err)
	svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: &sseLifecycleLoopbackUpstream{client: server.Client(), target: target}}
	account := &Account{ID: 904, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive,
		Schedulable: true, Concurrency: 1, Extra: map[string]any{"openai_passthrough": true},
		Credentials: map[string]any{"base_url": baseURL, "api_key": "fixture-secret-token"}}
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	_, err = svc.Forward(t.Context(), c, account, []byte(`{"model":"gpt-5.4","input":"fixture"}`))
	require.Error(t, err)
	require.Equal(t, http.StatusBadRequest, recorder.Code)
	require.EqualValues(t, 1, calls.Load())
	payload := recorder.Body.String()
	require.Equal(t, "context_length_exceeded", gjson.Get(payload, "error.code").String())
	require.Contains(t, gjson.Get(payload, "error.message").String(), "exceeds the context window")
	for _, secret := range []string{"relay-user", "relay-password", "relay.example", "private-token", "route-secret"} {
		require.NotContains(t, payload, secret)
	}
}

func TestPassthroughOrdinaryURLQueryKeepsMachineCodes(t *testing.T) {
	account := &Account{Credentials: map[string]any{"base_url": "https://relay.example/v1?version=1&mode=invalid"}}
	for input, want := range map[string]string{
		`{"error":{"code":1234}}`:                        "1234",
		`{"error":{"code":"invalid_encrypted_content"}}`: "invalid_encrypted_content",
	} {
		require.Equal(t, want, openAIPassthroughClientErrorCode(account, []byte(input)))
	}
	require.Equal(t, "invalid_request_error", openAIPassthroughClientErrorField(account, gjson.Parse(`"invalid_request_error"`)))
}

func TestPassthroughEncodedURLUserinfoDoesNotLeak(t *testing.T) {
	account := &Account{Credentials: map[string]any{"base_url": "https://relay-user:relay-p%40ss@relay.example/private-token?key=route-secret"}}
	for _, text := range []string{
		"context window https://relay-user:relay-p%40ss@relay.example/private-token",
		"context window relay-user:relay-p%40ss",
	} {
		got := sanitizeOpenAIPassthroughClientErrorText(account, text)
		for _, secret := range []string{"relay-user", "relay-p%40ss", "relay-p@ss", "relay.example", "private-token"} {
			require.NotContains(t, got, secret)
		}
	}
}
