//go:build unit

package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAnthropicToolMarkupGuardKeepaliveDeliveryFailureStopsReader(t *testing.T) {
	for _, mode := range []string{"native", "passthrough"} {
		for _, fault := range []string{"write", "flush"} {
			t.Run(mode+"/"+fault, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				writer := &toolMarkupErrorDeliveryWriter{ResponseRecorder: httptest.NewRecorder(), fault: fault, errorType: "event: ping", pings: make(chan struct{}, 1)}
				h := newToolMarkupReaderHarness(mode, writer)
				h.c.Request = h.c.Request.WithContext(ctx)
				h.svc.cfg.Gateway.StreamKeepaliveInterval = 1
				pr, pw := io.Pipe()
				defer pw.Close()
				body := &toolMarkupObservedBody{ReadCloser: pr, closed: make(chan struct{})}
				prefix := toolMarkupReaderPrefix(t, "pending")
				go func() { _, _ = io.WriteString(pw, prefix) }()
				result, err := h.run(body)
				require.ErrorIs(t, err, io.ErrClosedPipe)
				requireToolMarkupNoReplay(t, err)
				require.NotNil(t, result)
				require.True(t, result.clientDisconnect)
				require.Equal(t, 2, result.usage.InputTokens)
				require.Zero(t, writer.writesAfterFailure)
				require.Zero(t, writer.flushesAfterFailure)
				requireToolMarkupBodyClosed(t, body)
			})
		}
	}
}

type claudeRecoveryLatestAccountRepo struct {
	AccountRepository
	latest *Account
}

func (r *claudeRecoveryLatestAccountRepo) GetByID(context.Context, int64) (*Account, error) {
	return r.latest, nil
}

func TestClaudeToolRecoveryRechecksLatestAccountBeforeResend(t *testing.T) {
	for _, change := range []string{"disabled", "credentials", "recovery_disabled", "group_changed"} {
		t.Run(change, func(t *testing.T) {
			account := claudeTextRecoveryTestAccount()
			latest := claudeTextRecoveryTestAccount()
			latest.Status, latest.Schedulable = StatusActive, true
			switch change {
			case "disabled":
				latest.Schedulable = false
			case "credentials":
				latest.Credentials["api_key"] = "changed-test-key"
			case "recovery_disabled":
				latest.Extra[claudeToolRecoveryExtra] = false
			case "group_changed":
				latest.GroupIDs = []int64{99}
			}
			svc := newForwardPartialUsageServiceForTest(nil)
			svc.accountRepo = &claudeRecoveryLatestAccountRepo{latest: latest}
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Set("api_key", &APIKey{ID: 1})
			// NewRequest supplies the immutable replay body used by the real sender.
			request, err := http.NewRequest(http.MethodPost, "https://example.invalid/v1/messages", strings.NewReader(recoveryTestWire))
			require.NoError(t, err)
			response, err := svc.resendClaudeRecovery(c, request, account, "")(context.Background())
			require.True(t, errors.Is(err, errClaudeRecoveryProtocol))
			require.Nil(t, response)
		})
	}
}

func TestClaudeToolRecoveryReleasedRetryWithoutUsageKeepsPlatformReceipt(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set("claude_tool_recovery_second_attempt", true)
	rememberClaudeDiscardedAttempt(c, ClaudeUsage{InputTokens: 11, OutputTokens: 2935})
	recordClaudeRecoveryFinal(c, claudeTextRecoveryTestAccount(), &streamingResult{usage: &ClaudeUsage{}})
	result := partialStreamUsageResult(c, &http.Response{Header: http.Header{}}, nil, "claude-sonnet-4", "claude-sonnet-4", time.Now(), &UpstreamFailoverError{StatusCode: http.StatusBadGateway})
	require.NotNil(t, result, "the discarded attempt must survive even a retry reader with no result")
	attachClaudeRecoveryAttempts(c, result)
	require.True(t, result.ClaudeRecoveryNoFinalUsage)
	require.Len(t, result.ClaudeRecoveryAttempts, 1)
	require.Equal(t, 2935, result.ClaudeRecoveryAttempts[0].Usage.OutputTokens)
	require.Zero(t, result.Usage.OutputTokens)
}
