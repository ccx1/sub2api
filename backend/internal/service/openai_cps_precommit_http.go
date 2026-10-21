package service

import (
	"bytes"
	"io"
	"net/http"
	"strings"

	"github.com/tidwall/gjson"
)

// HTTP 失败也需明确拒绝证明；普通 5xx 和含执行结果的错误不能直接进入通用换号。
func openAICPSHTTPRejectionProof(status int, headers http.Header, payload []byte) *openAICPSReplayProof {
	if len(payload) > openAICPSPrecommitMaxBytes || len(bytes.TrimSpace(payload)) > 0 && bytes.HasPrefix(bytes.TrimSpace(payload), []byte("{")) && !gjson.ValidBytes(payload) {
		return nil
	}
	if usage, ok := extractOpenAICPSUsageFromJSONBytes(payload); ok && openAIUsageHasTokens(&usage) || openAICPSResponseHasSemanticOutput(payload) {
		return nil
	}
	code := strings.ToLower(firstValidTrimmedGJSONString(payload, "response.error.code", "error.code", "code"))
	if code == "flex_unavailable" {
		return nil
	}
	if proof := openAICPSFailureProof(payload); proof != nil {
		proof.Status, proof.Headers = status, headers.Clone()
		return proof
	}
	safe := status == http.StatusUnauthorized || status == http.StatusPaymentRequired || status == http.StatusTooManyRequests ||
		openAICPSCookieCloudflareChallenge(status, headers, payload) ||
		status == http.StatusNotFound && len(bytes.TrimSpace(payload)) == 0 ||
		status == http.StatusBadRequest && isOpenAICompatibleModelNotFoundBody(payload)
	if !safe {
		return nil
	}
	return &openAICPSReplayProof{Payload: append([]byte(nil), payload...), Headers: headers.Clone(), Code: code,
		Kind: "account", Status: status, Message: extractUpstreamErrorMessage(payload)}
}

func prefetchOpenAICPSHTTPRejection(response *http.Response) *openAICPSReplayProof {
	payload, err := io.ReadAll(io.LimitReader(response.Body, openAICPSPrecommitMaxBytes+1))
	response.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(payload), response.Body), response.Body}
	if err != nil || len(payload) > openAICPSPrecommitMaxBytes {
		return nil
	}
	return openAICPSHTTPRejectionProof(response.StatusCode, response.Header, payload)
}
