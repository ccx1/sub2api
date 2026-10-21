package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	openaiwsv2 "github.com/Wei-Shaw/sub2api/internal/service/openai_ws_v2"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func newCPSWSAccountingRuntime() *openAICPSWSTurnRuntime {
	s := &OpenAIGatewayService{}
	r := &openAICPSWSTurnRuntime{service: s, ctx: context.Background(), account: cpsWSAccount(),
		meta: newOpenAIWSPassthroughUsageMeta("gpt-5.1", nil), ttftMode: s.openAITTFTMode(context.Background())}
	r.c, _ = gin.CreateTestContext(httptest.NewRecorder())
	r.c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
	r.resetAccounting()
	start := time.Now().Add(-50 * time.Millisecond)
	r.turnStartedAt.Store(&start)
	return r
}

func TestOpenAICPSWSAccountingHonorsTTFTMode(t *testing.T) {
	previous, _ := gatewayForwardingCache.Load().(*cachedGatewayForwardingSettings)
	if previous == nil {
		previous = &cachedGatewayForwardingSettings{}
	}
	t.Cleanup(func() { gatewayForwardingCache.Store(previous) })
	for _, mode := range []string{OpenAITTFTModeSemantic, OpenAITTFTModeVisible} {
		t.Run(mode, func(t *testing.T) {
			gatewayForwardingCache.Store(&cachedGatewayForwardingSettings{openAITTFTMode: mode})
			r := newCPSWSAccountingRuntime()
			r.observeAccounting([]byte(`{"type":"response.output_item.added","item":{"type":"reasoning","summary":[]}}`), "response.output_item.added")
			if mode == OpenAITTFTModeVisible {
				require.Nil(t, r.firstTokenMs)
			} else {
				require.NotNil(t, r.firstTokenMs)
			}
			r.observeAccounting([]byte(`{"type":"response.output_text.delta","delta":"visible answer"}`), "response.output_text.delta")
			result := r.turnResult(openaiwsv2.RelayTurnResult{}, http.Header{})
			require.NotNil(t, result.FirstTokenMs)
			require.GreaterOrEqual(t, *result.FirstTokenMs, 50)
			r.resetAccounting()
			require.Nil(t, r.firstTokenMs)
		})
	}
}

func TestOpenAICPSWSAccountingRequiresValidUsage(t *testing.T) {
	for _, body := range []string{
		`{"type":"response.completed","response":{}}`,
		`{"type":"response.completed","response":{"usage":null}}`,
		`{"type":"response.completed","response":{"usage":[]}}`,
		`not JSON`,
	} {
		r := newCPSWSAccountingRuntime()
		r.observeAccounting([]byte(body), "response.completed")
		require.False(t, r.usageSeen, body)
		require.True(t, r.turnResult(openaiwsv2.RelayTurnResult{}, nil).UsageUnavailable, body)
	}
	r := newCPSWSAccountingRuntime()
	r.observeAccounting([]byte(`{"type":"response.completed","response":{"usage":{"input_tokens":0,"output_tokens":0}}}`), "response.completed")
	require.True(t, r.usageSeen, "explicit numeric zero is authoritative")
	require.False(t, r.turnResult(openaiwsv2.RelayTurnResult{}, nil).UsageUnavailable)
}

func TestOpenAICPSWSAccountingPreservesProgressiveUsageAndResetsBetweenTurns(t *testing.T) {
	r := newCPSWSAccountingRuntime()
	r.observeAccounting([]byte(`{"type":"response.in_progress","response":{"usage":{"input_tokens":10,"output_tokens":4}}}`), "response.in_progress")
	r.observeAccounting([]byte(`{"type":"response.completed","response":{"usage":{}}}`), "response.completed")
	require.True(t, r.usageSeen)
	require.Equal(t, 10, r.observedUsage.InputTokens)
	require.Equal(t, 4, r.observedUsage.OutputTokens)
	r.observeAccounting([]byte(`{"type":"response.completed","response":{"usage":{"input_tokens":3,"output_tokens":2}}}`), "response.completed")
	require.Equal(t, 3, r.observedUsage.InputTokens)
	require.Equal(t, 2, r.observedUsage.OutputTokens)
	r.resetAccounting()
	require.False(t, r.usageSeen)
	require.Zero(t, r.observedUsage.InputTokens)
	require.Zero(t, r.images.Count())
}

func TestOpenAICPSWSAccountingKeepsPartialImageOnDisconnect(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, withUsage := range []bool{false, true} {
		t.Run(map[bool]string{false: "usage unavailable", true: "authoritative progressive usage"}[withUsage], func(t *testing.T) {
			upstream := newStagedPassthroughConn()
			type settlement struct {
				result *OpenAIForwardResult
				err    error
			}
			settled := make(chan settlement, 2)
			var calls atomic.Int32
			hooks := &OpenAIWSIngressHooks{AfterTurn: func(_ int, result *OpenAIForwardResult, err error) {
				calls.Add(1)
				settled <- settlement{result, err}
			}}
			server, done := startPassthroughLifecycleServer(t, context.Background(), cpsWSService(upstream), cpsWSAccount(), hooks)
			defer server.Close()
			client := dialCPSLifecycleClient(t, server)
			defer client.CloseNow()
			requirePassthroughUpstreamWrite(t, upstream, 2*time.Second)
			upstream.Send(`{"type":"response.created","response":{"id":"resp_partial","model":"gpt-5.1"}}`)
			_, err := readPassthroughLifecycleFrame(t, client, 2*time.Second)
			require.NoError(t, err)
			usage := ""
			if withUsage {
				usage = `,"usage":{"input_tokens":5,"output_tokens":2}`
			}
			image := `{"type":"response.output_item.done","response_id":"resp_partial","item":{"id":"image_1","type":"image_generation_call","result":"AA==","size":"1024x1024"}` + usage + `}`
			upstream.Send(image)
			frame, err := readPassthroughLifecycleFrame(t, client, 2*time.Second)
			require.NoError(t, err)
			require.Equal(t, image, string(frame))
			upstream.Fail(io.EOF)
			select {
			case completion := <-settled:
				require.Error(t, completion.err)
				require.NotNil(t, completion.result)
				require.Equal(t, "resp_partial", completion.result.ResponseID)
				require.Equal(t, 1, completion.result.ImageCount)
				require.Equal(t, []string{"1024x1024"}, completion.result.ImageOutputSizes)
				require.True(t, completion.result.streamReadIncomplete)
				require.False(t, completion.result.SucceededForScheduling())
				require.Equal(t, !withUsage, completion.result.UsageUnavailable)
				if withUsage {
					require.Equal(t, 5, completion.result.Usage.InputTokens)
					require.Equal(t, 2, completion.result.Usage.OutputTokens)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("partial CPS image was not settled on upstream disconnect")
			}
			select {
			case err := <-done:
				var failover *UpstreamFailoverError
				require.NotErrorAs(t, err, &failover)
			case <-time.After(3 * time.Second):
				t.Fatal("CPS websocket did not stop after upstream disconnect")
			}
			require.Equal(t, int32(1), calls.Load())
			require.Empty(t, upstream.writes)
		})
	}
}

func TestOpenAICPSWSAccountingRejectsAstraBoundaryChanges(t *testing.T) {
	for _, initial := range []string{"gpt-5.1", "gpt-6-astra"} {
		r := newCPSWSAccountingRuntime()
		r.account.Extra[OpenAICPSTicketEnabledExtraKey] = true
		r.service.cfg = &config.Config{}
		r.service.cfg.Gateway.CodexGatewayPin.Enabled = true
		r.service.cfg.Gateway.CodexGatewayPin.TargetAccountIDs = []int64{r.account.ID}
		r.binding = r.service.bindOpenAIWSHandshake(r.account, initial, nil)
		require.False(t, r.astraModelBoundaryChanged(initial))
		next := "gpt-6-astra"
		if initial == next {
			next = "gpt-5.1"
		}
		err := r.checkBinding(next, []byte(`{"type":"response.create"}`))
		require.ErrorContains(t, err, "cps_astra_route_requires_reconnect")
		r.account.Extra[OpenAICPSTicketEnabledExtraKey] = false
		require.False(t, r.astraModelBoundaryChanged(next))
		r.account.Extra[OpenAICPSTicketEnabledExtraKey] = true
		r.service.cfg.Gateway.CodexGatewayPin.Enabled = false
		require.False(t, r.astraModelBoundaryChanged(next))
		r.anchor = &codexWSAnchorTurn{cookie: "borrowed-route"}
		require.True(t, r.astraModelBoundaryChanged(next))
	}
}

func TestOpenAICPSWSImageAccountingUsesEachTurnRequest(t *testing.T) {
	r := newCPSWSAccountingRuntime()
	for _, turn := range []struct{ model, size, tier string }{
		{"gpt-image-2", "1024x1024", "1K"}, {"gpt-image-1", "2048x2048", "2K"},
	} {
		r.resetAccounting()
		request := []byte(`{"type":"response.create","model":"gpt-5.1","tools":[{"type":"image_generation","model":"` + turn.model + `","size":"` + turn.size + `"}]}`)
		require.NoError(t, r.checkRequest(1, request, "gpt-5.1"))
		r.observeAccounting([]byte(`{"type":"response.completed","response":{"output":[{"id":"image","type":"image_generation_call","result":"AA==","size":"`+turn.size+`"}],"usage":{"input_tokens":1,"output_tokens":1}}}`), "response.completed")
		result := r.turnResult(openaiwsv2.RelayTurnResult{}, nil)
		require.Equal(t, 1, result.ImageCount)
		require.Equal(t, turn.model, result.BillingModel)
		require.Equal(t, turn.size, result.ImageInputSize)
		require.Equal(t, turn.tier, result.ImageSize)
	}
	r.resetAccounting()
	require.NoError(t, r.checkRequest(3, []byte(`{"type":"response.create","model":"gpt-5.1"}`), "gpt-5.1"))
	require.Empty(t, r.turnResult(openaiwsv2.RelayTurnResult{}, nil).BillingModel)
}
