package service

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestQueueKeepaliveErrorsRemainReadableByProtocol(t *testing.T) {
	for _, tc := range []struct {
		name string
		write func(*gin.Context, int, string, string)
		responses bool
	}{
		{name: "chat", write: writeChatCompletionsError},
		{name: "anthropic_chat_bridge", write: writeGatewayCCError},
		{name: "responses_bridge", write: writeResponsesError, responses: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, committed := range []bool{false, true} {
				rec := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(rec)
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
				if committed {
					c.Header("Content-Type", "text/event-stream")
					_, err := c.Writer.WriteString(": ping\n\n")
					require.NoError(t, err)
					c.Writer.Flush()
				}
				tc.write(c, http.StatusBadGateway, "upstream_error", "visible failure")
				if !committed {
					require.Equal(t, http.StatusBadGateway, rec.Code)
					require.Contains(t, rec.Header().Get("Content-Type"), "application/json")
					require.Contains(t, rec.Body.String(), `"error":`)
					continue
				}
				require.Equal(t, http.StatusOK, rec.Code)
				require.Contains(t, rec.Header().Get("Content-Type"), "text/event-stream")
				body := strings.TrimPrefix(rec.Body.String(), ": ping\n\n")
				require.Contains(t, body, "data:")
				require.Contains(t, body, `"visible failure"`)
				if tc.responses {
					require.Contains(t, body, "event:error")
					require.Contains(t, body, `"code":"upstream_error"`)
				} else {
					require.Contains(t, body, "data: [DONE]\n\n")
					require.Contains(t, body, `"type":"upstream_error"`)
				}
			}
		})
	}
}
