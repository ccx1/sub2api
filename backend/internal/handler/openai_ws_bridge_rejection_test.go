//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/service"
	ws "github.com/coder/websocket"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
	"time"
)

type ranxiWSBridgeHTTP struct {
	service.HTTPUpstream
	mu             sync.Mutex
	accounts       []int64
	bodies         [][]byte
	url            string
	client         *http.Client
	secondReached  chan struct{}
	secondCanceled chan struct{}
	releaseSecond  chan struct{}
	releaseOnce    sync.Once
}

func newRanxiWSBridgeHTTP(t *testing.T, control string) *ranxiWSBridgeHTTP {
	t.Helper()
	u := &ranxiWSBridgeHTTP{client: &http.Client{Transport: &http.Transport{Proxy: nil}},
		secondReached: make(chan struct{}), secondCanceled: make(chan struct{}), releaseSecond: make(chan struct{})}
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/backend-api/codex/responses" && r.URL.Path != "/v1/responses" {
			w.WriteHeader(http.StatusNotImplemented)
			return
		}
		_, _ = io.Copy(io.Discard, r.Body)
		n := r.Header.Get("X-Fixture-Request-Ordinal")
		w.Header().Set("Content-Type", "text/event-stream")
		if n == "2" {
			if control == "cancel" {
				close(u.secondReached)
				select {
				case <-r.Context().Done():
					close(u.secondCanceled)
				case <-u.releaseSecond:
				case <-time.After(5 * time.Second):
				}
				return
			}
			if control == "after_output" {
				_, _ = io.WriteString(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"partial\"}\n\n"+
					"data: {\"type\":\"error\",\"status_code\":401,\"error\":{\"code\":\"invalid_api_key\",\"type\":\"authentication_error\"}}\n\n")
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(401)
			if control == "relay" {
				_, _ = io.WriteString(w, `{"error":{"type":"authentication_error"}}`)
			} else {
				_, _ = io.WriteString(w, `{"error":{"code":"invalid_api_key","type":"authentication_error"}}`)
			}
			return
		}
		id := "resp_first1077"
		output := `[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"first-ok"}]},{"type":"function_call","call_id":"call1077","name":"lookup","arguments":"{}","status":"completed"}]`
		if n != "1" {
			id, output = "resp_second1077", `[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"second-ok"}]}]`
		}
		_, _ = fmt.Fprintf(w, "data: {\"type\":\"response.completed\",\"response\":{\"id\":%q,\"status\":\"completed\",\"output\":%s,\"usage\":{\"input_tokens\":7,\"output_tokens\":2}}}\n\n", id, output)
	}))
	t.Cleanup(peer.Close)
	t.Cleanup(func() { u.releaseOnce.Do(func() { close(u.releaseSecond) }) })
	t.Cleanup(u.client.CloseIdleConnections)
	u.url = peer.URL
	return u
}

func (u *ranxiWSBridgeHTTP) Do(r *http.Request, _ string, accountID int64, _ int) (*http.Response, error) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	u.mu.Lock()
	u.accounts = append(u.accounts, accountID)
	u.bodies = append(u.bodies, append([]byte(nil), raw...))
	ordinal := len(u.accounts)
	u.mu.Unlock()
	local, err := http.NewRequestWithContext(r.Context(), r.Method, u.url+r.URL.Path, strings.NewReader(string(raw)))
	if err != nil {
		return nil, err
	}
	local.Header = r.Header.Clone()
	local.Header.Set("X-Fixture-Request-Ordinal", fmt.Sprint(ordinal))
	return u.client.Do(local)
}

func (u *ranxiWSBridgeHTTP) DoWithTLS(r *http.Request, p string, a int64, c int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(r, p, a, c)
}

func TestRanxiWSHandlerBridgeLater401(t *testing.T) {
	for _, automatic := range []bool{false, true} {
		for _, control := range []string{"success", "declarations", "bound_tool", "bound_reference", "orphan_tool", "after_output", "cancel", "relay"} {
			t.Run(fmt.Sprintf("automatic=%v/%s", automatic, control), func(t *testing.T) {
				up := newRanxiWSBridgeHTTP(t, control)
				repo := &ranxiHandshakeRepo{}
				headers := http.Header{"Session-Id": {"fixture-bridge1077"}}
				h := newOpenAIWSPassthroughHandlerHarnessWithKey(t, "http://fixture.invalid", headers,
					map[string]string{service.SettingKeyCyberSessionBlockEnabled: "false", service.SettingKeyOpenAI400OmitEncryptedHistoryEnabled: "false", service.SettingKeyOpenAI409OmitEncryptedHistoryEnabled: "false"}, nil,
					func(k *service.APIKey) { k.AllowLongContext = true },
					func(a *service.Account, cfg *config.Config, transport *service.HTTPUpstream, ar *service.AccountRepository) {
						a.ID = 1
						a.Priority = 0
						a.Type = service.AccountTypeOAuth
						a.Credentials = map[string]any{"access_token": "fixture-A"}
						a.Extra = map[string]any{"openai_oauth_responses_websockets_v2_enabled": true, "openai_oauth_responses_websockets_v2_mode": service.OpenAIWSIngressModeHTTPBridge}
						if automatic {
							a.Extra["openai_oauth_responses_websockets_v2_mode"] = service.OpenAIWSIngressModeCtxPool
						}
						cfg.Gateway.OpenAIWS.OAuthEnabled = true
						cfg.Gateway.DisableEncryptedAgentOwnerBinding = true
						cfg.Gateway.OpenAIWS.HTTPBridgeEnabled = true
						cfg.Gateway.OpenAIWS.HTTPBridgeThresholdBytes = 1024
						cfg.Gateway.OpenAIWS.ClientReadLimitBytes = 64 << 20
						cfg.Gateway.OpenAIWS.ReadTimeoutSeconds = 30
						cfg.Gateway.OpenAIWS.WriteTimeoutSeconds = 30
						cfg.Gateway.MaxAccountSwitches = 1
						b := *a
						b.ID = 2
						b.Priority = 1
						b.Credentials = map[string]any{"access_token": "fixture-B"}
						repo.accounts = []service.Account{*a, b}
						*ar = repo
						*transport = up
					})
				ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
				defer cancel()
				text := "first"
				if automatic {
					text = strings.Repeat("x", 2048)
				}
				first, _ := json.Marshal(map[string]any{"type": "response.create", "model": "gpt-5.4", "input": []any{map[string]any{"role": "user", "content": text}}, "tools": []any{map[string]any{"type": "function", "name": "lookup", "parameters": map[string]any{"type": "object", "properties": map[string]any{}}}}})
				if control == "bound_tool" {
					var value map[string]any
					require.NoError(t, json.Unmarshal(first, &value))
					value["tools"] = []any{map[string]any{"type": "file_search", "vector_store_ids": []string{"vs_A"}}}
					first, _ = json.Marshal(value)
				}
				require.NoError(t, h.clientConn.Write(ctx, ws.MessageText, first))
				readCompleted := func(id string) {
					for i := 0; i < 10; i++ {
						_, raw, err := h.clientConn.Read(ctx)
						require.NoError(t, err, "ISSUE1077_BRIDGE_LATER_401")
						require.NotEqual(t, "error", gjson.GetBytes(raw, "type").String(), string(raw))
						if gjson.GetBytes(raw, "type").String() == "response.completed" {
							require.Equal(t, id, gjson.GetBytes(raw, "response.id").String())
							return
						}
					}
					t.Fatal("missing completion")
				}
				readCompleted("resp_first1077")
				// 本地禁止把账号绑定的 pointer 静默投影成可跨账号历史。
				// 使用客户端完整回传的同一工具配对验证安全换号；资源引用另测拒绝。
				secondBody, err := json.Marshal(map[string]any{
					"type": "response.create", "model": "gpt-5.4", "store": false,
					"input": []any{
						map[string]any{"role": "user", "content": text},
						map[string]any{"type": "message", "role": "assistant", "content": []any{map[string]any{"type": "output_text", "text": "first-ok"}}},
						map[string]any{"type": "function_call", "call_id": "call1077", "name": "lookup", "arguments": "{}", "status": "completed"},
						map[string]any{"type": "function_call_output", "call_id": "call1077", "output": "second"},
					},
				})
				require.NoError(t, err)
				second := string(secondBody)
				if control == "declarations" {
					withDeclarations, declarationErr := sjson.SetRawBytes(secondBody, "input.-1", []byte(`{"type":"additional_tools","role":"developer","tools":[{"type":"function","name":"declared_tool","parameters":{"type":"object","properties":{"n":{"enum":[9007199254740993]}}}}]}`))
					require.NoError(t, declarationErr)
					second = string(withDeclarations)
				}
				if control == "orphan_tool" {
					var broken map[string]any
					require.NoError(t, json.Unmarshal([]byte(second), &broken))
					broken["input"].([]any)[3].(map[string]any)["call_id"] = "missing_call"
					raw, marshalErr := json.Marshal(broken)
					require.NoError(t, marshalErr)
					second = string(raw)
					require.Equal(t, "call1077", gjson.Get(second, "input.2.call_id").String())
					require.Equal(t, "missing_call", gjson.Get(second, "input.3.call_id").String())
				}
				if control == "bound_reference" {
					second = `{"type":"response.create","model":"gpt-5.4","previous_response_id":"resp_first1077","input":[{"type":"item_reference","id":"private_A"},{"role":"user","content":"second"}]}`
				}
				if control == "cancel" {
					require.NoError(t, h.clientConn.Write(ctx, ws.MessageText, []byte(second)))
					select {
					case <-up.secondReached:
					case <-time.After(4 * time.Second):
						up.mu.Lock()
						t.Logf("upstream accounts before cancellation: %v", up.accounts)
						up.mu.Unlock()
						t.Fatal("second HTTP request not reached")
					}
					_ = h.clientConn.CloseNow()
					select {
					case <-up.secondCanceled:
					case <-time.After(4 * time.Second):
						t.Fatal("disconnected client did not cancel upstream within the usage-drain window")
					}
				} else {
					require.NoError(t, h.clientConn.Write(ctx, ws.MessageText, []byte(second)))
					if control == "success" || control == "declarations" {
						readCompleted("resp_second1077")
					} else {
						failed := false
						for i := 0; i < 10; i++ {
							_, raw, err := h.clientConn.Read(ctx)
							if err != nil {
								failed = true
								break
							}
							kind := gjson.GetBytes(raw, "type").String()
							if control == "orphan_tool" && kind == "response.completed" {
								up.mu.Lock()
								for i, body := range up.bodies {
									t.Logf("request %d original orphan output: calls=%s outputs=%s", i+1,
										gjson.GetBytes(body, `input.#(type=="function_call")#.call_id`).Raw,
										gjson.GetBytes(body, `input.#(type=="function_call_output")#.call_id`).Raw)
								}
								up.mu.Unlock()
							}
							require.NotEqual(t, "response.completed", kind, "unsafe second turn must never complete on B")
							if kind == "error" || kind == "response.failed" {
								failed = true
								break
							}
						}
						require.True(t, failed, "unsafe continuation must be explicitly refused")
					}
				}
				issue600Finish(t, h, headers)
				up.mu.Lock()
				defer up.mu.Unlock()
				if control != "success" && control != "declarations" {
					require.NotContains(t, up.accounts, int64(2), "bound/tool/output/canceled/relay request cannot reach B")
					require.LessOrEqual(t, len(up.accounts), 2)
					return
				}
				require.Equal(t, []int64{1, 1, 2}, up.accounts, "only current turn may execute on B once")
				require.False(t, gjson.GetBytes(up.bodies[2], "previous_response_id").Exists())
				require.JSONEq(t, gjson.GetBytes(first, "tools").Raw, gjson.GetBytes(up.bodies[2], "tools").Raw, "B must receive the original client function declarations")
				input := gjson.GetBytes(up.bodies[2], "input").Array()
				if control == "declarations" {
					require.Len(t, input, 5)
					require.Equal(t, "declared_tool", input[4].Get("tools.0.name").String())
					require.Equal(t, "9007199254740993", input[4].Get("tools.0.parameters.properties.n.enum.0").Raw)
				} else {
					require.Len(t, input, 4)
				}
				require.Equal(t, text, input[0].Get("content").String())
				require.Equal(t, "assistant", input[1].Get("role").String())
				require.Equal(t, "function_call", input[2].Get("type").String())
				require.Equal(t, "function_call_output", input[3].Get("type").String())
				require.Equal(t, "call1077", input[2].Get("call_id").String())
				require.Equal(t, "call1077", input[3].Get("call_id").String())
			})
		}
	}
}
