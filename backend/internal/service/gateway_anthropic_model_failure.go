package service

import (
	"bytes"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const AnthropicModelUnavailableReason GatewayFailureReason = "anthropic_model_unavailable"

// 仅明确模型拒绝允许换号，站点路径 404 继续保留原有处理。
func (s *GatewayService) anthropicModelNotFoundFailover(c *gin.Context, account *Account, resp *http.Response) *UpstreamFailoverError {
	if account == nil || account.Platform != PlatformAnthropic || resp == nil || resp.StatusCode != http.StatusNotFound || resp.Body == nil {
		return nil
	}
	body, err := s.readUpstreamErrorBody(resp)
	_ = resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(body))
	if err != nil || !gjson.ValidBytes(body) {
		return nil
	}
	message, code := extractUpstreamErrorMessage(body), extractUpstreamErrorCode(body)
	kind := gjson.GetBytes(body, "error.type").String()
	if !IsOpsModelCapabilityRejection(resp.StatusCode, 0, message) && code != "model_not_found" && kind != "model_not_found" && code != "model_not_supported" && kind != "model_not_supported" {
		return nil
	}
	appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
		Platform: account.Platform, AccountID: account.ID, AccountName: account.Name,
		ProxyID: opsUpstreamProxyID(account), ProxyName: opsUpstreamProxyName(account),
		Kind: "failover", UpstreamStatusCode: resp.StatusCode, UpstreamRequestID: resp.Header.Get("x-request-id"),
		Message: sanitizeUpstreamErrorMessage(message),
	})
	return &UpstreamFailoverError{StatusCode: resp.StatusCode, ResponseBody: body, Reason: AnthropicModelUnavailableReason}
}
