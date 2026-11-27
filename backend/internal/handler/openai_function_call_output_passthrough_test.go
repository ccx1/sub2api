//go:build unit

package handler

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func TestValidateFunctionCallOutputRequestMissingCallIDDefersToUpstream(t *testing.T) {
	for _, field := range []string{"", `,"call_id":""`, `,"call_id":" \t\n"`, `,"call_id":null`} {
		t.Run(field, func(t *testing.T) {
			body := []byte(`{"input":[{"type":"function_call_output","name":"read_file","output":"contents"` + field + `}]}`)
			original := string(body)
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			core, logs := observer.New(zap.WarnLevel)
			h := &OpenAIGatewayHandler{}

			require.True(t, h.validateFunctionCallOutputRequest(c, body, zap.New(core)))
			require.False(t, c.Writer.Written())
			require.Equal(t, original, string(body))
			require.Equal(t, 1, logs.FilterMessage("openai.function_call_output_validation_bypassed").Len())
		})
	}
}

func TestValidateFunctionCallOutputRequestMissingCallIDPreservesReferenceCheck(t *testing.T) {
	for _, outputType := range []string{"function_call_output", "custom_tool_call_output", "tool_search_output", "mcp_tool_call_output"} {
		for _, reference := range []string{"", `,{"type":"item_reference","id":"call_orphan"}`, `,{"type":"item_reference","id":"call_other"}`} {
			t.Run(outputType+reference, func(t *testing.T) {
				body := []byte(`{"input":[{"type":"function_call_output","output":"standalone"},{"type":"` + outputType + `","call_id":"call_orphan","output":"result"}` + reference + `]}`)
				original := string(body)
				rec := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(rec)
				h := &OpenAIGatewayHandler{}
				wantAllowed := strings.Contains(reference, `"id":"call_orphan"`)

				require.Equal(t, wantAllowed, h.validateFunctionCallOutputRequest(c, body, zap.NewNop()))
				require.Equal(t, original, string(body))
				if wantAllowed {
					require.False(t, c.Writer.Written())
				} else {
					require.Equal(t, http.StatusBadRequest, rec.Code)
					require.Contains(t, rec.Body.String(), "requires item_reference")
				}
			})
		}
	}
}

type functionCallOutputHTTPUpstream struct {
	service.HTTPUpstream
	status   int
	response string
	inputs   []string
}

func (u *functionCallOutputHTTPUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	u.inputs = append(u.inputs, gjson.GetBytes(body, "input").Raw)
	return &http.Response{
		StatusCode: u.status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(u.response)),
	}, nil
}

func TestOpenAIResponsesMissingCallIDReachesUpstream(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusBadRequest} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			upstream := &functionCallOutputHTTPUpstream{status: status, response: `{"id":"resp_test","object":"response","status":"completed","output":[],"usage":{"input_tokens":1,"output_tokens":1}}`}
			if status == http.StatusBadRequest {
				upstream.response = `{"error":{"type":"invalid_request_error","message":"upstream rejected orphan tool output"}}`
			}
			h := newOpenAIResponsesFailoverTestHandler(t, upstream, service.Account{
				ID: 1, Name: "tool-output-test", Platform: service.PlatformOpenAI,
				Type: service.AccountTypeAPIKey, Status: service.StatusActive, Schedulable: true,
				Credentials: map[string]any{"api_key": "test-key"},
			})
			c, rec := newOpenAIResponsesFailoverTestContext(t, nil)
			body := `{"model":"gpt-5.1","stream":false,"input":[{"type":"function_call_output","name":"read_file","output":"contents"}]}`
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")

			h.Responses(c)

			require.Len(t, upstream.inputs, 1)
			require.JSONEq(t, gjson.Get(body, "input").Raw, upstream.inputs[0])
			require.Equal(t, status, rec.Code)
			if status == http.StatusBadRequest {
				require.Contains(t, rec.Body.String(), "upstream rejected orphan tool output")
			}
		})
	}
}
