//go:build unit

package service

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const codexProtectedHTTPBody = `{"model":"gpt-5.1","stream":false,"instructions":"original guidance","input":[{"role":"system","content":"system guidance","fixture_extra":"keep"},{"type":"agent_message","author":"fixture-parent","recipient":"fixture-child","encrypted_content":"fixture-history","content":"readable finding"},{"type":"function_call","call_id":"call_fixture","name":"python","arguments":"{\"n\":9007199254740993}","status":"completed"},{"type":"function_call_output","call_id":"call_fixture","namespace":"output-metadata","output":"recorded result"}],"tools":[{"type":"function","name":"python","parameters":{"type":"object"}}]}`

type codexHistoryLoopback struct {
	HTTPUpstream
	client *http.Client
	target string
}

func (u *codexHistoryLoopback) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	local, err := http.NewRequestWithContext(req.Context(), req.Method, u.target+req.URL.Path, req.Body)
	if err != nil {
		return nil, err
	}
	local.Header = req.Header.Clone()
	return u.client.Do(local)
}

func (u *codexHistoryLoopback) DoWithTLS(req *http.Request, proxy string, accountID int64, concurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, proxy, accountID, concurrency)
}

func TestRanxiProtectedCodexHTTPForwardUsesFrozenNativeProjection(t *testing.T) {
	var calls atomic.Int32
	wires := make(chan []byte, 2)
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		wires <- raw
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_history\",\"status\":\"completed\",\"model\":\"gpt-5.1\",\"output\":[],\"usage\":{\"input_tokens\":3,\"output_tokens\":1}}}\n\n")
	}))
	defer peer.Close()
	client := &http.Client{Transport: &http.Transport{Proxy: nil}}
	defer client.CloseIdleConnections()
	cfg := &config.Config{RunMode: config.RunModeSimple}
	cfg.Gateway.DisableEncryptedAgentOwnerBinding = true
	svc := &OpenAIGatewayService{cfg: cfg, httpUpstream: &codexHistoryLoopback{target: peer.URL, client: client}, toolCorrector: NewCodexToolCorrector()}
	for _, id := range []int64{0, 1, 2} {
		c, _ := newTurnStateTestContext(t, 715, "fixture-history")
		c.Set("api_key", &APIKey{ID: 715, AllowLongContext: id > 0})
		SetOpenAIClientTransport(c, OpenAIClientTransportHTTP)
		body, err := svc.PrepareOpenAIAgentReplayBody([]byte(codexProtectedHTTPBody))
		require.NoError(t, err)
		original := append([]byte(nil), body...)
		ctx := svc.WithOpenAIAgentMessageRecovery(t.Context(), c, body, "fixture-history", "gpt-5.1")
		c.Request = c.Request.WithContext(ctx)
		accountID := id
		if accountID == 0 {
			accountID = 1
		}
		account := &Account{ID: accountID, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true,
			Credentials: map[string]any{"access_token": "fixture-token"}, Extra: map[string]any{"openai_oauth_responses_websockets_v2_enabled": false}}
		result, err := svc.Forward(ctx, c, account, body)
		if id == 0 {
			var contextErr *APIKeyLongContextError
			require.ErrorAs(t, err, &contextErr, "a restricted key still refuses unmeasurable opaque history")
			require.Equal(t, "context_unverifiable", contextErr.Code)
			require.EqualValues(t, 0, calls.Load(), "context rejection precedes all real network calls")
			continue
		}
		require.NoError(t, err)
		require.NotNil(t, result)
		require.Equal(t, original, body, "account attempts never mutate the client snapshot")
		wire := <-wires
		require.Equal(t, "developer", gjson.GetBytes(wire, "input.0.role").String())
		require.Equal(t, "keep", gjson.GetBytes(wire, "input.0.fixture_extra").String())
		require.Contains(t, gjson.GetBytes(wire, "instructions").String(), "system guidance")
		require.Equal(t, "fixture-history", gjson.GetBytes(wire, "input.1.encrypted_content").String())
		require.Equal(t, codexPythonToolAlias, gjson.GetBytes(wire, "input.2.name").String())
		require.Equal(t, `{"n":9007199254740993}`, gjson.GetBytes(wire, "input.2.arguments").String())
		require.False(t, gjson.GetBytes(wire, "input.3.namespace").Exists())
		require.Equal(t, "recorded result", gjson.GetBytes(wire, "input.3.output").String())
	}
	require.EqualValues(t, 2, calls.Load())
}

func TestRanxiProtectedCodexHistoryRejectsUnrelatedFinalMutations(t *testing.T) {
	for _, path := range []string{"input.1.encrypted_content", "input.2.arguments", "input.3.output", "instructions"} {
		t.Run(path, func(t *testing.T) {
			svc := &OpenAIGatewayService{cfg: &config.Config{}}
			raw := []byte(codexProtectedHTTPBody)
			r := &openAIAgentRecoveryRequest{keyID: 715, userID: 715, session: "fixture-history", model: "gpt-5.1",
				disableOwnerBinding: true, replaySource: raw, inputDigest: openAIAgentRecoveryInputDigest(raw), replayControlsDigest: openAI409ControlsDigest(raw), items: openAIAgentRecoveryItemDigests(raw)}
			ctx := context.WithValue(t.Context(), openAIAgentRecoveryContextKey{}, r)
			account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
			ctx, projected, err := svc.prepareOpenAIAgentOAuthReplayForTransport(ctx, account, raw, true)
			require.NoError(t, err)
			var decoded map[string]any
			require.NoError(t, decodeOpenAIJSONUseNumber(projected, &decoded))
			opts := codexOAuthTransformOptions{OmitPromotedSystemMessagesFromInput: true}
			openAIAgentRecoveryFromContext(ctx).configureCodexHistory(&opts, true)
			require.NoError(t, applyCodexOAuthTransformWithOptions(decoded, opts).Error)
			wire, err := marshalOpenAIUpstreamJSON(decoded)
			require.NoError(t, err)
			wire, err = sjson.SetBytes(wire, path, "unrelated mutation")
			require.NoError(t, err)
			req, err := http.NewRequest(http.MethodPost, "https://chatgpt.com/backend-api/codex/responses", bytes.NewReader(wire))
			require.NoError(t, err)
			_, err = svc.prepareOpenAIAgentRecoveryAttempt(ctx, account, req)
			var recoveryErr *OpenAIAgentRecoveryError
			require.ErrorAs(t, err, &recoveryErr)
			require.Equal(t, "wire_changed", recoveryErr.Reason)
			require.Equal(t, "input_integrity", recoveryErr.diagnostic.subreason)
		})
	}
}
