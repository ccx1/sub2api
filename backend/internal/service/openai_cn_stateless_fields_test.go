//go:build unit

package service

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestStatelessConversationGuardKeepsLocalSessionCache(t *testing.T) {
	for _, tc := range []struct {
		name     string
		platform string
		cache    bool
		denied   bool
	}{
		{name: "native OpenAI supports server conversation", platform: PlatformOpenAI},
		{name: "DeepSeek stateless", platform: PlatformDeepseek, denied: true},
		{name: "Ollama Cloud stateless", platform: PlatformOllamaCloud, denied: true},
		{name: "Qwen keeps its existing protocol scope", platform: PlatformQwen},
		{name: "Qwen local session cache", platform: PlatformQwen, cache: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			account := &Account{Platform: tc.platform, Type: AccountTypeAPIKey, Credentials: map[string]any{
				"api_protocol": APIProtocolResponses, qwenSessionCacheCredential: tc.cache,
			}}
			err := openAICNResponsesConversationError(account, []byte(`{"conversation":"conv_private","input":"hi"}`))
			if tc.denied {
				require.True(t, account.UsesNativeCNResponses())
				require.NotNil(t, err)
				require.Equal(t, "conversation", err.Field)
				require.NotContains(t, err.Error(), "conv_private")
			} else {
				require.Nil(t, err)
			}
			require.Nil(t, openAICNResponsesConversationError(account, []byte(`{"conversation":null,"input":"hi"}`)))
			require.Nil(t, openAICNResponsesConversationError(account, []byte(`{"input":"hi"}`)))
		})
	}
}

func TestStatelessConversationGuardWritesCommittedSSEFailure(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Writer.Header().Set("Content-Type", "text/event-stream")
	_, err := c.Writer.Write([]byte(": keepalive\n\n"))
	require.NoError(t, err)
	respondOpenAIStatelessFieldError(c, &openAIResponsesStatelessFieldError{Field: "conversation"})
	require.Equal(t, http.StatusOK, recorder.Code)
	require.True(t, IsResponseCommitted(c))
	require.Contains(t, recorder.Body.String(), "event: response.failed")
	require.Contains(t, recorder.Body.String(), "invalid_request_error")
}
