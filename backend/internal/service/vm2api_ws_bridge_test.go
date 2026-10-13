package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func vm2apiWSBridgeTestClient(t *testing.T, svc *OpenAIGatewayService, account *Account, hooks *OpenAIWSIngressHooks) (*coderws.Conn, <-chan error) {
	t.Helper()
	finished := make(chan error, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := coderws.Accept(w, r, nil)
		if err != nil {
			finished <- err
			return
		}
		defer conn.CloseNow()
		_, first, err := conn.Read(r.Context())
		if err != nil {
			finished <- err
			return
		}
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = r.Clone(r.Context())
		c.Request.Header.Set("Authorization", "Bearer user-api-key")
		c.Request.Header.Set("Cookie", "old-local-oauth")
		finished <- svc.ProxyResponsesWebSocketFromClient(r.Context(), c, conn, account, "", first, hooks)
	}))
	t.Cleanup(server.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := coderws.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), nil)
	require.NoError(t, err)
	t.Cleanup(func() { conn.CloseNow() })
	return conn, finished
}

func vm2apiWSTestSend(t *testing.T, conn *coderws.Conn, payload string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, conn.Write(ctx, coderws.MessageText, []byte(payload)))
}

func vm2apiWSTestReadTerminal(t *testing.T, conn *coderws.Conn, terminal string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		_, event, err := conn.Read(ctx)
		require.NoError(t, err)
		if gjson.GetBytes(event, "type").String() == terminal {
			return event
		}
	}
}

func vm2apiWSTestService(address string) *OpenAIGatewayService {
	return &OpenAIGatewayService{vm2api: vm2apiForwardTestService(address), cfg: &config.Config{}, cache: &stubGatewayCache{}}
}

func TestVM2APIWebSocketMultiTurnUsesOnlyVMKey(t *testing.T) {
	bodies := make(chan []byte, 2)
	var calls atomic.Int32
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/responses", r.URL.Path)
		require.Equal(t, "Bearer single-vm-key", r.Header.Get("Authorization"))
		for _, header := range []string{"Cookie", "X-Codex-Ticket", "ChatGPT-Account-Id"} {
			require.Empty(t, r.Header.Get(header))
		}
		body, _ := io.ReadAll(r.Body)
		bodies <- body
		turn := calls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, fmt.Sprintf("data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_vm_%d\",\"model\":\"gpt-5.2\",\"status\":\"completed\",\"output\":[{\"type\":\"message\",\"role\":\"assistant\",\"content\":[{\"type\":\"output_text\",\"text\":\"answer-%d\"}]}],\"usage\":{\"input_tokens\":31,\"output_tokens\":7,\"input_tokens_details\":{\"cached_tokens\":11}}}}\n\n", turn, turn))
	}))
	defer remote.Close()
	turns := make(chan *OpenAIForwardResult, 2)
	hooks := &OpenAIWSIngressHooks{AfterTurn: func(_ int, result *OpenAIForwardResult, err error) {
		require.NoError(t, err)
		if result != nil {
			copy := *result
			turns <- &copy
		}
	}}
	client, finished := vm2apiWSBridgeTestClient(t, vm2apiWSTestService(remote.URL), vm2apiForwardTestAccount(PlatformOpenAI), hooks)
	vm2apiWSTestSend(t, client, `{"type":"response.create","model":"gpt-5.2","instructions":"keep-system","prompt_cache_key":"my-session","tools":[{"type":"function","name":"lookup","parameters":{"type":"object"}}],"input":[{"role":"user","content":"first-question"}]}`)
	first := vm2apiWSTestReadTerminal(t, client, "response.completed")
	require.Equal(t, "resp_vm_1", gjson.GetBytes(first, "response.id").String())
	vm2apiWSTestSend(t, client, `{"type":"response.create","previous_response_id":"resp_vm_1","input":[{"role":"user","content":"second-question"}]}`)
	second := vm2apiWSTestReadTerminal(t, client, "response.completed")
	require.Equal(t, "resp_vm_2", gjson.GetBytes(second, "response.id").String())
	for i := 0; i < 2; i++ {
		result := <-turns
		require.Equal(t, 31, result.Usage.InputTokens)
		require.Equal(t, 7, result.Usage.OutputTokens)
		require.Equal(t, 11, result.Usage.CacheReadInputTokens)
		require.True(t, result.OpenAIWSMode)
	}
	firstBody, secondBody := <-bodies, <-bodies
	require.False(t, gjson.GetBytes(secondBody, "previous_response_id").Exists())
	require.Contains(t, string(secondBody), "first-question")
	require.Contains(t, string(secondBody), "answer-1")
	require.Contains(t, string(secondBody), "second-question")
	require.Equal(t, "keep-system", gjson.GetBytes(secondBody, "instructions").String())
	require.Equal(t, gjson.GetBytes(firstBody, "tools").Raw, gjson.GetBytes(secondBody, "tools").Raw)
	require.Equal(t, gjson.GetBytes(firstBody, "prompt_cache_key").String(), gjson.GetBytes(secondBody, "prompt_cache_key").String())
	require.NotEqual(t, "my-session", gjson.GetBytes(firstBody, "prompt_cache_key").String())
	require.NoError(t, client.Close(coderws.StatusNormalClosure, "done"))
	select {
	case err := <-finished:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("VM bridge did not finish")
	}
}

func TestVM2APIWebSocketCancelStopsHTTPKeepsPartialUsageAndNextTurn(t *testing.T) {
	var calls atomic.Int32
	canceled := make(chan struct{})
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer single-vm-key", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "text/event-stream")
		if calls.Add(1) == 1 {
			io.WriteString(w, "data: {\"type\":\"response.in_progress\",\"response\":{\"id\":\"resp_cancel\",\"usage\":{\"input_tokens\":15,\"output_tokens\":4}}}\n\n")
			io.WriteString(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"partial\"}\n\n")
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			close(canceled)
			return
		}
		io.WriteString(w, "data: {\"type\":\"response.completed\",\"response\":"+vm2apiResponsesJSON+"}\n\n")
	}))
	defer remote.Close()
	turns := make(chan *OpenAIForwardResult, 2)
	hooks := &OpenAIWSIngressHooks{AfterTurn: func(_ int, result *OpenAIForwardResult, err error) {
		require.NoError(t, err)
		if result != nil {
			copy := *result
			turns <- &copy
		}
	}}
	client, finished := vm2apiWSBridgeTestClient(t, vm2apiWSTestService(remote.URL), vm2apiForwardTestAccount(PlatformOpenAI), hooks)
	vm2apiWSTestSend(t, client, `{"type":"response.create","model":"gpt-5.2","input":"ping"}`)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	for {
		_, event, err := client.Read(ctx)
		require.NoError(t, err)
		if gjson.GetBytes(event, "type").String() == "response.output_text.delta" {
			break
		}
	}
	cancel()
	vm2apiWSTestSend(t, client, `{"type":"response.cancel","response_id":"resp_cancel"}`)
	vm2apiWSTestReadTerminal(t, client, "response.cancelled")
	select {
	case <-canceled:
	case <-time.After(5 * time.Second):
		t.Fatal("VM HTTP inference was not cancelled")
	}
	first := <-turns
	require.Equal(t, 15, first.Usage.InputTokens)
	require.Equal(t, 4, first.Usage.OutputTokens)
	require.Equal(t, "response.cancelled", first.UpstreamTerminalEvent)
	vm2apiWSTestSend(t, client, `{"type":"response.create","input":"another-turn"}`)
	vm2apiWSTestReadTerminal(t, client, "response.completed")
	second := <-turns
	require.Equal(t, 31, second.Usage.InputTokens)
	require.NoError(t, client.Close(coderws.StatusNormalClosure, "done"))
	select {
	case err := <-finished:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("cancelled VM bridge did not finish")
	}
}

func TestVM2APIWebSocketRechecksAccountBeforeEveryTurn(t *testing.T) {
	var calls atomic.Int32
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"type\":\"response.completed\",\"response\":"+vm2apiResponsesJSON+"}\n\n")
	}))
	defer remote.Close()
	selected := vm2apiForwardTestAccount(PlatformOpenAI)
	latest := *selected
	repo := &turnAdmissionRepo{account: &latest}
	svc := vm2apiWSTestService(remote.URL)
	svc.accountRepo = repo
	hooks := &OpenAIWSIngressHooks{BeforeTurn: func(turn int) error {
		if turn == 2 {
			latest.Status = "disabled"
		}
		return nil
	}}
	client, finished := vm2apiWSBridgeTestClient(t, svc, selected, hooks)
	vm2apiWSTestSend(t, client, `{"type":"response.create","model":"gpt-5.2","input":"first"}`)
	vm2apiWSTestReadTerminal(t, client, "response.completed")
	vm2apiWSTestSend(t, client, `{"type":"response.create","input":"second"}`)
	select {
	case err := <-finished:
		require.True(t, IsOpenAITurnAdmissionError(err), "%v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("disabled VM account was not rejected")
	}
	require.EqualValues(t, 1, calls.Load())
}

func TestVM2APIWebSocketDisconnectDrainsObservedUsage(t *testing.T) {
	disconnected := make(chan struct{})
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"partial\"}\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-disconnected:
		case <-r.Context().Done():
			return
		}
		io.WriteString(w, "data: {\"type\":\"response.completed\",\"response\":"+vm2apiResponsesJSON+"}\n\n")
	}))
	defer remote.Close()
	turns := make(chan *OpenAIForwardResult, 1)
	hooks := &OpenAIWSIngressHooks{AfterTurn: func(_ int, result *OpenAIForwardResult, err error) { require.NoError(t, err); turns <- result }}
	client, finished := vm2apiWSBridgeTestClient(t, vm2apiWSTestService(remote.URL), vm2apiForwardTestAccount(PlatformOpenAI), hooks)
	vm2apiWSTestSend(t, client, `{"type":"response.create","model":"gpt-5.2","input":"ping"}`)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	_, event, err := client.Read(ctx)
	cancel()
	require.NoError(t, err)
	require.Equal(t, "response.output_text.delta", gjson.GetBytes(event, "type").String())
	client.CloseNow()
	close(disconnected)
	select {
	case result := <-turns:
		require.NotNil(t, result)
		require.Equal(t, 31, result.Usage.InputTokens)
		require.Equal(t, 7, result.Usage.OutputTokens)
		require.False(t, result.UsageUnavailable)
	case <-time.After(5 * time.Second):
		t.Fatal("VM usage was not drained after disconnect")
	}
	select {
	case err := <-finished:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("VM bridge did not finish after disconnect")
	}
}

func TestVM2APIWebSocketErrorHasNoLocalFallback(t *testing.T) {
	var calls atomic.Int32
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":{"message":"VM key invalid"}}`)
	}))
	defer remote.Close()
	client, finished := vm2apiWSBridgeTestClient(t, vm2apiWSTestService(remote.URL), vm2apiForwardTestAccount(PlatformOpenAI), nil)
	vm2apiWSTestSend(t, client, `{"type":"response.create","model":"gpt-5.2","input":"ping"}`)
	select {
	case err := <-finished:
		var failover *UpstreamFailoverError
		require.True(t, errors.As(err, &failover), "%v", err)
		require.Equal(t, http.StatusUnauthorized, failover.StatusCode)
	case <-time.After(5 * time.Second):
		t.Fatal("VM authentication error did not finish")
	}
	require.EqualValues(t, 1, calls.Load())
}
