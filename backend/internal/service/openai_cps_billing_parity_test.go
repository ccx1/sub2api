package service

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOpenAICPSForwardBillingMatchesOrdinaryUsage(t *testing.T) {
	for _, test := range []struct {
		name   string
		frames []string
		json   bool
	}{
		{name: "standard_sse", frames: []string{cpsBillingCompleted(`{"input_tokens":1200,"output_tokens":300,"input_tokens_details":{"cached_tokens":400}}`)}},
		{name: "string_token_totals", frames: []string{cpsBillingCompleted(`{"input_tokens":"1200","output_tokens":"300","input_tokens_details":{"cached_tokens":400}}`)}},
		{name: "null_cached_tokens", frames: []string{cpsBillingCompleted(`{"input_tokens":1200,"output_tokens":300,"input_tokens_details":{"cached_tokens":null}}`)}},
		{name: "string_cached_tokens", frames: []string{cpsBillingCompleted(`{"input_tokens":1200,"output_tokens":300,"input_tokens_details":{"cached_tokens":"400"}}`)}},
		{name: "progressive_usage_before_zero_terminal", frames: []string{
			`{"type":"response.in_progress","response":{"usage":{"input_tokens":1200,"output_tokens":300,"input_tokens_details":{"cached_tokens":400}}}}`,
			cpsBillingCompleted(`{"input_tokens":0,"output_tokens":0}`),
		}},
		{name: "data_wrapped_json", json: true, frames: []string{`{"success":true,"data":{"id":"resp_cps_parity","model":"gpt-5.1","usage":{"input_tokens":1200,"output_tokens":300,"input_tokens_details":{"cached_tokens":400}}}}`}},
	} {
		t.Run(test.name, func(t *testing.T) {
			body := []byte(`{"model":"gpt-5.1","stream":true}`)
			path, transcript := "/v1/responses", "data: "+strings.Join(test.frames, "\n\ndata: ")+"\n\n"
			if test.json {
				body, path, transcript = []byte(`{"model":"gpt-5.1"}`), "/v1/responses/compact", ""
			}
			svc, upstream, account, c, _ := cpsHTTPFixture(t, body, transcript, path)
			if test.json {
				upstream.resp.Header.Set("Content-Type", "application/json")
				upstream.resp.Body = io.NopCloser(strings.NewReader(test.frames[0]))
			}
			result, err := svc.Forward(context.Background(), c, account, body)
			require.NoError(t, err)
			require.NotNil(t, result)
			var ordinaryUsage OpenAIUsage
			if test.json {
				var ok bool
				ordinaryUsage, ok = extractOpenAIUsageFromJSONBytes([]byte(test.frames[0]))
				require.True(t, ok)
				require.True(t, ordinaryUsage.CacheReadKnown, "JSON中的明确数值计数保留可观测来源")
			} else {
				for _, frame := range test.frames {
					svc.parseSSEUsageBytes([]byte(frame), &ordinaryUsage)
				}
			}
			require.Equal(t, 1200, ordinaryUsage.InputTokens)
			require.Equal(t, 300, ordinaryUsage.OutputTokens)
			ordinaryResult := *result
			ordinaryResult.Usage, ordinaryResult.UsageUnavailable = ordinaryUsage, false
			ordinaryAccount := *account
			ordinaryAccount.Extra = nil
			ordinaryLog, ordinaryDeduction := cpsBillingRecordFixture(t, &ordinaryResult, &ordinaryAccount)
			cpsLog, cpsDeduction := cpsBillingRecordFixture(t, result, account)
			require.Positive(t, ordinaryLog.TotalCost)
			require.Positive(t, ordinaryLog.ActualCost)
			require.Equal(t, 1, ordinaryDeduction.deductCalls)
			require.Equal(t, ordinaryLog.ActualCost, ordinaryDeduction.lastAmount)
			assert.Equal(t, ordinaryResult.Usage, result.Usage, "same upstream payload must produce the same billable tokens")
			assert.False(t, result.UsageUnavailable)
			assert.Equal(t, ordinaryLog.InputTokens, cpsLog.InputTokens)
			assert.Equal(t, ordinaryLog.OutputTokens, cpsLog.OutputTokens)
			assert.Equal(t, ordinaryLog.CacheReadTokens, cpsLog.CacheReadTokens)
			assert.Equal(t, ordinaryLog.InputCost, cpsLog.InputCost)
			assert.Equal(t, ordinaryLog.OutputCost, cpsLog.OutputCost)
			assert.Equal(t, ordinaryLog.CacheReadCost, cpsLog.CacheReadCost)
			assert.Equal(t, ordinaryLog.CacheCreationCost, cpsLog.CacheCreationCost)
			assert.Equal(t, ordinaryLog.TotalCost, cpsLog.TotalCost)
			assert.Equal(t, ordinaryLog.ActualCost, cpsLog.ActualCost)
			assert.Equal(t, ordinaryDeduction.deductCalls, cpsDeduction.deductCalls)
			assert.Equal(t, ordinaryDeduction.lastAmount, cpsDeduction.lastAmount)
		})
	}
}

func cpsBillingCompleted(usage string) string {
	return `{"type":"response.completed","response":{"id":"resp_cps_parity","model":"gpt-5.1","usage":` + usage + `}}`
}

func cpsBillingRecordFixture(t *testing.T, result *OpenAIForwardResult, account *Account) (*UsageLog, *openAIRecordUsageUserRepoStub) {
	t.Helper()
	usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
	userRepo := &openAIRecordUsageUserRepoStub{}
	svc := newOpenAIRecordUsageServiceForTest(usageRepo, userRepo, &openAIRecordUsageSubRepoStub{}, nil)
	user := &User{ID: 200, Balance: 100}
	apiKey := &APIKey{ID: 100, User: user, GroupID: i64p(1), Group: &Group{ID: 1, RateMultiplier: 1.7}}
	err := svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
		Result: result, APIKey: apiKey, User: user, Account: account, PricingAt: time.Unix(1700000000, 0),
	})
	require.NoError(t, err)
	require.Equal(t, 1, usageRepo.calls)
	require.NotNil(t, usageRepo.lastLog)
	return usageRepo.lastLog, userRepo
}
