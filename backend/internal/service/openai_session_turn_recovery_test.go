//go:build unit

package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const sessionTurnFailure = `{"error":{"code":"session_turn_limit_exceeded","type":"invalid_request_error","message":"This conversation has reached 105 model turns. Run /compact to continue."}}`
const sessionTurnSuccess = `{"id":"resp_recovered","object":"response","status":"completed","model":"gpt-5.4","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"continued"}]}],"usage":{"input_tokens":7,"output_tokens":1}}`
const sessionTurnInput = `{"model":"gpt-5.4","stream":false,"input":[{"role":"user","content":"continue the task"}],"client_metadata":{"session_id":"client-session","thread_id":"client-thread"},"prompt_cache_key":"client-session"}`

type sessionTurnRecordedRequest struct {
	header http.Header
	body   []byte
}

type sessionTurnSettingsRepo struct{ modelQualitySettingsRepo }

func (r *sessionTurnSettingsRepo) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	values := make(map[string]string, len(keys))
	for _, key := range keys {
		values[key] = r.values[key]
	}
	return values, nil
}

type sessionTurnFixture struct {
	service    *OpenAIGatewayService
	account    *Account
	server     *httptest.Server
	mu         sync.Mutex
	requests   []sessionTurnRecordedRequest
	always     bool
	stream     bool
	failure    string
	dropRetry  bool
	stallRetry bool
	flushRetry bool
}

func newSessionTurnFixture(t *testing.T, passthrough bool) *sessionTurnFixture {
	t.Helper()
	f := &sessionTurnFixture{failure: sessionTurnFailure}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	target, err := url.Parse(f.server.URL)
	require.NoError(t, err)
	policy := DefaultCodexRequestStrategyPolicy()
	policy.Enabled, policy.Scope, policy.SessionTurnLimitRecoveryEnabled = true, CodexRequestStrategyScopeAll, true
	stored, err := json.Marshal(policy)
	require.NoError(t, err)
	f.service = &OpenAIGatewayService{cfg: &config.Config{}, rateLimitService: &RateLimitService{},
		settingService: &SettingService{settingRepo: &sessionTurnSettingsRepo{modelQualitySettingsRepo{values: map[string]string{SettingKeyCodexRequestStrategy: string(stored)}}}},
		httpUpstream:   &sseLifecycleLoopbackUpstream{client: f.server.Client(), target: target}}
	f.account = &Account{ID: 909, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Concurrency: 1,
		Extra: map[string]any{"openai_passthrough": passthrough}, Credentials: map[string]any{"base_url": "https://turn-limit.example/v1", "api_key": "fixture-turn-limit"}}
	return f
}

func (f *sessionTurnFixture) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.requests = append(f.requests, sessionTurnRecordedRequest{header: r.Header.Clone(), body: body})
	n := len(f.requests)
	f.mu.Unlock()
	if n == 2 && f.dropRetry {
		connection, _, _ := w.(http.Hijacker).Hijack()
		_ = connection.Close()
		return
	}
	if n == 2 && f.stallRetry {
		if f.flushRetry {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			w.(http.Flusher).Flush()
		}
		<-r.Context().Done()
		return
	}
	if n == 1 || f.always {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, f.failure)
		return
	}
	if f.stream {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"continued\"}\n\n")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.completed\",\"response\":"+sessionTurnSuccess+"}\n\n")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, sessionTurnSuccess)
}

func (f *sessionTurnFixture) forward(body string, keyID int64, overrides ...http.Header) (*httptest.ResponseRecorder, error) {
	writer := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(writer)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(body))
	c.Request.Header.Set("session-id", "client-session")
	c.Request.Header.Set("thread-id", "client-thread")
	c.Request.Header.Set("x-codex-turn-metadata", `{"session_id":"client-session","thread_id":"client-thread","request_kind":"turn"}`)
	for _, headers := range overrides {
		for key, values := range headers {
			c.Request.Header[key] = values
		}
	}
	c.Set("api_key", &APIKey{ID: keyID})
	_, err := f.service.Forward(c.Request.Context(), c, f.account, []byte(body))
	return writer, err
}

func TestSessionTurnLimitRecoveryActualHTTP(t *testing.T) {
	for _, passthrough := range []bool{false, true} {
		for _, stream := range []bool{false, true} {
			name := map[bool]string{false: "native", true: "passthrough"}[passthrough] + map[bool]string{false: "/json", true: "/sse"}[stream]
			t.Run(name, func(t *testing.T) {
				f := newSessionTurnFixture(t, passthrough)
				f.stream = stream
				body := strings.Replace(sessionTurnInput, `"stream":false`, `"stream":`+map[bool]string{false: "false", true: "true"}[stream], 1)
				writer, err := f.forward(body, 11)
				require.NoError(t, err)
				require.Equal(t, 200, writer.Code)
				require.Contains(t, writer.Body.String(), "continued")
				require.Len(t, f.requests, 2)
				first, retry := f.requests[0], f.requests[1]
				require.NotEmpty(t, retry.header.Get("session-id"))
				require.NotEqual(t, first.header.Get("session-id"), retry.header.Get("session-id"))
				require.NotEqual(t, first.header.Get("thread-id"), retry.header.Get("thread-id"))
				require.Equal(t, first.header.Get("Authorization"), retry.header.Get("Authorization"))
				require.JSONEq(t, gjson.GetBytes(first.body, "input").Raw, gjson.GetBytes(retry.body, "input").Raw)
				require.Equal(t, retry.header.Get("session-id"), gjson.GetBytes(retry.body, "client_metadata.session_id").String())
				require.Equal(t, retry.header.Get("thread-id"), gjson.GetBytes(retry.body, "client_metadata.thread_id").String())
				_, err = f.forward(body, 11)
				require.NoError(t, err)
				require.Len(t, f.requests, 3)
				require.Equal(t, retry.header.Get("session-id"), f.requests[2].header.Get("session-id"))
				require.False(t, f.service.isOpenAIAccountRuntimeBlocked(f.account))
			})
		}
	}
}

func TestSessionTurnLimitRecoveryDoesNotLoopOrBroadenErrors(t *testing.T) {
	t.Run("second rejection", func(t *testing.T) {
		f := newSessionTurnFixture(t, false)
		f.always = true
		_, err := f.forward(sessionTurnInput, 11)
		require.Error(t, err)
		require.Len(t, f.requests, 2)
	})
	for _, code := range []string{"invalid_request_error", "context_length_exceeded", "insufficient_quota"} {
		t.Run(code, func(t *testing.T) {
			f := newSessionTurnFixture(t, false)
			f.failure = strings.Replace(sessionTurnFailure, openAISessionTurnLimitCode, code, 1)
			_, err := f.forward(sessionTurnInput, 11)
			require.Error(t, err)
			require.Len(t, f.requests, 1)
		})
	}
}

func TestSessionTurnLimitRecoveryPolicyAndPrincipal(t *testing.T) {
	for _, name := range []string{"feature off", "policy off", "scope mismatch", "missing principal"} {
		t.Run(name, func(t *testing.T) {
			f := newSessionTurnFixture(t, false)
			p, err := f.service.settingService.GetCodexRequestStrategyPolicy(context.Background())
			require.NoError(t, err)
			keyID := int64(11)
			switch name {
			case "feature off":
				p.SessionTurnLimitRecoveryEnabled = false
			case "policy off":
				p.Enabled = false
			case "scope mismatch":
				p.Scope = CodexRequestStrategyScopePassthrough
			case "missing principal":
				keyID = 0
			}
			_, err = f.service.settingService.UpdateCodexRequestStrategyPolicy(context.Background(), p)
			require.NoError(t, err)
			_, err = f.forward(sessionTurnInput, keyID)
			require.Error(t, err)
			require.Len(t, f.requests, 1)
		})
	}
}

func TestSessionTurnLimitRecoveryRejectsStatefulInputs(t *testing.T) {
	for name, body := range map[string]string{
		"previous response": strings.Replace(sessionTurnInput, `"stream":false`, `"stream":false,"previous_response_id":"resp_old"`, 1),
		"conversation":      strings.Replace(sessionTurnInput, `"stream":false`, `"stream":false,"conversation":"conv_old"`, 1),
		"encrypted":         strings.Replace(sessionTurnInput, `"role":"user","content":"continue the task"`, `"type":"compaction","encrypted_content":"opaque"`, 1),
		"orphan tool":       strings.Replace(sessionTurnInput, `"role":"user","content":"continue the task"`, `"type":"function_call_output","call_id":"call_old","output":"done"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			f := newSessionTurnFixture(t, false)
			require.False(t, sessionTurnRecoveryPayloadPortable([]byte(body)))
			_, err := f.forward(body, 11)
			require.Error(t, err)
			if name == "orphan tool" {
				require.Len(t, f.requests, 1, "孤立工具结果只能按原流程尝试，不能轮换重试")
			} else {
				require.Len(t, f.requests, 0, "现有原生历史归属门禁必须在出站前继续拒绝未证明的状态")
			}
		})
	}
}

func TestSessionTurnLimitRecoveryKeepsCompletedTools(t *testing.T) {
	f := newSessionTurnFixture(t, false)
	body := strings.Replace(sessionTurnInput, `"input":[`, `"input":[{"type":"function_call","call_id":"call_done","name":"lookup","arguments":"{}"},{"type":"function_call_output","call_id":"call_done","output":"already done"},`, 1)
	_, err := f.forward(body, 11)
	require.NoError(t, err)
	require.Len(t, f.requests, 2)
	require.True(t, bytes.Equal([]byte(gjson.GetBytes(f.requests[0].body, "input").Raw), []byte(gjson.GetBytes(f.requests[1].body, "input").Raw)))
}

func TestSessionTurnLimitRecoveryTransportFailureDoesNotFailover(t *testing.T) {
	for _, passthrough := range []bool{false, true} {
		f := newSessionTurnFixture(t, passthrough)
		f.dropRetry = true
		writer, err := f.forward(sessionTurnInput, 11)
		require.Error(t, err)
		var failover *UpstreamFailoverError
		require.False(t, errors.As(err, &failover))
		require.Equal(t, http.StatusBadGateway, writer.Code)
		require.Contains(t, writer.Body.String(), "session_turn_recovery_failed")
		require.Len(t, f.requests, 2)
		_, err = f.forward(sessionTurnInput, 11)
		require.NoError(t, err)
		require.Len(t, f.requests, 3)
		require.Equal(t, f.requests[1].header.Get("session-id"), f.requests[2].header.Get("session-id"))
	}
}

func TestSessionTurnLimitRecoveryPoolDoesNotFailover(t *testing.T) {
	for _, passthrough := range []bool{false, true} {
		f := newSessionTurnFixture(t, passthrough)
		f.always = true
		f.account.Credentials["pool_mode"] = true
		f.account.Credentials["pool_mode_retry_status_codes"] = []any{float64(400)}
		require.True(t, f.account.IsPoolModeRetryableStatus(400))
		writer, err := f.forward(sessionTurnInput, 11)
		require.Error(t, err)
		var failover *UpstreamFailoverError
		require.False(t, errors.As(err, &failover))
		require.Len(t, f.requests, 2)
		require.Equal(t, openAISessionTurnLimitCode, gjson.Get(writer.Body.String(), "error.code").String())
	}
}
