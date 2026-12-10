package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/net/http2"
)

type openAIConsumedHTTP2ResetError struct{ error }

func (e *openAIConsumedHTTP2ResetError) Unwrap() error { return e.error }

// 只接受传输层真实StreamError。Go标准库的HTTP/2错误支持As到x/net同型错误，
// 上游SSE正文或普通同文案字符串都不能提供“已提交后对端reset”的证据。
func isOpenAIConsumedHTTP2PeerReset(err error) bool {
	if err == nil || !shouldClassifyOpenAIUpstreamStreamReadError(err) {
		return false
	}
	var semantic *UpstreamFailoverError
	var images *OpenAIImagesUpstreamError
	if errors.As(err, &semantic) || errors.As(err, &images) {
		return false
	}
	var stream http2.StreamError
	return errors.As(err, &stream) && stream.Cause != nil && stream.Cause.Error() == "received from peer"
}

func terminateOpenAIConsumedHTTP2PeerReset(ctx context.Context, c *gin.Context, account *Account, err error) (error, bool) {
	return terminateOpenAIConsumedHTTP2PeerResetWithClientState(ctx, c, account, err, false)
}

func terminateOpenAIConsumedHTTP2PeerResetWithClientState(ctx context.Context, c *gin.Context, account *Account, err error, clientDisconnected bool) (error, bool) {
	if !isOpenAIConsumedHTTP2PeerReset(err) {
		return nil, false
	}
	classified := &openAIConsumedHTTP2ResetError{newOpenAIUpstreamStreamReadError(err)}
	if c == nil || c.Writer == nil || clientDisconnected || OpenAIHeaderWaitDisconnected(c) || ctx != nil && ctx.Err() != nil || c.Request != nil && c.Request.Context().Err() != nil {
		return classified, true
	}
	const message = "Upstream HTTP/2 stream was reset after request submission; execution status is unknown and the request was not replayed"
	if _, exists := GetOpsStreamError(c); exists {
		return classified, true
	}
	setOpsUpstreamError(c, 0, message, "")
	event := OpsUpstreamErrorEvent{Kind: "transport_error", Message: message, ProxyID: opsUpstreamProxyID(account), ProxyName: opsUpstreamProxyName(account)}
	if account != nil {
		event.Platform, event.AccountID, event.AccountName = account.Platform, account.ID, account.Name
	}
	appendOpsUpstreamError(c, event)
	MarkOpsStreamErrorValue(c, OpsStreamError{ErrType: "upstream_error", Code: OpenAIUpstreamHTTP2StreamErrorCode, Message: message,
		IntendedStatus: http.StatusBadGateway, CountTowardsSLA: true, NonStream: !c.GetBool("ops_stream")})
	if IsResponseCommitted(c) {
		return classified, true
	}
	StopOpenAICompactSSEKeepaliveCommitted(c)
	MarkResponseCommitted(c)
	payload := gin.H{"error": gin.H{"type": "upstream_error", "code": OpenAIUpstreamHTTP2StreamErrorCode, "message": message}}
	if gatewaySSEStarted(c) {
		if c.Request != nil && strings.Contains(c.Request.URL.Path, "/responses") {
			source, _ := marshalOpenAIUpstreamJSON(payload)
			_, _ = fmt.Fprint(c.Writer, buildOpenAIResponseFailedSSE("", c.GetString("ops_model"), time.Now().Unix(), source, message))
		} else {
			c.SSEvent("error", payload)
		}
		c.Writer.Flush()
	} else {
		c.Header("Content-Type", "application/json")
		c.JSON(http.StatusBadGateway, payload)
	}
	return classified, true
}
