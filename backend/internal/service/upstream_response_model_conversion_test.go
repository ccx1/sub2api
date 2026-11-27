//go:build unit

package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func conversionModelContext() (*gin.Context, *httptest.ResponseRecorder) {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	return c, rec
}

type conversionBrokenRead struct {
	io.Reader
}

func (r conversionBrokenRead) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if err == io.EOF {
		return n, errors.New("synthetic upstream read failure")
	}
	return n, err
}

func TestChatFallbackConversionsPreserveModelOnSuccessAndReadFailure(t *testing.T) {
	chunk := `data: {"id":"cc","object":"chat.completion.chunk","model":"actual-provider-model","choices":[{"index":0,"delta":{"role":"assistant","content":"hello"},"finish_reason":null}]}` + "\n\n"
	for _, failed := range []bool{false, true} {
		for _, protocol := range []string{"messages", "responses"} {
			t.Run(protocol+"_"+map[bool]string{false: "ok", true: "error"}[failed], func(t *testing.T) {
				c, _ := conversionModelContext()
				beginUpstreamResponseModelObservation(c)
				svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig()}
				resp := conversionModelResponse(chunk + "data: [DONE]\n\n")
				if failed {
					resp.Body = io.NopCloser(conversionBrokenRead{Reader: strings.NewReader(chunk)})
				}
				var result *OpenAIForwardResult
				var err error
				if protocol == "messages" {
					result, err = svc.streamChatCompletionsAsAnthropic(c, resp, nil, "client-alias", "billing-model", "sent-model", nil, nil, time.Now())
				} else {
					result, err = svc.streamChatCompletionsAsResponses(c, resp, nil, "client-alias", nil, nil, false, nil, "billing-model", "sent-model", nil, nil, false, time.Now())
				}
				if failed {
					require.Error(t, err)
				} else {
					require.NoError(t, err)
				}
				require.NotNil(t, result)
				require.Equal(t, "actual-provider-model", result.UpstreamResponseModel)
				require.Equal(t, "client-alias", result.Model)
				require.Equal(t, "billing-model", result.BillingModel)
				require.Equal(t, "sent-model", result.UpstreamModel)
			})
		}
	}
}

func conversionModelResponse(wire string) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(wire))}
}

func TestAnthropicConversionsPreserveObservedModel(t *testing.T) {
	gin.SetMode(gin.TestMode)
	wire := strings.Replace(miniAnthropicSSEStream(), `"model":"glm-4.7"`, `"model":"actual-provider-model"`, 1)
	for _, stream := range []bool{false, true} {
		for _, protocol := range []string{"chat", "responses"} {
			t.Run(protocol+"_"+map[bool]string{false: "buffered", true: "streaming"}[stream], func(t *testing.T) {
				c, rec := conversionModelContext()
				svc := newNativeAnthropicHangTestService(5)
				resp := conversionModelResponse(wire)
				var result *OpenAIForwardResult
				var err error
				if protocol == "chat" && stream {
					result, err = svc.handleCCStreamingFromNativeAnthropic(resp, c, "client-alias", "billing-model", "sent-model", nil, time.Now())
				} else if protocol == "chat" {
					result, err = svc.handleCCBufferedFromNativeAnthropic(resp, c, "client-alias", "billing-model", "sent-model", nil, time.Now())
				} else if stream {
					result, err = svc.handleResponsesStreamingFromNativeAnthropic(resp, c, "client-alias", "billing-model", "sent-model", nil, time.Now(), apicompat.ResponsesClientToolMapping{})
				} else {
					result, err = svc.handleResponsesBufferedFromNativeAnthropic(resp, c, "client-alias", "billing-model", "sent-model", nil, time.Now(), apicompat.ResponsesClientToolMapping{})
				}
				require.NoError(t, err)
				require.Equal(t, "actual-provider-model", result.UpstreamResponseModel)
				require.Equal(t, "client-alias", result.Model)
				require.Equal(t, "billing-model", result.BillingModel)
				require.Equal(t, "sent-model", result.UpstreamModel)
				require.Contains(t, rec.Body.String(), "client-alias")
				require.NotContains(t, rec.Body.String(), "actual-provider-model")
			})
		}
	}
}

func TestGatewayConversionsPreserveObservedModel(t *testing.T) {
	wire := strings.Replace(miniAnthropicSSEStream(), `"model":"glm-4.7"`, `"model":"actual-provider-model"`, 1)
	for _, stream := range []bool{false, true} {
		for _, protocol := range []string{"chat", "responses"} {
			t.Run(protocol+"_"+map[bool]string{false: "buffered", true: "streaming"}[stream], func(t *testing.T) {
				c, _ := conversionModelContext()
				svc := &GatewayService{}
				resp := conversionModelResponse(wire)
				var result *ForwardResult
				var err error
				if protocol == "chat" && stream {
					result, err = svc.handleCCStreamingFromAnthropic(resp, c, "client-alias", "sent-model", nil, time.Now())
				} else if protocol == "chat" {
					result, err = svc.handleCCBufferedFromAnthropic(resp, c, "client-alias", "sent-model", nil, time.Now())
				} else if stream {
					result, err = svc.handleResponsesStreamingResponse(resp, c, "client-alias", "sent-model", nil, time.Now(), apicompat.ResponsesClientToolMapping{})
				} else {
					result, err = svc.handleResponsesBufferedStreamingResponse(resp, c, "client-alias", "sent-model", nil, time.Now(), apicompat.ResponsesClientToolMapping{})
				}
				require.NoError(t, err)
				require.Equal(t, "actual-provider-model", result.UpstreamResponseModel)
				require.Equal(t, "client-alias", result.Model)
				require.Equal(t, "sent-model", result.UpstreamModel)
			})
		}
	}
}

func TestNativeMessagesPreserveObservedModelOnSuccessAndReadFailure(t *testing.T) {
	for _, variant := range []string{"buffered", "streaming", "broken"} {
		t.Run(variant, func(t *testing.T) {
			c, rec := conversionModelContext()
			svc := newNativeAnthropicHangTestService(5)
			resp := nativeAnthropicBufferedResponse()
			var result *OpenAIForwardResult
			var err error
			if variant == "buffered" {
				result, err = svc.handleNativeAnthropicBufferedResponse(context.Background(), resp, c, nativeAnthropicTestAccount(), "client-alias", "billing-model", "sent-model", nil, time.Now())
			} else {
				resp = nativeAnthropicStreamResponse()
				if variant == "broken" {
					wire := "event: message_start\ndata: " + `{"type":"message_start","message":{"model":"k3","usage":{"input_tokens":93}}}` + "\n\n"
					resp.Body = io.NopCloser(conversionBrokenRead{Reader: strings.NewReader(wire)})
				}
				result, err = svc.handleNativeAnthropicStreamingResponse(context.Background(), resp, c, nativeAnthropicTestAccount(), "client-alias", "billing-model", "sent-model", nil, time.Now())
			}
			if variant == "broken" {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			require.NotNil(t, result)
			require.Equal(t, "k3", result.UpstreamResponseModel)
			require.Equal(t, "client-alias", result.Model)
			require.Equal(t, "billing-model", result.BillingModel)
			require.Equal(t, "sent-model", result.UpstreamModel)
			require.Contains(t, rec.Body.String(), "k3", "native passthrough must keep the provider payload")
		})
	}
}

func TestBufferedChatFallbackConversionsPreserveObservedModel(t *testing.T) {
	for _, protocol := range []string{"messages", "responses"} {
		t.Run(protocol, func(t *testing.T) {
			c, rec := conversionModelContext()
			beginUpstreamResponseModelObservation(c)
			svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig()}
			resp := conversionModelResponse(`{"id":"cc","object":"chat.completion","model":"actual-provider-model","choices":[{"index":0,"message":{"role":"assistant","content":"hello"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`)
			var result *OpenAIForwardResult
			var err error
			if protocol == "messages" {
				result, err = svc.bufferChatCompletionsAsAnthropic(c, resp, nil, "client-alias", "billing-model", "sent-model", nil, nil, time.Now())
			} else {
				result, err = svc.bufferChatCompletionsAsResponses(c, resp, nil, "client-alias", nil, nil, false, nil, "billing-model", "sent-model", nil, nil, false, time.Now(), false)
			}
			require.NoError(t, err)
			require.Equal(t, "actual-provider-model", result.UpstreamResponseModel)
			require.Equal(t, "client-alias", result.Model)
			require.Equal(t, "billing-model", result.BillingModel)
			require.Equal(t, "sent-model", result.UpstreamModel)
			require.Contains(t, rec.Body.String(), "client-alias")
			require.NotContains(t, rec.Body.String(), "actual-provider-model")
		})
	}
}
