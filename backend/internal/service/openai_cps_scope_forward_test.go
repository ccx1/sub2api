package service

import (
	"context"
	"testing"
	"time"

	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const cpsScopeImageBody = `{"model":"gpt-5.5","stream":true,"input":"draw","tools":[{"type":"image_generation","model":"gpt-image-2","size":"1024x1024"}],"tool_choice":{"type":"image_generation"}}`
const cpsScopeImageFinal = `{"type":"response.completed","response":{"id":"resp_image_scope","model":"gpt-5.4","output":[{"type":"image_generation_call","id":"image_1","result":"AA==","size":"1024x1024"}],"usage":{"input_tokens":8,"output_tokens":2}}}`

func TestOpenAICPSImageHTTPKeepsOriginalProtocolMappingAndBilling(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		s, upstream, account, c, _ := cpsHTTPFixture(t, []byte(cpsScopeImageBody), "data: "+cpsScopeImageFinal+"\n\n")
		account.Extra[OpenAICPSEnabledExtraKey] = enabled
		account.Credentials["model_mapping"] = map[string]any{"gpt-5.5": "gpt-5.4", "gpt-image-2": "gpt-image-2"}
		result, err := s.Forward(context.Background(), c, account, []byte(cpsScopeImageBody))
		require.NoError(t, err)
		if enabled {
			require.Equal(t, "gpt-5.5", gjson.GetBytes(cpsDecodeRequest(t, upstream.lastReq), "model").String())
			require.NotEmpty(t, upstream.lastReq.Header.Get("Content-Encoding"))
			require.True(t, openAICPSBypassed(upstream.lastReq.Context()))
			require.True(t, AstraTicketBorrowingDisabled(upstream.lastReq.Context()))
		} else {
			require.Equal(t, "gpt-5.4", gjson.GetBytes(upstream.lastBody, "model").String())
			require.Empty(t, upstream.lastReq.Header.Get("Content-Encoding"))
			require.False(t, openAICPSBypassed(upstream.lastReq.Context()))
			require.False(t, AstraTicketBorrowingDisabled(upstream.lastReq.Context()))
		}
		require.Equal(t, 1, result.ImageCount)
		require.Equal(t, "gpt-image-2", result.BillingModel)
		require.Equal(t, "1K", result.ImageSize)
		require.Equal(t, "1024x1024", result.ImageInputSize)
		require.Equal(t, enabled, account.IsOpenAICPSModeEnabled())
	}
}

func TestOpenAICPSImageWSFirstTurnUsesOriginalImageBilling(t *testing.T) {
	gin.SetMode(gin.TestMode)
	upstream := newStagedPassthroughConn()
	svc := cpsWSService(upstream)
	results := make(chan *OpenAIForwardResult, 1)
	hooks := &OpenAIWSIngressHooks{AfterTurn: func(_ int, result *OpenAIForwardResult, err error) {
		if err == nil {
			results <- result
		}
	}}
	account := cpsWSAccount()
	account.Credentials["model_mapping"] = map[string]any{"gpt-5.5": "gpt-5.5", "gpt-image-2": "gpt-image-2"}
	server, done := startPassthroughLifecycleServer(t, t.Context(), svc, account, hooks)
	defer server.Close()
	client := dialPassthroughLifecycleClientWithPayload(t, server, `{"type":"response.create","model":"gpt-5.5","input":"draw","tools":[{"type":"image_generation","model":"gpt-image-2","size":"1024x1024"}],"tool_choice":{"type":"image_generation"}}`)
	defer client.CloseNow()
	select {
	case <-upstream.writes:
	case err := <-done:
		t.Fatalf("image turn was rejected before provider send: %v", err)
	case <-time.After(2 * time.Second):
		t.Fatal("image turn did not reach provider")
	}
	upstream.Send(cpsScopeImageFinal)
	frame, err := readPassthroughLifecycleFrame(t, client, 3*time.Second)
	require.NoError(t, err)
	require.Contains(t, string(frame), "resp_image_scope")
	select {
	case result := <-results:
		require.Equal(t, "gpt-image-2", result.BillingModel)
		require.Equal(t, "1K", result.ImageSize)
		require.Equal(t, "1024x1024", result.ImageInputSize)
		require.Equal(t, 1, result.ImageCount)
	case <-time.After(3 * time.Second):
		t.Fatal("original image turn was not settled")
	}
	require.True(t, account.IsOpenAICPSModeEnabled())
	require.NoError(t, client.Close(coderws.StatusNormalClosure, "done"))
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("image websocket did not stop")
	}
}

func TestOpenAICPSChatWSCanSendLaterImageTurn(t *testing.T) {
	upstream := newStagedPassthroughConn()
	server, done := startPassthroughLifecycleServer(t, t.Context(), cpsWSService(upstream), cpsWSAccount())
	defer server.Close()
	client := dialCPSLifecycleClient(t, server)
	defer client.CloseNow()
	requirePassthroughUpstreamWrite(t, upstream, 2*time.Second)
	upstream.Send(`{"type":"response.completed","response":{"id":"resp_chat","usage":{"input_tokens":1,"output_tokens":1}}}`)
	_, err := readPassthroughLifecycleFrame(t, client, 2*time.Second)
	require.NoError(t, err)
	require.NoError(t, client.Write(t.Context(), coderws.MessageText, []byte(`{"type":"response.create","model":"gpt-5.5","tools":[{"type":"image_generation"}]} `)))
	require.Contains(t, string(requirePassthroughUpstreamWrite(t, upstream, 2*time.Second)), "image_generation")
	upstream.Send(`{"type":"response.completed","response":{"id":"resp_image","output":[{"type":"image_generation_call","result":"AA==","size":"1024x1024"}],"usage":{"input_tokens":1,"output_tokens":1}}}`)
	_, err = readPassthroughLifecycleFrame(t, client, 2*time.Second)
	require.NoError(t, err)
	require.NoError(t, client.Close(coderws.StatusNormalClosure, "done"))
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("image turn did not finish")
	}
}
