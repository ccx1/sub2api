package service

import (
	"context"
	"testing"
	"time"

	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type cpsWSBillingTurn struct {
	frames []string
	want   OpenAIUsage
}

type cpsWSBillingOutcome struct {
	usage      OpenAIUsage
	totalCost  float64
	actualCost float64
	deducted   float64
}

func TestOpenAICPSWSBillingProgressiveTerminalZeroMatchesNormal(t *testing.T) {
	turns := []cpsWSBillingTurn{{
		frames: []string{
			`{"type":"response.in_progress","response":{"id":"resp_progressive","usage":{"input_tokens":1200,"output_tokens":300,"input_tokens_details":{"cached_tokens":200}}}}`,
			`{"type":"response.completed","response":{"id":"resp_progressive","model":"gpt-5.1","usage":{"input_tokens":0,"output_tokens":0,"input_tokens_details":{"cached_tokens":0}}}}`,
		},
		want: OpenAIUsage{InputTokens: 1200, OutputTokens: 300, CacheReadInputTokens: 200},
	}}
	normal := runCPSWSBillingTranscript(t, false, turns)
	cps := runCPSWSBillingTranscript(t, true, turns)
	require.Equal(t, turns[0].want, normal[0].usage)
	require.Equal(t, normal, cps, "CPS must preserve normal progressive usage and deductions")
	require.Greater(t, cps[0].deducted, 0.0)
}

func TestOpenAICPSWSBillingCompatibleUsageMatchesNormalBilling(t *testing.T) {
	for _, test := range []struct{ name, usage string }{
		{"numeric_strings", `{"input_tokens":"1200","output_tokens":"300","input_tokens_details":{"cached_tokens":"200"}}`},
		{"nullable_cache_detail", `{"input_tokens":1200,"output_tokens":300,"input_tokens_details":{"cached_tokens":null}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			body := `{"type":"response.completed","response":{"id":"resp_compatible","model":"gpt-5.1","usage":` + test.usage + `}}`
			usage, ok := extractOpenAIUsageFromJSONBytes([]byte(body))
			require.True(t, ok)
			baseline := billCPSWSParityResult(t, &OpenAIForwardResult{
				RequestID: "normal_compatible", Model: "gpt-5.1", Usage: usage,
			}, false)
			actual := runCPSWSBillingTranscript(t, true, []cpsWSBillingTurn{{frames: []string{body}}})
			require.Equal(t, baseline, actual[0], "transport must not discard usage accepted by normal billing")
			require.Greater(t, actual[0].deducted, 0.0)
		})
	}
}

func TestOpenAICPSWSBillingMultipleTurnsMatchNormalWithoutUsageLeak(t *testing.T) {
	turns := []cpsWSBillingTurn{
		{frames: []string{`{"type":"response.completed","response":{"id":"resp_first_bill","model":"gpt-5.1","usage":{"input_tokens":1200,"output_tokens":300,"input_tokens_details":{"cached_tokens":200}}}}`},
			want: OpenAIUsage{InputTokens: 1200, OutputTokens: 300, CacheReadInputTokens: 200, CacheReadKnown: true}},
		{frames: []string{`{"type":"response.completed","response":{"id":"resp_second_bill","model":"gpt-5.1","usage":{"input_tokens":20,"output_tokens":3}}}`},
			want: OpenAIUsage{InputTokens: 20, OutputTokens: 3}},
	}
	normal := runCPSWSBillingTranscript(t, false, turns)
	cps := runCPSWSBillingTranscript(t, true, turns)
	for index, turn := range turns {
		require.Equal(t, turn.want, cps[index].usage)
		require.Greater(t, cps[index].deducted, 0.0)
	}
	require.Equal(t, normal, cps)
	require.Less(t, cps[1].deducted, cps[0].deducted)
}

func runCPSWSBillingTranscript(t *testing.T, cps bool, turns []cpsWSBillingTurn) []cpsWSBillingOutcome {
	t.Helper()
	gin.SetMode(gin.TestMode)
	upstream := newStagedPassthroughConn()
	account := cpsWSAccount()
	account.Extra[OpenAICPSEnabledExtraKey] = cps
	// 该替身只提供帧传输；TLS 画像由独立的 CPS 传输测试覆盖。
	account.Extra[OpenAICPSTLSStrategyExtraKey] = OpenAICPSTLSStrategyInherit
	if !cps {
		account.Extra["openai_oauth_responses_websockets_v2_mode"] = OpenAIWSIngressModePassthrough
	}
	settled := make(chan *OpenAIForwardResult, len(turns)+1)
	hooks := &OpenAIWSIngressHooks{AfterTurn: func(_ int, result *OpenAIForwardResult, err error) {
		if err == nil {
			settled <- result
		}
	}}
	server, done := startPassthroughLifecycleServer(t, t.Context(), cpsWSService(upstream), account, hooks)
	defer server.Close()
	client := dialCPSLifecycleClient(t, server)
	defer client.CloseNow()
	outcomes := make([]cpsWSBillingOutcome, 0, len(turns))
	for index, turn := range turns {
		if index > 0 {
			require.NoError(t, client.Write(t.Context(), coderws.MessageText,
				[]byte(`{"type":"response.create","model":"gpt-5.1","input":"next turn","stream":true}`)))
		}
		select {
		case <-upstream.writes:
		case err := <-done:
			t.Fatalf("native websocket ended before forwarding (cps=%v): %v", cps, err)
		case <-time.After(2 * time.Second):
			t.Fatalf("native websocket did not forward request (cps=%v)", cps)
		}
		for _, frame := range turn.frames {
			upstream.Send(frame)
			delivered, err := readPassthroughLifecycleFrame(t, client, 2*time.Second)
			require.NoError(t, err)
			require.JSONEq(t, frame, string(delivered))
		}
		select {
		case result := <-settled:
			require.NotNil(t, result)
			outcomes = append(outcomes, billCPSWSParityResult(t, result, cps))
		case <-time.After(3 * time.Second):
			t.Fatal("native websocket did not settle the completed turn")
		}
	}
	require.NoError(t, client.Close(coderws.StatusNormalClosure, "done"))
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("native websocket did not stop after client close")
	}
	return outcomes
}

func billCPSWSParityResult(t *testing.T, result *OpenAIForwardResult, cps bool) cpsWSBillingOutcome {
	t.Helper()
	usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
	userRepo := &openAIRecordUsageUserRepoStub{}
	svc := newOpenAIRecordUsageServiceForTest(usageRepo, userRepo, &openAIRecordUsageSubRepoStub{}, nil)
	account := cpsWSAccount()
	account.Extra[OpenAICPSEnabledExtraKey] = cps
	user := &User{ID: 200}
	require.NoError(t, svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
		Result: result, Account: account, User: user,
		APIKey: &APIKey{ID: 100, User: user, GroupID: i64p(1), Group: &Group{ID: 1, RateMultiplier: 1}},
	}))
	require.Equal(t, 1, usageRepo.calls)
	require.NotNil(t, usageRepo.lastLog)
	if usageRepo.lastLog.ActualCost > 0 {
		require.Equal(t, 1, userRepo.deductCalls)
	}
	return cpsWSBillingOutcome{usage: result.Usage, totalCost: usageRepo.lastLog.TotalCost,
		actualCost: usageRepo.lastLog.ActualCost, deducted: userRepo.lastAmount}
}
