package service

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

type openAIResponsesStatelessFieldError struct {
	Field string
}

func (e *openAIResponsesStatelessFieldError) Error() string {
	return fmt.Sprintf("%s is not supported by this stateless Responses upstream; send standalone input instead", e.Field)
}

func openAICNResponsesConversationError(account *Account, body []byte) *openAIResponsesStatelessFieldError {
	if account == nil || !account.UsesNativeCNResponses() || account.QwenSessionCacheEnabled() {
		return nil
	}
	conversation := gjson.GetBytes(body, "conversation")
	if conversation.Exists() && conversation.Type != gjson.Null {
		return &openAIResponsesStatelessFieldError{Field: "conversation"}
	}
	return nil
}

func respondOpenAIStatelessFieldError(c *gin.Context, err *openAIResponsesStatelessFieldError) {
	if c == nil || c.Writer == nil || err == nil {
		return
	}
	MarkResponseCommitted(c)
	if StopOpenAICompactSSEKeepaliveCommitted(c) ||
		(c.Writer.Written() && strings.HasPrefix(c.Writer.Header().Get("Content-Type"), "text/event-stream")) {
		writeOpenAICompactSSEFailureMessage(c, http.StatusBadRequest, "invalid_request_error", err.Error())
		return
	}
	c.JSON(http.StatusBadRequest, gin.H{
		"error": gin.H{"type": "invalid_request_error", "message": err.Error(), "param": err.Field},
	})
}
