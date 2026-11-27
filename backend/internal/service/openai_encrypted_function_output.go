package service

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

const (
	openAIEncryptedFunctionOutputMessage  = "Encrypted function output content could not be decrypted or decoded."
	openAIEncryptedFunctionOutputReason   = GatewayFailureReason("openai_encrypted_function_output")
	openAIEncryptedFunctionOutputCooldown = 5 * time.Second
)

func isOpenAIEncryptedFunctionOutputMessage(message string) bool {
	return strings.EqualFold(strings.TrimSuffix(strings.TrimSpace(message), "."), strings.TrimSuffix(openAIEncryptedFunctionOutputMessage, "."))
}

func (e *UpstreamFailoverError) IsOpenAIEncryptedFunctionOutput() bool {
	return e != nil && e.Reason == openAIEncryptedFunctionOutputReason
}

func isOpenAIEncryptedFunctionOutputError(body []byte) bool {
	if !gjson.ValidBytes(body) {
		return isOpenAIEncryptedFunctionOutputMessage(string(body))
	}
	// 只匹配明确的错误字段，避免请求回显或普通输出触发账号冷却。
	for _, path := range []string{"error.message", "response.error.message", "message"} {
		if isOpenAIEncryptedFunctionOutputMessage(gjson.GetBytes(body, path).String()) {
			return true
		}
	}
	return false
}

func (s *OpenAIGatewayService) coolDownOpenAIEncryptedFunctionOutput(ctx context.Context, account *Account) {
	upstreamErrorRetryFromContext(ctx).disable()
	if s == nil || account == nil || account.ID <= 0 {
		return
	}
	until := time.Now().Add(openAIEncryptedFunctionOutputCooldown)
	// 独立短时门禁不能被尚未更新的调度快照清掉；数据库写失败时本进程仍回避该账号。
	mu := s.openAIAccountRuntimeBlockLock(account.ID)
	mu.Lock()
	if current, ok := s.openaiFunctionOutputCooldown.Load(account.ID); ok && current.(time.Time).After(until) {
		until = current.(time.Time)
	}
	s.openaiFunctionOutputCooldown.Store(account.ID, until)
	mu.Unlock()
	repo := s.accountRepo
	if repo == nil && s.rateLimitService != nil {
		repo = s.rateLimitService.accountRepo
	}
	if repo == nil {
		return
	}
	stateCtx, cancel := openAIAccountStateContext(ctx)
	defer cancel()
	if err := repo.SetTempUnschedulable(stateCtx, account.ID, until, string(openAIEncryptedFunctionOutputReason)); err != nil {
		slog.Warn("openai encrypted function output cooldown persistence failed", "account_id", account.ID, "error", err)
	}
}

func (s *OpenAIGatewayService) isOpenAIEncryptedFunctionOutputCoolingDown(account *Account) bool {
	if s == nil || account == nil {
		return false
	}
	value, ok := s.openaiFunctionOutputCooldown.Load(account.ID)
	if !ok {
		return false
	}
	if time.Now().Before(value.(time.Time)) {
		return true
	}
	s.openaiFunctionOutputCooldown.CompareAndDelete(account.ID, value)
	return false
}

func (s *OpenAIGatewayService) encryptedFunctionOutputFailover(ctx context.Context, account *Account, headers http.Header, body []byte) *UpstreamFailoverError {
	if !isOpenAIEncryptedFunctionOutputError(body) {
		return nil
	}
	s.coolDownOpenAIEncryptedFunctionOutput(ctx, account)
	return newOpenAIUpstreamFailoverError(http.StatusBadGateway, headers, body, openAIEncryptedFunctionOutputMessage, false)
}
