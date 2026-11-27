//go:build unit

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestSmartProtocolRealNetwork(t *testing.T) {
	for _, mode := range []string{"http", "ws", "unknown", "http_error"} {
		t.Run(mode, func(t *testing.T) { testSmartProtocolRealNetwork(t, mode) })
	}
}

func testSmartProtocolRealNetwork(t *testing.T, mode string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var httpCalls, wsCalls atomic.Int32
	var mu sync.Mutex
	var bodies [][]byte
	response := func(body []byte) []byte {
		mu.Lock()
		bodies = append(bodies, append([]byte(nil), body...))
		mu.Unlock()
		id := "resp_" + gjson.GetBytes(body, "input").String()
		return []byte(fmt.Sprintf(`{"type":"response.completed","response":{"id":%q,"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"synthetic result"}]}],"usage":{"input_tokens":2,"output_tokens":1}}}`, id))
	}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			wsCalls.Add(1)
			conn, err := coderws.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer conn.CloseNow()
			for {
				_, body, err := conn.Read(ctx)
				if err != nil {
					return
				}
				if conn.Write(ctx, coderws.MessageText, response(body)) != nil {
					return
				}
			}
		}
		httpCalls.Add(1)
		if mode == "http_error" {
			w.WriteHeader(502)
			_, _ = w.Write([]byte(`{"error":{"message":"synthetic provider failure"}}`))
			return
		}
		var body json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintf(w, "data: %s\n\n", response(body))
	}))
	defer provider.Close()
	cfg := &config.Config{}
	cfg.Security.URLAllowlist.AllowPrivateHosts = true
	cfg.Security.URLAllowlist.AllowInsecureHTTP = true
	cfg.Gateway.OpenAIWS.Enabled = true
	cfg.Gateway.OpenAIWS.APIKeyEnabled = true
	cfg.Gateway.OpenAIWS.ResponsesWebsocketsV2 = true
	cfg.Gateway.OpenAIWS.HTTPBridgeEnabled = true
	cfg.Gateway.OpenAIWS.MaxConnsPerAccount = 2
	cfg.Gateway.OpenAIWS.MaxIdlePerAccount = 2
	cfg.Gateway.OpenAIWS.ReadTimeoutSeconds = 3
	cfg.Gateway.OpenAIWS.WriteTimeoutSeconds = 3
	cfg.Gateway.OpenAIWS.DialTimeoutSeconds = 3
	cfg.Gateway.OpenAIWS.SmartProtocol = config.GatewayOpenAIWSSmartProtocolConfig{Enabled: true, Mode: "http"}
	if mode == "ws" {
		cfg.Gateway.OpenAIWS.SmartProtocol.Mode = "ws"
	}
	account := &Account{ID: 12, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Concurrency: 2, Credentials: map[string]any{"api_key": "synthetic", "base_url": provider.URL}, Extra: map[string]any{"responses_websockets_v2_enabled": true}}
	if mode != "unknown" {
		account.Extra["openai_responses_supported"] = true
	}
	svc := newStreamLineageHTTPService(&codexTicketFuncUpstream{do: func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme+"://"+r.URL.Host != provider.URL {
			return nil, fmt.Errorf("unmodeled destination")
		}
		return provider.Client().Do(r)
	}})
	svc.cfg = cfg
	svc.openaiWSResolver = NewOpenAIWSProtocolResolver(cfg)
	svc.toolCorrector = NewCodexToolCorrector()
	defer svc.CloseOpenAIWSPool()
	finished := make(chan error, 1)
	ingress := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := coderws.Accept(w, r, nil)
		if err != nil {
			finished <- err
			return
		}
		defer conn.CloseNow()
		_, first, err := conn.Read(ctx)
		if err != nil {
			finished <- err
			return
		}
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = r.WithContext(ctx)
		finished <- svc.ProxyResponsesWebSocketFromClient(ctx, c, conn, account, "synthetic", first, nil)
	}))
	defer ingress.Close()
	client, _, err := coderws.Dial(ctx, "ws"+strings.TrimPrefix(ingress.URL, "http"), nil)
	require.NoError(t, err)
	defer client.CloseNow()
	write := func(body string) { require.NoError(t, client.Write(ctx, coderws.MessageText, []byte(body))) }
	readTerminal := func() {
		for {
			_, body, err := client.Read(ctx)
			require.NoError(t, err)
			if gjson.GetBytes(body, "type").String() == "response.completed" {
				return
			}
		}
	}
	write(`{"type":"response.create","model":"gpt-6-astra","store":true,"input":"first"}`)
	if mode == "http_error" {
		select {
		case err := <-finished:
			require.Error(t, err)
		case <-ctx.Done():
			t.Fatal("provider failure did not end session")
		}
		require.EqualValues(t, 1, httpCalls.Load())
		require.Zero(t, wsCalls.Load())
		return
	}
	readTerminal()
	write(`{"type":"response.create","model":"gpt-6-astra","store":true,"previous_response_id":"resp_first","input":"second"}`)
	readTerminal()
	mu.Lock()
	captured := append([][]byte(nil), bodies...)
	mu.Unlock()
	require.Len(t, captured, 2)
	if mode == "http" {
		require.EqualValues(t, 2, httpCalls.Load())
		require.Zero(t, wsCalls.Load())
		require.Equal(t, "resp_first", gjson.GetBytes(captured[1], "previous_response_id").String())
		require.Equal(t, "second", gjson.GetBytes(captured[1], "input").String())
	} else {
		require.Zero(t, httpCalls.Load())
		require.EqualValues(t, 1, wsCalls.Load())
	}
	_ = client.Close(coderws.StatusNormalClosure, "")
	select {
	case <-finished:
	case <-ctx.Done():
		t.Fatal("session did not release after client close")
	}
}
