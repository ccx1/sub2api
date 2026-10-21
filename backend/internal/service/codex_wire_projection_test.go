package service

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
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
