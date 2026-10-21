package service

import (
	"bufio"
	"io"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	coderws "github.com/coder/websocket"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestOpenAICPSHTTPFrameBareErrorRetainsFailedUsage(t *testing.T) {
	body := []byte(`{"type":"response.create","model":"gpt-5.5","store":true}`)
	stream := "event: error\ndata: {\"error\":{\"code\":\"server_error\"}}\n\nevent: response.failed\ndata: {\"response\":{\"usage\":{\"input_tokens\":8,\"output_tokens\":3},\"error\":{\"code\":\"server_error\"}}}\n\n"
	s, _, a, c, _ := cpsHTTPFixture(t, body, stream)
	f := newOpenAICPSHTTPFrameConn(t.Context(), s, c, a, "token")
	defer f.Close()
	require.NoError(t, f.WriteFrame(t.Context(), coderws.MessageText, body))
	_, payload, err := f.ReadFrame(t.Context())
	require.NoError(t, err)
	require.Equal(t, "error", gjson.GetBytes(payload, "type").String())
	_, payload, err = f.ReadFrame(t.Context())
	require.NoError(t, err)
	require.Equal(t, "response.failed", gjson.GetBytes(payload, "type").String())
	require.Equal(t, int64(3), gjson.GetBytes(payload, "response.usage.output_tokens").Int())
}

func TestOpenAICPSHTTPFrameBareErrorDrainIsBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		body := []byte(`{"type":"response.create","model":"gpt-5.5","store":true}`)
		s, u, a, c, _ := cpsHTTPFixture(t, body, "")
		reader, writer := io.Pipe()
		u.resp.Body = reader
		defer writer.Close()
		f := newOpenAICPSHTTPFrameConn(t.Context(), s, c, a, "token")
		defer f.Close()
		require.NoError(t, f.WriteFrame(t.Context(), coderws.MessageText, body))
		go io.WriteString(writer, "data: {\"type\":\"error\",\"error\":{\"code\":\"server_error\"}}\n\n")
		_, _, err := f.ReadFrame(t.Context())
		require.NoError(t, err)
		started := time.Now()
		_, _, err = f.ReadFrame(t.Context())
		require.Error(t, err)
		require.Equal(t, openAICPSFailureDrainTimeout, time.Since(started))
	})
}

func TestOpenAICPSHTTPFrameLineLimitsAcrossReaderChunks(t *testing.T) {
	reader := bufio.NewReaderSize(strings.NewReader(strings.Repeat("x", 8192)+"\n"), 32)
	_, err := readOpenAICPSHTTPFrameLine(reader, 1024)
	require.ErrorContains(t, err, "exceeds limit")
	line, err := readOpenAICPSHTTPFrameLine(bufio.NewReader(strings.NewReader("data: {}\n")), 64)
	require.NoError(t, err)
	require.Equal(t, "data: {}\n", string(line))
}

func TestOpenAICPSWSLargeNewChainUsesCPSHTTPBeforeSending(t *testing.T) {
	body := []byte(`{"type":"response.create","model":"gpt-5.5","stream":true,"future":"` + strings.Repeat("x", openAICPSLargeWSBody) + `"}`)
	_, httpUpstream, _, _, _ := cpsHTTPFixture(t, body, cpsHTTPStream)
	wsUpstream := newStagedPassthroughConn()
	svc := cpsWSService(wsUpstream)
	svc.httpUpstream = httpUpstream
	results := make(chan *OpenAIForwardResult, 1)
	hooks := &OpenAIWSIngressHooks{AfterTurn: func(_ int, result *OpenAIForwardResult, err error) {
		if err == nil {
			results <- result
		}
	}}
	server, done := startPassthroughLifecycleServer(t, t.Context(), svc, cpsWSAccount(), hooks)
	defer server.Close()
	client := dialPassthroughLifecycleClientWithPayload(t, server, string(body))
	defer client.CloseNow()
	for i := 0; i < 2; i++ {
		_, err := readPassthroughLifecycleFrame(t, client, 5*time.Second)
		if err != nil {
			select {
			case cause := <-done:
				t.Logf("CPS relay failure: %v", cause)
			default:
				t.Log("CPS relay has not returned")
			}
		}
		require.NoError(t, err)
	}
	select {
	case result := <-results:
		require.Equal(t, "resp_cps_http", result.ResponseID)
		require.Equal(t, 8, result.Usage.InputTokens)
	case <-time.After(5 * time.Second):
		t.Fatal("large CPS HTTP turn did not settle")
	}
	require.Empty(t, wsUpstream.writes)
	require.Len(t, httpUpstream.requests, 1)
	forwarded := cpsDecodeRequest(t, httpUpstream.lastReq)
	require.Equal(t, openAICPSLargeWSBody, len(gjson.GetBytes(forwarded, "future").String()))
	require.False(t, gjson.GetBytes(forwarded, "type").Exists())
	require.Equal(t, chatgptCodexURL, httpUpstream.lastReq.URL.String())
	require.NoError(t, client.Close(coderws.StatusNormalClosure, "done"))
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("large CPS relay did not stop")
	}
}

func TestOpenAICPSWSLargeExactContinuationNeverOpensAnotherTransport(t *testing.T) {
	s, _, a, c, _ := cpsHTTPFixture(t, nil, "")
	_, _, _, _, _, err := s.openOpenAICPSIngressTransport(t.Context(), c, a, "token", []byte(`{"type":"response.create","model":"gpt-5.5","previous_response_id":"resp_old","future":"`+strings.Repeat("x", openAICPSLargeWSBody)+`"}`))
	require.ErrorContains(t, err, "large continuation requires complete context")
}
