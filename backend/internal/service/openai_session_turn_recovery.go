package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
)

const openAISessionTurnLimitCode = "session_turn_limit_exceeded"

type openAISessionTurnRecoveryKey struct{}

const openAISessionTurnRecoverySourceKey = "openai_session_turn_recovery_source"

type openAISessionTurnRecoverySource struct {
	identity string
	portable bool
	retried  bool
}

type openAISessionTurnRecoveryEntry struct {
	id      openAISessionTurnIdentity
	expires time.Time
}

type openAISessionTurnRecoveryState struct {
	mu      sync.Mutex
	entries map[[32]byte]openAISessionTurnRecoveryEntry
}

type openAISessionTurnIdentityError struct{ cause error }

func (e *openAISessionTurnIdentityError) Error() string { return "invalid session identity metadata" }

func (s *OpenAIGatewayService) sessionTurnRecoveryPolicyEnabled(ctx context.Context, account *Account) bool {
	if account == nil || !account.IsOpenAI() {
		return false
	}
	scope := CodexRequestStrategyScopeDedicated
	if account.IsOpenAIPassthroughEnabled() {
		scope = CodexRequestStrategyScopePassthrough
	}
	policy, enabled := s.codexRequestStrategyPolicyForScope(ctx, scope)
	return enabled && policy.SessionTurnLimitRecoveryEnabled
}

func withOpenAISessionTurnRecovery(ctx context.Context, c *gin.Context, body []byte) context.Context {
	if c != nil {
		if previous, exists := c.Get(openAISessionTurnRecoverySourceKey); exists {
			return context.WithValue(ctx, openAISessionTurnRecoveryKey{}, previous)
		}
	}
	source := &openAISessionTurnRecoverySource{}
	if c != nil && c.Request != nil && GetOpenAIClientTransport(c) != OpenAIClientTransportWS {
		identity := resolveOpenAIClientSessionIdentity(c, body)
		if identity.metadata.Status == OpenAIClientSessionIdentityResolved && getAPIKeyIDFromContext(c) > 0 {
			source.identity = fmt.Sprintf("%q:%q:%q", identity.identity.kind, identity.identity.value, resolveOpenAIWSClientThreadID(c, body))
			source.portable = sessionTurnRecoveryPayloadPortable(body) && !isOpenAIResponsesCompactPath(c) &&
				openAIWSExecutionTurnMetadata(c, body).RequestKind != openAIWSRequestKindCompaction
		}
	}
	if c != nil {
		c.Set(openAISessionTurnRecoverySourceKey, source)
	}
	return context.WithValue(ctx, openAISessionTurnRecoveryKey{}, source)
}

func isOpenAISessionTurnLimitError(status int, body []byte) bool {
	return status == http.StatusBadRequest && openAIEncryptedJSONUnambiguous(body) &&
		gjson.GetBytes(body, "error.code").String() == openAISessionTurnLimitCode
}

// 只接受自包含的明文历史；不能通过删除引用、密文或孤立工具结果使请求可重放。
func sessionTurnRecoveryPayloadPortable(body []byte) bool {
	if !openAIEncryptedJSONUnambiguous(body) || openAIWSHandshakeHasOpaqueResource(gjson.ParseBytes(body), 0) {
		return false
	}
	for _, field := range []string{"previous_response_id", "conversation", "conversation_id"} {
		if v := gjson.GetBytes(body, field); v.Exists() && v.Type != gjson.Null && v.String() != "" {
			return false
		}
	}
	input := gjson.GetBytes(body, "input")
	if input.Type == gjson.String {
		return strings.TrimSpace(input.String()) != ""
	}
	if !input.IsArray() || !openAIWSCompletedToolInputs(body) {
		return false
	}
	hasUser := false
	for _, item := range input.Array() {
		if !openAIWSPlainItem([]byte(item.Raw)) {
			return false
		}
		hasUser = hasUser || item.Get("role").String() == "user"
	}
	return hasUser
}

func (s *OpenAIGatewayService) sessionTurnRecoveryEligible(c *gin.Context, req *http.Request, account *Account) (*openAISessionTurnRecoverySource, bool) {
	source, _ := req.Context().Value(openAISessionTurnRecoveryKey{}).(*openAISessionTurnRecoverySource)
	if source == nil || source.identity == "" || account == nil || !account.IsOpenAI() ||
		account.IsCopilotSDKEnabled() || account.IsSIWCEnabled() || account.IsShadow() || account.IsVM2APIExecution() ||
		s.openAIRecoveryUsesPlugin(account) || openAIWSAgentRecoveryFromContext(req.Context()) != nil ||
		!strings.HasSuffix(req.URL.Path, "/responses") {
		return source, false
	}
	if req.Context().Value(openAICodexTicketReceiptKey{}) != nil {
		return source, false
	}
	policy, enabled := s.codexRequestStrategyPolicyForScope(req.Context(), codexRequestStrategyConnectionScope(req.Context()))
	return source, enabled && policy.SessionTurnLimitRecoveryEnabled && c != nil
}

func (s *OpenAIGatewayService) doOpenAIUpstreamWithSessionTurnRecovery(c *gin.Context, req *http.Request, proxyURL string, account *Account) (*http.Response, error) {
	source, eligible := s.sessionTurnRecoveryEligible(c, req, account)
	if !eligible || req.GetBody == nil {
		return s.doOpenAIUpstream(req, proxyURL, account)
	}
	bodyReader, err := req.GetBody()
	if err != nil {
		return nil, err
	}
	body, err := io.ReadAll(bodyReader)
	_ = bodyReader.Close()
	if err != nil {
		return nil, err
	}
	canRotate := source.portable && sessionTurnRecoveryPayloadPortable(body) && sessionTurnHeader(req.Header, openAICodexTurnStateHeader) == ""
	if recovery := openAIAgentRecoveryFromContext(req.Context()); recovery != nil {
		canRotate = canRotate && recovery.owner == nil && !recovery.preservesHistory() && !recovery.conflict && !recovery.disallowLearning
	}
	namespace := codexAccountIdentityNamespace(account)
	if account.IsOpenAIApiKey() {
		namespace = account.GetCredential("api_key")
	}
	scope := codexRequestStrategyConnectionScope(req.Context())
	key := sha256.Sum256([]byte(fmt.Sprintf("%d:%d:%d:%q:%q:%q:%q", getAPIKeyIDFromContext(c),
		getOpenAIGroupIDFromContext(c), account.ID, req.URL.String(), source.identity, scope, namespace)))
	id := s.sessionTurnRecoveryIdentity(key, openAISessionTurnIdentity{}, false)
	if id.session != "" {
		req, err = rewriteOpenAISessionTurnIdentity(req, body, id)
		if err != nil {
			return nil, &openAISessionTurnIdentityError{cause: err}
		}
	}
	resp, err := s.doOpenAIUpstream(req, proxyURL, account)
	if err != nil || resp == nil || resp.StatusCode != http.StatusBadRequest || source.retried || !canRotate {
		return resp, err
	}
	return s.retryOpenAISessionTurnLimit(c, req, proxyURL, account, source, key, id, resp)
}

func (s *OpenAIGatewayService) retryOpenAISessionTurnLimit(c *gin.Context, req *http.Request, proxyURL string, account *Account,
	source *openAISessionTurnRecoverySource, key [32]byte, observed openAISessionTurnIdentity, resp *http.Response) (*http.Response, error) {
	if resp.Body == nil {
		return resp, nil
	}
	// 有界探测并完整恢复未命中的错误体，不改变普通400的后续处理。
	const limit = 64 * 1024
	original := resp.Body
	probe, err := io.ReadAll(io.LimitReader(original, limit+1))
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(probe), original), original}
	if err != nil || len(probe) > limit || !isOpenAISessionTurnLimitError(resp.StatusCode, probe) {
		return resp, nil
	}
	bodyReader, err := req.GetBody()
	if err != nil {
		return resp, nil
	}
	body, err := io.ReadAll(bodyReader)
	_ = bodyReader.Close()
	if err != nil {
		return resp, nil
	}
	// 发布共享身份前验证报文可改写，非法metadata不能污染后续请求。
	if _, err := rewriteOpenAISessionTurnIdentity(req, body, openAISessionTurnIdentity{session: "validate", thread: "validate"}); err != nil {
		return resp, nil
	}
	source.retried = true
	id := s.sessionTurnRecoveryIdentity(key, observed, true)
	if id.session == "" || id == observed {
		return resp, nil
	}
	retry, err := rewriteOpenAISessionTurnIdentity(req, body, id)
	if err != nil {
		return resp, nil
	}
	_ = resp.Body.Close()
	appendOpsUpstreamError(c, OpsUpstreamErrorEvent{Platform: account.Platform, AccountID: account.ID,
		UpstreamStatusCode: http.StatusBadRequest, UpstreamRequestID: resp.Header.Get("x-request-id"),
		Kind: "session_turn_limit_recovery", Message: openAISessionTurnLimitCode})
	logger.LegacyPrintf("service.openai_gateway", "session_turn_limit_recovery account_id=%d retry=1", account.ID)
	return s.doOpenAIUpstream(retry, proxyURL, account)
}

func writeSessionTurnRecoveryTransportError(c *gin.Context, ctx context.Context) bool {
	if !sessionTurnRecoveryRetried(ctx) {
		return false
	}
	// 已发送的恢复请求结果不明确，不能交给通用换号逻辑再次执行。
	MarkResponseCommitted(c)
	payload := gin.H{"type": "upstream_error", "code": "session_turn_recovery_failed",
		"message": "Session recovery request failed; its execution status is unknown and it was not replayed"}
	if gatewaySSEStarted(c) {
		c.SSEvent("response.failed", gin.H{"type": "response.failed", "response": gin.H{"status": "failed", "error": payload}})
		c.Writer.Flush()
	} else {
		c.JSON(http.StatusBadGateway, gin.H{"error": payload})
	}
	return true
}

func sessionTurnRecoveryRetried(ctx context.Context) bool {
	source, _ := ctx.Value(openAISessionTurnRecoveryKey{}).(*openAISessionTurnRecoverySource)
	return source != nil && source.retried
}

func writeSessionTurnIdentityError(c *gin.Context, err error) bool {
	var identity *openAISessionTurnIdentityError
	if !errors.As(err, &identity) {
		return false
	}
	MarkResponseCommitted(c)
	c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"type": "invalid_request_error",
		"code": "invalid_session_metadata", "message": identity.Error()}})
	return true
}

// 错误后发布唯一的新身份；并发失败复用已发布身份，不能各自创建新线程。
// 映射只保存在当前进程，闲置24小时或服务重启后重新协商。
func (s *OpenAIGatewayService) sessionTurnRecoveryIdentity(key [32]byte, observed openAISessionTurnIdentity, rotate bool) openAISessionTurnIdentity {
	state := &s.openaiSessionTurnRecovery
	state.mu.Lock()
	defer state.mu.Unlock()
	now := time.Now()
	entry := state.entries[key]
	if !entry.expires.After(now) {
		entry = openAISessionTurnRecoveryEntry{}
		delete(state.entries, key)
	}
	if rotate && (entry.id.session == "" || entry.id == observed) {
		entry.id = openAISessionTurnIdentity{session: uuid.NewString(), thread: uuid.NewString()}
	}
	if entry.id.session != "" {
		if state.entries == nil {
			state.entries = make(map[[32]byte]openAISessionTurnRecoveryEntry)
		}
		if len(state.entries) >= 4096 {
			for stored, value := range state.entries {
				if !value.expires.After(now) {
					delete(state.entries, stored)
				}
			}
			if _, exists := state.entries[key]; !exists && len(state.entries) >= 4096 {
				return observed
			}
		}
		entry.expires = now.Add(24 * time.Hour)
		state.entries[key] = entry
	}
	return entry.id
}
