package service

import (
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"io"
)

func deliverOpenAINonStreamingBody(c *gin.Context, status int, contentType string, body []byte) error {
	if gjson.ValidBytes(body) {
		if err := observeOpenAIAgentRecoveryOutput(c, body, false); err != nil {
			return err
		}
	} else {
		var observeErr error
		forEachOpenAISSEFrame(string(body), func(_ string, data []byte) {
			if observeErr == nil {
				observeErr = observeOpenAIAgentRecoveryOutput(c, data, true)
			}
		})
		if observeErr != nil {
			return observeErr
		}
	}
	if writeOpenAICompactSSEBridge(c, status, body) {
		return nil
	}
	c.Status(status)
	c.Header("Content-Type", contentType)
	n, err := c.Writer.Write(body)
	if err == nil && n != len(body) {
		err = io.ErrShortWrite
	}
	return err
}
