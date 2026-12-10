//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func streamProbeFrames(payloads ...string) string {
	return "data: " + strings.Join(payloads, "\n\ndata: ") + "\n\n"
}

func TestMonitorStreamProbeCompleteTerminalOutcomes(t *testing.T) {
	delta := `{"choices":[{"index":0,"delta":{"content":"{{ANSWER}}"}}]}`
	finish := `{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`
	completed := `{"type":"response.completed","response":{"status":"completed","output_text":"{{ANSWER}}"}}`
	for _, tc := range []struct{ name, mode, body, status string }{
		{"chat", "", streamProbeFrames(delta, finish, "[DONE]"), MonitorStatusOperational},
		{"chat split", "", streamProbeFrames(`{"choices":[{"delta":{"role":"assistant"}}]}`, delta, finish, `{"choices":[],"usage":{}}`, "[DONE]"), MonitorStatusOperational},
		{"responses", MonitorAPIModeResponses, streamProbeFrames(completed), MonitorStatusOperational},
		{"done alias", MonitorAPIModeResponses, streamProbeFrames(strings.Replace(completed, "completed", "done", 1)), MonitorStatusOperational},
		{"chat no done", "", streamProbeFrames(delta, finish), MonitorStatusError},
		{"chat no finish", "", streamProbeFrames(delta, "[DONE]"), MonitorStatusError},
		{"chat length", "", streamProbeFrames(delta, strings.Replace(finish, "stop", "length", 1), "[DONE]"), MonitorStatusError},
		{"chat filter", "", streamProbeFrames(delta, strings.Replace(finish, "stop", "content_filter", 1), "[DONE]"), MonitorStatusError},
		{"error after correct text", "", streamProbeFrames(delta, `{"error":{"message":"private detail"}}`), MonitorStatusError},
		{"error after done", "", streamProbeFrames(delta, finish, "[DONE]", `{"error":{"message":"private detail"}}`), MonitorStatusError},
		{"malformed after text", "", streamProbeFrames(delta, `{broken`), MonitorStatusError},
		{"missing delimiter", "", strings.TrimSuffix(streamProbeFrames(delta, finish, "[DONE]"), "\n"), MonitorStatusError},
		{"responses delta only", MonitorAPIModeResponses, streamProbeFrames(`{"type":"response.output_text.delta","delta":"{{ANSWER}}"}`), MonitorStatusError},
		{"responses failed", MonitorAPIModeResponses, streamProbeFrames(`{"type":"response.failed","response":{"status":"failed"}}`), MonitorStatusError},
		{"responses cancelled then completed", MonitorAPIModeResponses, streamProbeFrames(`{"type":"response.cancelled"}`, completed), MonitorStatusError},
		{"responses cancelled event then completed", MonitorAPIModeResponses, "event: response.cancelled\n" + streamProbeFrames(`{}`, completed), MonitorStatusError},
		{"responses incomplete", MonitorAPIModeResponses, streamProbeFrames(strings.ReplaceAll(completed, "completed", "incomplete")), MonitorStatusError},
		{"responses fake completed", MonitorAPIModeResponses, streamProbeFrames(`{"type":"response.completed","response":{"status":"incomplete","output_text":"{{ANSWER}}"}}`), MonitorStatusError},
		{"responses empty final", MonitorAPIModeResponses, streamProbeFrames(`{"type":"response.output_text.delta","delta":"{{ANSWER}}"}`, `{"type":"response.completed","response":{"status":"completed","output":[]}}`), MonitorStatusFailed},
		{"responses missing response", MonitorAPIModeResponses, streamProbeFrames(`{"type":"response.completed"}`), MonitorStatusError},
		{"responses wrong event", MonitorAPIModeResponses, "event: response.failed\n" + streamProbeFrames(completed), MonitorStatusError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			swapMonitorHTTPClient(t)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
				require.Equal(t, true, body["stream"])
				require.Equal(t, "text/event-stream", r.Header.Get("Accept"))
				_, _ = w.Write([]byte(strings.ReplaceAll(tc.body, "{{ANSWER}}", answerFromOpenAIRequest(body))))
			}))
			defer server.Close()
			result := runCheckForModel(context.Background(), MonitorProviderOpenAI, server.URL, "fixture-key", "gpt-test", &CheckOptions{Stream: true, APIMode: tc.mode})
			require.Equal(t, tc.status, result.Status, result.Message)
			require.NotContains(t, result.Message, "private detail")
		})
	}
}

func TestMonitorStreamProbeJSONFallback(t *testing.T) {
	for _, tc := range []struct {
		mode, body string
		invalid    bool
	}{
		{"", `{"choices":[{"message":{"content":"{{ANSWER}}"}}]}`, false},
		{"", `{"choices":[{"message":{"content":"{{ANSWER}}"},"finish_reason":"length"}]}`, true},
		{"", `{"error":{"message":"private detail"},"choices":[{"message":{"content":"{{ANSWER}}"}}]}`, true},
		{MonitorAPIModeResponses, `{"status":"completed","output_text":"{{ANSWER}}"}`, false},
		{MonitorAPIModeResponses, `{"output_text":"{{ANSWER}}"}`, false},
		{MonitorAPIModeResponses, `{"status":"incomplete","output_text":"{{ANSWER}}"}`, true},
	} {
		for _, stream := range []bool{false, true} {
			swapMonitorHTTPClient(t)
			h := &openAICaptureHandler{rawResponse: tc.body}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				_, _ = w.Write([]byte(strings.ReplaceAll(h.rawResponse, "{{ANSWER}}", answerFromOpenAIRequest(body))))
			}))
			result := runCheckForModel(context.Background(), MonitorProviderOpenAI, server.URL, "fixture-key", "gpt-test", &CheckOptions{Stream: stream, APIMode: tc.mode})
			server.Close()
			want := MonitorStatusOperational
			if stream && tc.invalid {
				want = MonitorStatusError
			}
			require.Equal(t, want, result.Status, result.Message)
		}
	}
}

func TestMonitorStreamProbeBodyHeadersAndReplace(t *testing.T) {
	for _, provider := range []string{MonitorProviderOpenAI, MonitorProviderGrok, MonitorProviderKimi, MonitorProviderZhipu, MonitorProviderDeepseek, MonitorProviderMiniMax, MonitorProviderOllamaCloud} {
		adapter, mode, _ := providerAdapterFor(provider, "")
		body, err := buildRequestBody(adapter, provider, mode, "gpt-test", "prompt", &CheckOptions{Stream: true, BodyOverrideMode: MonitorBodyOverrideModeMerge, BodyOverride: map[string]any{"stream": false, "model": "other", "temperature": 0}})
		require.NoError(t, err)
		var decoded map[string]any
		require.NoError(t, json.Unmarshal(body, &decoded))
		require.Equal(t, true, decoded["stream"])
		require.Equal(t, "gpt-test", decoded["model"])
		require.Equal(t, float64(0), decoded["temperature"])
	}
	for _, stream := range []bool{false, true} {
		swapMonitorHTTPClient(t)
		var received map[string]any
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			require.NoError(t, json.NewDecoder(r.Body).Decode(&received))
			require.Equal(t, "custom/type", r.Header.Get("Accept"))
			require.Equal(t, "custom-auth", r.Header.Get("Authorization"))
			if stream {
				_, _ = w.Write([]byte(streamProbeFrames(`{"choices":[{"delta":{"content":"fixed"},"finish_reason":"stop"}]}`, "[DONE]")))
				return
			}
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"fixed"}}]}`))
		}))
		body := map[string]any{"stream": stream, "messages": []any{map[string]any{"role": "user", "content": "fixed"}}}
		result := runCheckForModel(context.Background(), MonitorProviderOpenAI, server.URL, "fixture-key", "gpt-test", &CheckOptions{BodyOverrideMode: MonitorBodyOverrideModeReplace, BodyOverride: body, ExtraHeaders: map[string]string{"accept": "custom/type", "authorization": "custom-auth"}})
		server.Close()
		require.Equal(t, MonitorStatusOperational, result.Status, result.Message)
		require.Equal(t, stream, received["stream"])
		require.Equal(t, body, received)
	}
}

func TestMonitorStreamProbeUnsupportedProviderAndHTTPDiagnostics(t *testing.T) {
	h := &captureHandler{respondText: "fixed"}
	endpoint := setupFakeAnthropic(t, h)
	result := runCheckForModel(context.Background(), MonitorProviderAnthropic, endpoint, "fixture-key", "claude-test", &CheckOptions{Stream: true, BodyOverrideMode: MonitorBodyOverrideModeReplace, BodyOverride: map[string]any{"messages": []any{map[string]any{"content": "fixed"}}}})
	require.Equal(t, MonitorStatusOperational, result.Status)
	require.Equal(t, "application/json", h.lastHeaders.Get("Accept"))
	require.NotContains(t, h.lastBody, "stream")
	bad := &openAICaptureHandler{status: 400, rawResponse: `{"error":{"message":"sk-abcdefghijklmnopqrstuvwxyz rejected"}}`}
	endpoint = setupFakeOpenAI(t, bad)
	result = runCheckForModel(context.Background(), MonitorProviderOpenAI, endpoint, "fixture-key", "gpt-test", &CheckOptions{Stream: true})
	require.Equal(t, MonitorStatusError, result.Status)
	require.Contains(t, result.Message, "upstream HTTP 400")
	require.NotContains(t, result.Message, "abcdefghijklmnopqrstuvwxyz")
}

func TestMonitorStreamProbeResponseSizeAndMultiline(t *testing.T) {
	for _, size := range []int{monitorResponseMaxBytes - 1, monitorResponseMaxBytes, monitorResponseMaxBytes + 1} {
		swapMonitorHTTPClient(t)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			prefix := streamProbeFrames(`{"choices":[{"delta":{"content":"` + answerFromOpenAIRequest(body) + `"},"finish_reason":"stop"}]}`)
			tail := "data: [DONE]\n\n"
			_, _ = w.Write([]byte(prefix + ":" + strings.Repeat(" ", size-len(prefix)-len(tail)-3) + "\n\n" + tail))
		}))
		result := runCheckForModel(context.Background(), MonitorProviderOpenAI, server.URL, "fixture-key", "gpt-test", &CheckOptions{Stream: true})
		server.Close()
		if size > monitorResponseMaxBytes {
			require.Equal(t, MonitorStatusError, result.Status)
		} else {
			require.Equal(t, MonitorStatusOperational, result.Status, result.Message)
		}
	}
	text, err := extractMonitorSSEText("", []byte("data: {\r\ndata: \"choices\":[{\"delta\":{\"content\":\"42\"},\"finish_reason\":\"stop\"}]}\r\n\r\ndata: [DONE]\r\n\r\n"))
	require.NoError(t, err)
	require.Equal(t, "42", text)
}

type streamProbeTransport func(*http.Request) (*http.Response, error)

func (f streamProbeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMonitorStreamProbePreservesPrismAndRejectsBrokenBody(t *testing.T) {
	original, originalPrism := monitorHTTPClient, monitorPrismHTTPClient
	t.Cleanup(func() { monitorHTTPClient, monitorPrismHTTPClient = original, originalPrism })
	for _, broken := range []bool{false, true} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			response := streamProbeFrames(`{"choices":[{"delta":{"content":"`+answerFromOpenAIRequest(body)+`"},"finish_reason":"stop"}]}`, "[DONE]")
			if broken {
				w.Header().Set("Content-Length", "999999")
			}
			_, _ = w.Write([]byte(response))
		}))
		monitorPrismHTTPClient = server.Client()
		monitorHTTPClient = &http.Client{Transport: streamProbeTransport(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("ordinary client selected")
		})}
		result := runCheckForModel(context.Background(), MonitorProviderOpenAI, server.URL, "fixture-key", "gpt-test", &CheckOptions{Stream: true, PrismQueueModels: map[string]bool{"gpt-test": true}})
		server.Close()
		if broken {
			require.Equal(t, MonitorStatusError, result.Status)
			require.Contains(t, result.Message, "read body")
		} else {
			require.Equal(t, MonitorStatusOperational, result.Status, result.Message)
		}
	}
}
