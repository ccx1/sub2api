package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const encryptedFunctionOutputFailure = `{"error":{"type":"invalid_request_error","code":"invalid_encrypted_content","message":"Encrypted function output content could not be decrypted or decoded."}}`

func TestEncryptedFunctionOutputHTTPFailsOver(t *testing.T) {
	upstream := &httpUpstreamSequenceRecorder{responses: []*http.Response{
		newStreamLineageSSEResponse(encryptedFunctionOutputFailure),
	}}
	upstream.responses[0].StatusCode = http.StatusBadRequest
	upstream.responses[0].Header.Set("Content-Type", "application/json")
	svc := newStreamLineageHTTPService(upstream)
	c, rec := newStreamLineageTestContext("encrypted-function-output")
	_, err := svc.Forward(context.Background(), c, newStreamLineageHTTPAccount(), []byte(`{"model":"gpt-6-luna","stream":true,"input":[{"role":"user","content":"continue"},{"type":"function_call","call_id":"call_test","name":"inspect","arguments":"{}"},{"type":"function_call_output","call_id":"call_test","output":"keep result"}]}`))
	var failure *UpstreamFailoverError
	require.ErrorAs(t, err, &failure)
	require.False(t, failure.RetryableOnSameAccount)
	require.True(t, failure.ShouldRetryNextAccount())
	require.Equal(t, 1, upstream.callCount)
	require.Empty(t, rec.Body.String())
	require.False(t, c.Writer.Written())
}

type encryptedFunctionCooldownRepo struct {
	AccountRepository
	until  time.Time
	reason string
	err    error
}

func (r *encryptedFunctionCooldownRepo) SetTempUnschedulable(_ context.Context, _ int64, until time.Time, reason string) error {
	r.until, r.reason = until, reason
	return r.err
}

func TestEncryptedFunctionOutputCooldown(t *testing.T) {
	for _, persistErr := range []error{nil, errors.New("synthetic persistence failure")} {
		t.Run(fmt.Sprint(persistErr), func(t *testing.T) {
			repo := &encryptedFunctionCooldownRepo{err: persistErr}
			svc := &OpenAIGatewayService{accountRepo: repo}
			account := newStreamLineageHTTPAccount()
			start := time.Now()
			require.True(t, svc.handleOpenAIAccountUpstreamError(context.Background(), account, 400, nil, []byte(encryptedFunctionOutputFailure)))
			require.WithinRange(t, repo.until, start.Add(5*time.Second), time.Now().Add(5*time.Second))
			require.Equal(t, "openai_encrypted_function_output", repo.reason)
			require.True(t, svc.isOpenAIAccountRequestRuntimeBlocked(account, "gpt-5.1", false), "stale account snapshot must not clear the cooldown")
			require.True(t, account.Schedulable)
			require.Equal(t, StatusActive, account.Status)
			svc.accountRepo = nil
			_, admissionErr := svc.latestOpenAITurnAccountForGroup(context.Background(), account, 0, false)
			require.Error(t, admissionErr, "existing websocket sessions must also honor the cooldown")
			svc.openaiFunctionOutputCooldown.Store(account.ID, time.Now().Add(-time.Second))
			require.False(t, svc.isOpenAIAccountRequestRuntimeBlocked(account, "gpt-5.1", false))
			_, admissionErr = svc.latestOpenAITurnAccountForGroup(context.Background(), account, 0, false)
			require.NoError(t, admissionErr)
		})
	}
}

func TestEncryptedFunctionOutputClassification(t *testing.T) {
	for _, body := range []string{
		encryptedFunctionOutputFailure,
		`{"type":"error","message":"Encrypted function output content could not be decrypted or decoded."}`,
		`{"type":"response.failed","response":` + encryptedFunctionOutputFailure + `}`,
		openAIEncryptedFunctionOutputMessage,
	} {
		require.True(t, isOpenAIEncryptedFunctionOutputError([]byte(body)))
		failure := newOpenAIUpstreamFailoverError(500, nil, []byte(body), "", true)
		require.False(t, failure.RetryableOnSameAccount)
		require.Equal(t, openAIEncryptedFunctionOutputReason, failure.Reason)
	}
	for _, body := range []string{
		`{"error":{"message":"Invalid input"},"echo":{"message":"Encrypted function output content could not be decrypted or decoded."}}`,
		strings.Replace(encryptedFunctionOutputFailure, "Encrypted function", "User said: Encrypted function", 1),
		`{"error":{"code":"invalid_encrypted_content","message":"The encrypted content could not be verified."}}`,
	} {
		require.False(t, isOpenAIEncryptedFunctionOutputError([]byte(body)))
	}
	state := &upstreamErrorRetryState{clientCtx: context.Background(), policy: compileUpstreamErrorRetryPolicy(UpstreamErrorRetrySettings{Enabled: true, MaxRetries: 3, Errors: "400\n500"})}
	_, claimed := state.claim(400, []byte(encryptedFunctionOutputFailure))
	require.False(t, claimed, "custom same-account retries must not intercept this failure")
	_, claimed = state.claim(500, []byte(`{"error":{"message":"temporary failure"}}`))
	require.False(t, claimed, "later errors must not reopen a second retry loop")
}

func TestEncryptedFunctionOutputStreamAfterOutputDoesNotReplay(t *testing.T) {
	for _, passthrough := range []bool{false, true} {
		t.Run(fmt.Sprint(passthrough), func(t *testing.T) {
			failed := `{"type":"response.failed","response":` + encryptedFunctionOutputFailure + `}`
			upstream := &httpUpstreamSequenceRecorder{responses: []*http.Response{newStreamLineageSSEResponse(streamLineageDeltaEvent, encryptedSSERetryEvent(failed))}}
			svc := newStreamLineageHTTPService(upstream)
			account := newStreamLineageHTTPAccount()
			account.Extra = map[string]any{"openai_passthrough": passthrough}
			c, rec := newStreamLineageTestContext("function-output-after-output")
			_, err := svc.Forward(context.Background(), c, account, []byte(`{"model":"gpt-5.1","stream":true,"input":"continue"}`))
			require.Error(t, err)
			var failure *UpstreamFailoverError
			require.NotErrorAs(t, err, &failure)
			require.Equal(t, 1, upstream.callCount)
			require.Contains(t, rec.Body.String(), "partial")
			require.True(t, svc.isOpenAIAccountRequestRuntimeBlocked(account, "gpt-5.1", false))
		})
	}
}
