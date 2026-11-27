package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestRanxiCompactionWithoutOwnerRefusesInsteadOfPanicking(t *testing.T) {
	body := []byte(`{"model":"gpt-6-astra","input":[{"role":"user","content":"restored"}]}`)
	r := &openAIAgentRecoveryRequest{omittedHistory: true, inputDigest: openAIAgentRecoveryInputDigest(body)}
	ctx := context.WithValue(context.Background(), openAIAgentRecoveryContextKey{}, r)
	req, err := http.NewRequest(http.MethodPost, "https://native.example/v1/responses", bytes.NewReader(body))
	require.NoError(t, err)
	svc := &OpenAIGatewayService{cfg: &config.Config{}}
	account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	require.NotPanics(t, func() {
		err = svc.checkOpenAIAgentRecoveryCompaction(ctx, account, req)
	})
	var refusal *OpenAIAgentRecoveryError
	require.ErrorAs(t, err, &refusal)
	require.Equal(t, "owner_unavailable", refusal.Reason)
}

func TestRanxiAPIKeyWSPoolIsolatesSessionWithoutFingerprint(t *testing.T) {
	account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	for _, name := range []string{"session-id", "session_id", "thread-id", "thread_id", "conversation-id", "conversation_id"} {
		t.Run(name, func(t *testing.T) {
			a, b := make(http.Header), make(http.Header)
			a.Set(name, "session-a")
			b.Set(name, "session-b")
			require.NotEqual(t, normalizeOpenAIWSHandshakeCompatibility(account, a), normalizeOpenAIWSHandshakeCompatibility(account, b))
			require.Equal(t, normalizeOpenAIWSHandshakeCompatibility(account, a), normalizeOpenAIWSHandshakeCompatibility(account, a.Clone()))
		})
	}
}

func TestRanxiGPT61SolDoesNotInjectCodexTask(t *testing.T) {
	for _, model := range []string{"gpt-6.1-sol", "gpt-6.1-sol-high", "gpt-6.1-sol-openai-compact"} {
		body := map[string]any{"model": model}
		require.True(t, applyInstructions(body, false))
		require.Equal(t, "", body["instructions"])
		require.False(t, applyInstructions(body, false), "normalization must be idempotent")
		body["instructions"] = "Keep the user's explicit task"
		require.False(t, applyInstructions(body, false))
		require.Equal(t, "Keep the user's explicit task", body["instructions"])
	}
	require.NotEmpty(t, defaultCodexSynthInstructions("gpt-6-astra"))
}

func TestRanxiWSContextRejectionIsRequestScoped(t *testing.T) {
	c, _ := gin.CreateTestContext(nil)
	markOpenAIWSClientVisibleFailure(c, "response.failed", []byte(`{"type":"response.failed","response":{"error":{"type":"invalid_request_error","code":"context_length_exceeded","message":"prompt is too long","status_code":400}}}`))
	err, ok := GetOpsStreamError(c)
	require.True(t, ok)
	require.True(t, err.RequestScoped)
	require.False(t, err.CountTowardsSLA)
	require.Equal(t, http.StatusBadRequest, err.IntendedStatus)
}

func TestRanxiAnthropicStreamIncompleteHasServerStatus(t *testing.T) {
	require.Equal(t, http.StatusBadGateway, anthropicStreamErrorStatus([]byte(`{"type":"error","error":{"type":"stream_incomplete"}}`)))
}

func TestRanxiContextRejectionDoesNotPenalizeOrHealAccount(t *testing.T) {
	resetOpenAIAdvancedSchedulerSettingCacheForTest()
	t.Cleanup(resetOpenAIAdvancedSchedulerSettingCacheForTest)
	svc := &OpenAIGatewayService{rateLimitService: newOpenAIAdvancedSchedulerRateLimitService("true")}
	require.NotNil(t, svc.getOpenAIAccountScheduler(t.Context()))
	account := &Account{ID: 808, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	svc.openaiAccountStats.report(account.ID, false, nil)
	before, _, _ := svc.openaiAccountStats.snapshot(account.ID)
	for _, failure := range []error{
		errGatewayContextRejection, fmt.Errorf("wrapped: %w", errGatewayContextRejection),
		&UpstreamFailoverError{StatusCode: 413},
		&UpstreamFailoverError{StatusCode: 502, ResponseBody: []byte(`{"error":{"code":"context_length_exceeded"}}`)},
	} {
		svc.ReportOpenAIAccountScheduleResult(account, "model", false, nil, failure)
		after, _, _ := svc.openaiAccountStats.snapshot(account.ID)
		require.Equal(t, before, after)
	}
	svc.ReportOpenAIAccountScheduleResult(account, "model", false, nil, errors.New("real provider failure"))
	afterFailure, _, _ := svc.openaiAccountStats.snapshot(account.ID)
	require.Greater(t, afterFailure, before)
	svc.ReportOpenAIAccountScheduleResult(account, "model", true, nil, errGatewayContextRejection)
	afterSuccess, _, _ := svc.openaiAccountStats.snapshot(account.ID)
	require.Less(t, afterSuccess, afterFailure)
}

func TestRanxiOrdinaryOAuthHTTPRetryRetainsSender(t *testing.T) {
	svc := &OpenAIGatewayService{}
	account := &Account{ID: 9, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	failure := svc.newOpenAIHTTPAccountFailoverError(account, 503, nil, []byte(`{"error":{"message":"temporary unavailable"}}`), "temporary unavailable", false, false)
	require.True(t, failure.RetryableOnSameAccount)
	require.True(t, failure.RequestScopedTransient)
	require.Equal(t, GatewayFailureScopeRequest, failure.Scope)
	ctx := WithOpenAISameAccountRetry(t.Context(), account.ID, failure)
	require.True(t, OpenAISameAccountRetryAdmissible(ctx, account.ID))
	require.False(t, OpenAISameAccountRetryAdmissible(ctx, account.ID+1))
	quota := svc.newOpenAIHTTPAccountFailoverError(account, 429, nil, []byte(`{"error":{"type":"insufficient_quota"}}`), "quota", false, true)
	require.False(t, quota.RetryableOnSameAccount)
	concurrency := svc.newOpenAIHTTPAccountFailoverError(account, 401, nil, []byte(`{"error":{"message":"authentication failed (status=503): too many concurrent requests"}}`), "busy", false, false)
	require.True(t, concurrency.IsOpenAICapacityShed())
	require.True(t, concurrency.RetryableOnSameAccount)
	require.Equal(t, 503, concurrency.ClientStatusCode)
	account.Type = AccountTypeAPIKey
	require.False(t, svc.newOpenAIHTTPAccountFailoverError(account, 503, nil, nil, "", false, false).RetryableOnSameAccount)
}
