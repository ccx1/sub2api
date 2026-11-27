package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestProtocolFingerprintUTF16Vectors(t *testing.T) {
	for _, tc := range []struct{ text, want string }{
		{"abcdefghijklmnopqrstuvwxyz", "2e9"},
		{"你好世界，这是中文协议指纹测试，检查字符位置", "10f"},
		{"a😀bc🧪defghijklmnopqrstuvwxyz", "d02"},
	} {
		body, err := json.Marshal(map[string]any{"messages": []any{
			map[string]any{"role": "user", "isMeta": true, "content": "ignored"},
			map[string]any{"role": "user", "is_meta": true, "content": "ignored too"},
			map[string]any{"role": "user", "content": tc.text},
		}})
		if err != nil {
			t.Fatal(err)
		}
		if got := computeClaudeCodeFingerprint(body, "2.1.283"); got != tc.want {
			t.Errorf("%q: got %s, want %s", tc.text, got, tc.want)
		}
	}
}

func TestProtocolMetadataWireEncoding(t *testing.T) {
	raw, err := marshalCodexTurnMetadata(map[string]any{
		"thread_id": "thread", "installation_id": "device", "session_id": "session",
		"z-extra": json.Number("9007199254740993"), "a-extra": "<&你好😀>",
		"workspaces": map[string]any{"repo": map[string]any{
			"has_changes": true, "latest_git_commit_hash": "sha", "associated_remote_urls": map[string]any{"origin": "a&b"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"installation_id":"device","session_id":"session","thread_id":"thread","workspaces":{"repo":{"associated_remote_urls":{"origin":"a&b"},"latest_git_commit_hash":"sha","has_changes":true}},"a-extra":"<&\u4f60\u597d\ud83d\ude00>","z-extra":9007199254740993}`
	if string(raw) != want {
		t.Fatalf("got %s\nwant %s", raw, want)
	}
	if _, err := marshalCodexTurnMetadata(map[string]any{"bad": func() {}}); err == nil {
		t.Fatal("unsupported value must fail")
	}
}

func TestProtocolHeadersHTTPAndWebSocket(t *testing.T) {
	previous := codexIdentityEnforcement.Load()
	t.Cleanup(func() { codexIdentityEnforcement.Store(previous) })
	for _, enabled := range []bool{false, true} {
		codexIdentityEnforcement.Store(enabled)
		for _, websocket := range []bool{false, true} {
			h := http.Header{"session_id": {"legacy"}, "Session_ID": {"duplicate"}}
			for _, key := range []string{"OpenAI-Beta", "conversation_id", "x-codex-installation-id", "accept-language", "Authorization", "x-codex-turn-state"} {
				h.Set(key, "keep")
			}
			h.Set("session-id", "session")
			projectCodexOutboundHeaders(h, websocket)
			for key := range h {
				if enabled && strings.EqualFold(key, "session_id") {
					t.Fatal("legacy alias leaked")
				}
			}
			if got := h.Get("OpenAI-Beta") != ""; got != (!enabled || websocket) {
				t.Fatal("incorrect transport beta projection")
			}
			if h.Get("Authorization") != "keep" || h.Get("x-codex-turn-state") != "keep" {
				t.Fatal("auth or continuation changed")
			}
		}
	}
}

func TestCodexProjectedBuildersKeepTransportSpecificBeta(t *testing.T) {
	useCodexWireProjectionForTest(t, true)
	for _, transport := range []string{"http", "passthrough", "websocket"} {
		t.Run(transport, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
			c.Request.Header.Set("OpenAI-Beta", "responses=experimental, future_feature=v1")
			c.Request.Header.Set("session_id", "continuation-session")
			c.Request.Header.Set(openAICodexTurnStateHeader, "continuation-state")
			account := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: map[string]any{"chatgpt_account_id": "test-account"}}
			svc := &OpenAIGatewayService{}
			body := []byte(`{"model":"gpt-5.4","input":"hello"}`)
			var h http.Header
			if transport == "websocket" {
				var err error
				h, _, err = svc.buildOpenAIWSHeaders(t.Context(), c, account, "test-token", OpenAIWSProtocolDecision{Transport: OpenAIUpstreamTransportResponsesWebsocketV2}, true, "continuation-state", "", "continuation-session", "", "")
				require.NoError(t, err)
			} else {
				var req *http.Request
				var err error
				if transport == "http" {
					req, err = svc.buildUpstreamRequest(t.Context(), c, account, body, "test-token", false, "continuation-session", true)
				} else {
					req, err = svc.buildUpstreamRequestOpenAIPassthrough(t.Context(), c, account, body, "test-token")
				}
				require.NoError(t, err)
				h = req.Header
			}
			require.NotEmpty(t, getHeaderRaw(h, "session-id"))
			require.NotEmpty(t, getHeaderRaw(h, "thread-id"))
			require.Equal(t, "continuation-state", getHeaderRaw(h, openAICodexTurnStateHeader))
			require.Equal(t, "Bearer test-token", getHeaderRaw(h, "Authorization"))
			require.Empty(t, getHeaderRaw(h, "session_id"))
			require.Empty(t, getHeaderRaw(h, "conversation_id"))
			if transport == "websocket" {
				require.Equal(t, openAIWSBetaV2Value, getHeaderRaw(h, "OpenAI-Beta"))
			} else {
				require.Empty(t, getHeaderRaw(h, "OpenAI-Beta"))
			}
		})
	}
}
