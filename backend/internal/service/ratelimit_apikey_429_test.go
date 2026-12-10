//go:build unit

package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

const apiKey429Body = `{"error":{"message":"Upstream rate limit exceeded, please retry later","type":"rate_limit_error"}}`

func TestAPIKey429SkipsAccountPenalties(t *testing.T) {
	for _, platform := range []string{PlatformOpenAI, PlatformAnthropic, PlatformGemini, PlatformKimi, PlatformZhipu, PlatformGrok, PlatformAntigravity} {
		for _, policy := range []string{"default", "custom", "temporary", "model", "pool"} {
			t.Run(platform+"/"+policy, func(t *testing.T) {
				repo := &rateLimitAccountRepoStub{}
				svc := NewRateLimitService(repo, nil, nil, nil, nil)
				blocker := &runtimeBlockRecorder{}
				svc.SetAccountRuntimeBlocker(blocker)
				account := apiKey429Account(platform, policy)
				headers := http.Header{"Retry-After": []string{"3600"}}

				require.Equal(t, ErrorPolicyNone, svc.CheckErrorPolicy(context.Background(), account, 429, []byte(apiKey429Body), "gpt-5.5"))
				require.False(t, svc.HandleTempUnschedulable(context.Background(), account, 429, []byte(apiKey429Body), "gpt-5.5"))
				require.False(t, svc.HandleUpstreamError(context.Background(), account, 429, headers, []byte(apiKey429Body), "gpt-5.5"))
				svc.handle429(context.Background(), account, headers, []byte(apiKey429Body))
				svc.handle429Cooldown(context.Background(), account, headers, []byte(apiKey429Body))

				require.Zero(t, repo.rateLimitedCalls)
				require.Zero(t, repo.tempCalls)
				require.Zero(t, repo.setErrorCalls)
				require.Zero(t, repo.updateExtraCalls)
				require.Empty(t, blocker.accounts)
				require.True(t, account.Schedulable)
				require.Nil(t, account.RateLimitResetAt)
			})
		}
	}
}

func apiKey429Account(platform, policy string) *Account {
	account := &Account{ID: 429, Platform: platform, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true}
	switch policy {
	case "custom":
		account.Credentials = map[string]any{"custom_error_codes_enabled": true, "custom_error_codes": []any{float64(429)}}
	case "temporary", "model":
		scope := TempUnschedScopeAccount
		if policy == "model" {
			scope = TempUnschedScopeModel
		}
		account.Credentials = map[string]any{
			"temp_unschedulable_enabled": true,
			"temp_unschedulable_rules": []any{map[string]any{
				"error_code": float64(429), "keywords": []any{"rate limit"}, "duration_minutes": float64(10), "scope": scope,
			}},
		}
	case "pool":
		account.Credentials = map[string]any{"pool_mode": true}
	}
	return account
}

func TestAPIKey429GatewayFastPathSkipsAccountPenalties(t *testing.T) {
	for _, policy := range []string{"default", "custom", "temporary", "model"} {
		t.Run(policy, func(t *testing.T) {
			repo := &rateLimitAccountRepoStub{}
			rateLimits := NewRateLimitService(repo, nil, nil, nil, nil)
			svc := &OpenAIGatewayService{rateLimitService: rateLimits}
			rateLimits.SetAccountRuntimeBlocker(svc)
			account := apiKey429Account(PlatformOpenAI, policy)

			require.False(t, svc.handleOpenAIAccountUpstreamError(context.Background(), account, 429, nil, []byte(apiKey429Body), "gpt-5.5"))
			require.False(t, svc.isOpenAIAccountRuntimeBlocked(account))
			require.Zero(t, repo.rateLimitedCalls)
			require.Zero(t, repo.tempCalls)
			require.Zero(t, repo.setErrorCalls)
		})
	}
}

func TestAPIKey429GeminiSkipsAccountPenalties(t *testing.T) {
	repo := &rateLimitAccountRepoStub{}
	svc := &GeminiMessagesCompatService{accountRepo: repo}
	account := apiKey429Account(PlatformGemini, "custom")
	for _, body := range []string{apiKey429Body, `{"error":{"details":[{"@type":"type.googleapis.com/google.rpc.RetryInfo","retryDelay":"3600s"}]}}`} {
		svc.handleGeminiUpstreamError(context.Background(), account, 429, nil, []byte(body))
		svc.handleGeminiThirdParty429(context.Background(), account, []byte(body))
	}
	require.Zero(t, repo.rateLimitedCalls)
}

func TestAPIKey429OtherGatewaysSkipAccountPenalties(t *testing.T) {
	repo := &rateLimitAccountRepoStub{}
	grok := &OpenAIGatewayService{accountRepo: repo}
	grok.handleGrokAccountUpstreamError(context.Background(), apiKey429Account(PlatformGrok, "default"), 429, nil, []byte(apiKey429Body))
	antigravity := &AntigravityGatewayService{accountRepo: repo}
	require.Nil(t, antigravity.handleUpstreamError(context.Background(), "", apiKey429Account(PlatformAntigravity, "default"), 429, nil, []byte(apiKey429Body), "gemini-3-pro", 0, "", false))
	require.Zero(t, repo.rateLimitedCalls)
	require.Zero(t, repo.tempCalls)
	require.Zero(t, repo.setErrorCalls)
}

func TestAPIKey429ForwardingPreservesFailureWithoutCooldown(t *testing.T) {
	for _, path := range []string{"/v1/chat/completions", "/v1/messages"} {
		for _, scenario := range []string{"http", "stream_before_output", "stream_after_output"} {
			t.Run(path+"/"+scenario, func(t *testing.T) {
				sse := compatStreamSideEffectsSSE(scenario == "stream_after_output", `{"type":"error","status":429,"error":{"type":"rate_limit_error","message":"Upstream rate limit exceeded, please retry later"}}`)
				svc, repo, account := newCompatStreamSideEffectsService(sse)
				if scenario == "http" {
					svc.httpUpstream = &httpUpstreamRecorder{resp: &http.Response{
						StatusCode: http.StatusTooManyRequests, Header: http.Header{"Content-Type": []string{"application/json"}},
						Body: io.NopCloser(strings.NewReader(apiKey429Body)),
					}}
				}
				svc.rateLimitService.SetAccountRuntimeBlocker(svc)
				body := []byte(`{"model":"gpt-5.5","max_tokens":1024,"messages":[{"role":"user","content":"hi"}],"stream":true}`)
				c, rec := newCompatStreamContext(path, body)
				var err error
				if path == "/v1/messages" {
					_, err = svc.ForwardAsAnthropic(context.Background(), c, account, body, "", "gpt-5.5")
				} else {
					_, err = svc.ForwardAsChatCompletions(context.Background(), c, account, body, "", "gpt-5.5")
				}
				require.Error(t, err)
				var failover *UpstreamFailoverError
				if scenario == "stream_after_output" {
					require.False(t, errors.As(err, &failover))
					require.Contains(t, rec.Body.String(), "partial")
				} else {
					require.ErrorAs(t, err, &failover)
					require.Equal(t, http.StatusTooManyRequests, failover.StatusCode)
				}
				require.Empty(t, repo.rateLimitCalls)
				require.Empty(t, repo.errorCalls)
				require.False(t, svc.isOpenAIAccountRuntimeBlocked(account))
			})
		}
	}
}

func TestAPIKey429LeavesNextUpstreamRequestAvailable(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "/v1/chat/completions", r.URL.Path)
		require.Equal(t, "Bearer sk-test", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, apiKey429Body)
			return
		}
		_, _ = io.WriteString(w, `{"id":"chatcmpl-ok","object":"chat.completion","model":"gpt-5.5","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	}))
	defer upstream.Close()
	repo := &rateLimitAccountRepoStub{}
	svc := &OpenAIGatewayService{
		cfg: structuredInputRetryTestConfig(), rateLimitService: NewRateLimitService(repo, nil, nil, nil, nil),
		httpUpstream: &systemOneHTTPUpstream{do: upstream.Client().Do},
	}
	svc.rateLimitService.SetAccountRuntimeBlocker(svc)
	account := apiKey429Account(PlatformOpenAI, "default")
	account.Credentials = map[string]any{"base_url": upstream.URL, "api_key": "sk-test"}
	body := []byte(`{"model":"gpt-5.5","messages":[{"role":"user","content":"hello"}]}`)
	for attempt := 1; attempt <= 2; attempt++ {
		c, rec := newCompatStreamContext("/v1/chat/completions", body)
		_, err := svc.forwardAsRawChatCompletions(context.Background(), c, account, body, "")
		if attempt == 1 {
			var failover *UpstreamFailoverError
			require.ErrorAs(t, err, &failover)
			require.Equal(t, http.StatusTooManyRequests, failover.StatusCode)
		} else {
			require.NoError(t, err)
			require.Contains(t, rec.Body.String(), `"content":"ok"`)
		}
		require.True(t, account.IsSchedulable())
		require.False(t, svc.isOpenAIAccountRuntimeBlocked(account))
	}
	require.EqualValues(t, 2, calls.Load())
	require.Zero(t, repo.rateLimitedCalls)
	require.Zero(t, repo.tempCalls)
}
