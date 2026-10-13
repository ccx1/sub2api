package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestVM2APIOpenAIErrorNoDirectFallback(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusUnauthorized} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.WriteHeader(status)
				io.WriteString(w, `{"error":{"message":"VM denied request"}}`)
			}))
			defer server.Close()
			s := &OpenAIGatewayService{vm2api: vm2apiForwardTestService(server.URL), cfg: &config.Config{}}
			account := vm2apiForwardTestAccount(PlatformOpenAI)
			account.Credentials = map[string]any{"access_token": "unused-local-oauth", "refresh_token": "unused-local-refresh"}
			c, _ := vm2apiForwardTestContext("/v1/responses")
			result, err := s.Forward(context.Background(), c, account, []byte(`{"model":"gpt-5.2","input":"ping"}`))
			require.Nil(t, result)
			require.Error(t, err)
			require.EqualValues(t, 1, calls.Load())
			if status == http.StatusUnauthorized {
				var failover *UpstreamFailoverError
				require.ErrorAs(t, err, &failover)
				require.Equal(t, status, failover.StatusCode)
			}
		})
	}
}

func TestVM2APIClaudePartialStreamUsageAndCacheDuration(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		payload := strings.Split(vm2apiClaudeSSE, "event: message_delta")[0]
		io.WriteString(w, payload)
	}))
	defer server.Close()
	s := &GatewayService{vm2api: vm2apiForwardTestService(server.URL), cfg: &config.Config{}, rateLimitService: &RateLimitService{}}
	account := vm2apiForwardTestAccount(PlatformAnthropic)
	body := []byte(`{"model":"claude-sonnet-4-6","stream":true,"max_tokens":64,"messages":[{"role":"user","content":"ping"}]}`)
	parsed, err := ParseGatewayRequest(NewRequestBodyRef(body), PlatformAnthropic)
	require.NoError(t, err)
	c, _ := vm2apiForwardTestContext("/v1/messages")
	result, err := s.Forward(context.Background(), c, account, parsed)
	require.Error(t, err)
	require.NotNil(t, result)
	require.Equal(t, 13, result.Usage.InputTokens)
	require.Equal(t, 5, result.Usage.CacheCreation5mTokens)
	require.Equal(t, 14, result.Usage.CacheCreation1hTokens)
}

func TestVM2APIClaudeUsageReaderChunkBoundaries(t *testing.T) {
	reader := &vm2apiClaudeUsageReader{ReadCloser: io.NopCloser(strings.NewReader(vm2apiClaudeSSE))}
	defer reader.Close()
	var output strings.Builder
	buffer := make([]byte, 7)
	for {
		n, err := reader.Read(buffer)
		output.Write(buffer[:n])
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
	}
	require.Equal(t, vm2apiClaudeSSE, output.String())
	require.Equal(t, 5, reader.cache5m)
	require.Equal(t, 14, reader.cache1h)
}

func TestVM2APIPromptCacheKeyRemainsTenantIsolated(t *testing.T) {
	keys := make([]string, 0, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		keys = append(keys, gjson.GetBytes(body, "prompt_cache_key").String())
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, vm2apiResponsesJSON)
	}))
	defer server.Close()
	s := &OpenAIGatewayService{vm2api: vm2apiForwardTestService(server.URL), cfg: &config.Config{}, rateLimitService: &RateLimitService{}}
	for _, id := range []int64{61, 62} {
		c, _ := vm2apiForwardTestContext("/v1/responses")
		c.Set("api_key", &APIKey{ID: id})
		_, err := s.forwardVM2APIResponses(context.Background(), c, vm2apiForwardTestAccount(PlatformOpenAI), []byte(`{"model":"gpt-5.2","input":"ping","prompt_cache_key":"same-client-session"}`))
		require.NoError(t, err)
	}
	require.Len(t, keys, 2)
	require.NotEmpty(t, keys[0])
	require.NotEqual(t, keys[0], keys[1])
	require.NotEqual(t, "same-client-session", keys[0])
}
