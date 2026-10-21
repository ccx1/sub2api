package service

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/klauspost/compress/zstd"
	"github.com/stretchr/testify/require"
)

const cpsHTTPFinal = `{"id":"resp_cps_http","model":"gpt-5.5","output":[{"type":"custom_tool_call","call_id":"opaque","name":"apply_patch","input":"{}","status":"in_progress"}],"usage":{"input_tokens":8,"output_tokens":2,"input_tokens_details":{"cached_tokens":3}}}`
const cpsHTTPStream = ": comment\r\nevent: response.future\r\nid: opaque-id\r\ndata: {\"type\":\"response.future\",\"unknown\":true}\r\n\r\nevent: response.completed\r\ndata: {\"type\":\"response.completed\",\"response\":" + cpsHTTPFinal + "}\r\n\r\n"

func cpsHTTPFixture(t *testing.T, body []byte, stream string, paths ...string) (*OpenAIGatewayService, *httpUpstreamRecorder, *Account, *gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	a := ticketTestAccount(991)
	a.Status, a.Schedulable = StatusActive, true
	a.Extra = map[string]any{OpenAICPSEnabledExtraKey: true}
	a.Extra[OpenAICPSProfileExtraKey] = cpsFixedTestProfile()
	upstream := &httpUpstreamRecorder{resp: &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(stream))}}
	s := openAIClientToolsTestService(upstream)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	path := "/v1/responses"
	if len(paths) > 0 {
		path = paths[0]
	}
	c.Request = httptest.NewRequest("POST", path, bytes.NewReader(body))
	SetOpenAICPSRequestBody(c, body)
	return s, upstream, a, c, w
}

func cpsDecodeRequest(t *testing.T, request *http.Request) []byte {
	t.Helper()
	body, err := request.GetBody()
	require.NoError(t, err)
	defer body.Close()
	decoder, err := zstd.NewReader(body)
	require.NoError(t, err)
	defer decoder.Close()
	decoded, err := io.ReadAll(decoder)
	require.NoError(t, err)
	return decoded
}

func cpsFixedTestProfile() map[string]any {
	return map[string]any{"client": "desktop", "platform": "macos", "versionMode": "fixed", "codexVersion": "0.153.4", "desktopVersion": "26.901.51231", "desktopBuild": "8109"}
}

func TestOpenAICPSHTTPPreservesBodyAndSSEBytes(t *testing.T) {
	body := []byte(` {"model":"gpt-5.5", "stream":true,"store":true,"instructions":"","input":[{"type":"reasoning","id":"opaque","status":"completed","encrypted_content":"same"}],"tools":[{"type":"namespace","name":"fs","tools":[]}],"unknown":null,"client_metadata":{"device_id":"original"}} `)
	s, u, a, c, w := cpsHTTPFixture(t, body, cpsHTTPStream)
	c.Request.Header.Set("Authorization", "Bearer client-key")
	c.Request.Header.Set("Cookie", "client-cookie=never")
	c.Request.Header.Set("Connection", "X-Hop")
	c.Request.Header.Set("X-Hop", "never")
	c.Request.Header["X-Future"] = []string{"one", "two"}
	c.Request.Header.Set("Session-Id", "original-session")
	result, err := s.Forward(context.Background(), c, a, []byte(`{"model":"changed","stream":true}`))
	require.NoError(t, err)
	normalized, normalizeErr := normalizeOpenAICPSBody(body)
	require.NoError(t, normalizeErr)
	normalized, normalizeErr = s.scopeOpenAICPSBody(c, a, normalized)
	require.NoError(t, normalizeErr)
	require.Equal(t, normalized, cpsDecodeRequest(t, u.lastReq))
	require.Equal(t, cpsHTTPStream, w.Body.String())
	require.Equal(t, "resp_cps_http", result.ResponseID)
	require.Equal(t, 8, result.Usage.InputTokens)
	require.Equal(t, 3, result.Usage.CacheReadInputTokens)
	require.False(t, result.UsageUnavailable)
	require.NotContains(t, u.lastReq.Header.Get("Authorization"), "client-key")
	require.Empty(t, u.lastReq.Header.Get("X-Hop"))
	require.Empty(t, u.lastReq.Header.Get("Cookie"))
	require.Equal(t, []string{"one", "two"}, u.lastReq.Header.Values("X-Future"))
	require.Equal(t, "original-session", u.lastReq.Header.Get("Session-Id"))
	require.True(t, openAIPluginBypassed(u.lastReq.Context()))
	require.True(t, AstraTicketBorrowingDisabled(u.lastReq.Context()))
}

func TestOpenAICPSHTTPUnaryCollectsOriginalFinalJSON(t *testing.T) {
	body := []byte(`{"model":"gpt-5.5","stream":false,"unknown":"same"}`)
	s, u, a, c, w := cpsHTTPFixture(t, body, cpsHTTPStream)
	result, err := s.Forward(context.Background(), c, a, body)
	require.NoError(t, err)
	require.False(t, result.Stream)
	require.Contains(t, string(cpsDecodeRequest(t, u.lastReq)), `"unknown":"same"`)
	require.Contains(t, string(cpsDecodeRequest(t, u.lastReq)), `"store":false`)
	require.Equal(t, cpsHTTPFinal, w.Body.String())
}

func TestOpenAICPSHTTPCompactKeepsUnaryContract(t *testing.T) {
	body := []byte(`{"model":"gpt-5.5","input":[{"type":"reasoning","encrypted_content":"same"}],"unknown":1}`)
	s, u, a, c, w := cpsHTTPFixture(t, body, "", "/v1/responses/compact")
	u.resp.Header.Set("Content-Type", "application/json")
	u.resp.Body = io.NopCloser(strings.NewReader(cpsHTTPFinal))
	_, err := s.Forward(context.Background(), c, a, body)
	require.NoError(t, err)
	normalized, normalizeErr := normalizeOpenAICPSBody(body)
	require.NoError(t, normalizeErr)
	normalized, normalizeErr = s.scopeOpenAICPSBody(c, a, normalized)
	require.NoError(t, normalizeErr)
	require.Equal(t, normalized, cpsDecodeRequest(t, u.lastReq))
	require.Equal(t, chatgptCodexURL+"/compact", u.lastReq.URL.String())
	require.Equal(t, "application/json", u.lastReq.Header.Get("Accept"))
	require.Equal(t, cpsHTTPFinal, w.Body.String())
}

func TestOpenAICPSHTTPBadRequestDoesNotRewriteAndReplay(t *testing.T) {
	body := []byte(`{"model":"gpt-5.5","stream":true,"instructions":""}`)
	s, u, a, c, w := cpsHTTPFixture(t, body, "")
	u.resp.StatusCode = 400
	u.resp.Header.Set("Content-Type", "application/json")
	payload := `{"error":{"message":"Unsupported parameter: unknown","code":"invalid_request_error"}}`
	u.resp.Body = io.NopCloser(strings.NewReader(payload))
	_, err := s.Forward(context.Background(), c, a, body)
	require.Error(t, err)
	require.Equal(t, 400, w.Code)
	require.Equal(t, payload, w.Body.String())
	require.Len(t, u.requests, 1)
	normalized, normalizeErr := normalizeOpenAICPSBody(body)
	require.NoError(t, normalizeErr)
	normalized, normalizeErr = s.scopeOpenAICPSBody(c, a, normalized)
	require.NoError(t, normalizeErr)
	require.Equal(t, normalized, cpsDecodeRequest(t, u.lastReq))
}

func TestOpenAICPSHTTPTruncatedStreamIsNotReplayed(t *testing.T) {
	body := []byte(`{"model":"gpt-5.5","stream":true}`)
	s, _, a, c, w := cpsHTTPFixture(t, body, "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_partial\"}}\n\n")
	result, err := s.Forward(context.Background(), c, a, body)
	require.Error(t, err)
	require.NotNil(t, result)
	require.True(t, result.streamReadIncomplete)
	require.Contains(t, w.Body.String(), "resp_partial")
	var failover *UpstreamFailoverError
	require.NotErrorAs(t, err, &failover)
}

type cpsClosingBody struct {
	io.Reader
	closed bool
}

func (b *cpsClosingBody) Close() error { b.closed = true; return nil }

func TestOpenAICPSHTTPClosesBody(t *testing.T) {
	body := []byte(`{"model":"gpt-5.5","stream":true}`)
	s, u, a, c, _ := cpsHTTPFixture(t, body, "")
	response := &cpsClosingBody{Reader: strings.NewReader(cpsHTTPStream)}
	u.resp.Body = response
	_, err := s.Forward(context.Background(), c, a, body)
	require.NoError(t, err)
	require.True(t, response.closed)
}

func TestOpenAICPSObserverFragmentedMultilineEvents(t *testing.T) {
	s, _, a, c, _ := cpsHTTPFixture(t, nil, "")
	result := &OpenAIForwardResult{}
	observer := newOpenAICPSResponseObserver(s, c, a, result, time.Now(), 1<<20)
	payload := "event: response.completed\r\ndata: {\"type\":\"response.completed\",\r\ndata: \"response\":" + cpsHTTPFinal + "}\r\n\r\n"
	for _, b := range []byte(payload) {
		require.NoError(t, observer.push([]byte{b}))
	}
	require.True(t, observer.terminal)
	require.Equal(t, 8, result.Usage.InputTokens)
	require.Equal(t, cpsHTTPFinal, string(observer.finalJSON))
}

func TestOpenAICPSObserverBoundsEvents(t *testing.T) {
	s, _, a, c, _ := cpsHTTPFixture(t, nil, "")
	observer := newOpenAICPSResponseObserver(s, c, a, &OpenAIForwardResult{}, time.Now(), 16)
	require.Error(t, observer.push([]byte("data: "+strings.Repeat("x", 17))))
}
