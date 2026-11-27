//go:build unit

package service

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestPassthroughCompactCapacityCodeAllWriters(t *testing.T) {
	for _, code := range []string{"server_is_overloaded", "slow_down", "SERVER_IS_OVERLOADED"} {
		for name, write := range map[string]func(*gin.Context){
			"message": func(c *gin.Context) {
				writeOpenAICompactSSEFailureMessage(c, http.StatusServiceUnavailable, code, "capacity")
			},
			"param": func(c *gin.Context) {
				writeOpenAICompactSSEFailureMessageParam(c, http.StatusServiceUnavailable, code, "capacity", "input[1]")
			},
			"code": func(c *gin.Context) {
				writeOpenAICompactSSEFailureWithCode(c, http.StatusServiceUnavailable, code, "capacity")
			},
		} {
			t.Run(code+"/"+name, func(t *testing.T) {
				recorder := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(recorder)
				write(c)
				events := parseCompactBridgeSSE(t, recorder.Body.String())
				require.Len(t, events, 1)
				require.Equal(t, "response.failed", events[0][0])
				require.Equal(t, openAICapacityShedRetryableClientCode, gjson.Get(events[0][1], "response.error.code").String())
				require.Greater(t, gjson.Get(events[0][1], "response.created_at").Int(), int64(0))
				if name == "param" {
					require.Equal(t, "input[1]", gjson.Get(events[0][1], "response.error.param").String())
				}
				value, ok := c.Get(OpsStreamErrorKey)
				require.True(t, ok)
				mark, ok := value.(OpsStreamError)
				require.True(t, ok)
				require.Equal(t, http.StatusServiceUnavailable, mark.IntendedStatus)
			})
		}
	}
}
