//go:build unit

package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestSessionTurnLimitRecoveryConcurrentEpoch(t *testing.T) {
	s := &OpenAIGatewayService{}
	key := sha256.Sum256([]byte("one-client"))
	var wg sync.WaitGroup
	ids := make(chan openAISessionTurnIdentity, 24)
	for range 24 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ids <- s.sessionTurnRecoveryIdentity(key, openAISessionTurnIdentity{}, true)
		}()
	}
	wg.Wait()
	close(ids)
	first := <-ids
	require.NotEmpty(t, first.session)
	for id := range ids {
		require.Equal(t, first, id)
	}
	next := s.sessionTurnRecoveryIdentity(key, first, true)
	require.NotEqual(t, first, next)
	require.Equal(t, next, s.sessionTurnRecoveryIdentity(key, first, true), "迟到的失败不能覆盖新版本")
}

func TestSessionTurnLimitRecoveryBoundedState(t *testing.T) {
	s := &OpenAIGatewayService{}
	s.openaiSessionTurnRecovery.entries = make(map[[32]byte]openAISessionTurnRecoveryEntry)
	for i := range 4096 {
		key := sha256.Sum256([]byte(string(rune(i))))
		s.openaiSessionTurnRecovery.entries[key] = openAISessionTurnRecoveryEntry{
			id: openAISessionTurnIdentity{session: "active"}, expires: time.Now().Add(time.Hour)}
	}
	key := sha256.Sum256([]byte("new-entry"))
	require.Empty(t, s.sessionTurnRecoveryIdentity(key, openAISessionTurnIdentity{}, true).session)
	require.Len(t, s.openaiSessionTurnRecovery.entries, 4096)
	for stored, value := range s.openaiSessionTurnRecovery.entries {
		value.expires = time.Now().Add(-time.Second)
		s.openaiSessionTurnRecovery.entries[stored] = value
		break
	}
	require.NotEmpty(t, s.sessionTurnRecoveryIdentity(key, openAISessionTurnIdentity{}, true).session)
	require.Len(t, s.openaiSessionTurnRecovery.entries, 4096)
}

func TestSessionTurnLimitRecoveryIsolatesPrincipals(t *testing.T) {
	f := newSessionTurnFixture(t, false)
	_, err := f.forward(sessionTurnInput, 11)
	require.NoError(t, err)
	_, err = f.forward(sessionTurnInput, 22)
	require.NoError(t, err)
	require.Len(t, f.requests, 3)
	require.NotEqual(t, f.requests[1].header.Get("session-id"), f.requests[2].header.Get("session-id"))
}

func TestSessionTurnLimitRecoveryRetainsMappingForStatefulContinuation(t *testing.T) {
	f := newSessionTurnFixture(t, false)
	_, err := f.forward(sessionTurnInput, 11)
	require.NoError(t, err)
	body := strings.Replace(sessionTurnInput, `"stream":false`, `"stream":false,"previous_response_id":"resp_recovered"`, 1)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(body))
	c.Request.Header.Set("session-id", "client-session")
	c.Request.Header.Set("thread-id", "client-thread")
	c.Set("api_key", &APIKey{ID: 11})
	ctx := withOpenAISessionTurnRecovery(c.Request.Context(), c, []byte(body))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://turn-limit.example/v1/responses", strings.NewReader(body))
	require.NoError(t, err)
	resp, err := f.service.doOpenAIUpstreamWithSessionTurnRecovery(c, req, "", f.account)
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })
	require.Len(t, f.requests, 3)
	require.Equal(t, f.requests[1].header.Get("session-id"), f.requests[2].header.Get("session-id"))
	require.Equal(t, "resp_recovered", gjson.GetBytes(f.requests[2].body, "previous_response_id").String())
}

func TestSessionTurnLimitRecoveryTicketAndTurnStateExcluded(t *testing.T) {
	for _, ticket := range []bool{false, true} {
		f := newSessionTurnFixture(t, false)
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(sessionTurnInput))
		c.Request.Header.Set("session-id", "client-session")
		c.Set("api_key", &APIKey{ID: 11})
		ctx := withOpenAISessionTurnRecovery(context.Background(), c, []byte(sessionTurnInput))
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://turn-limit.example/v1/responses", strings.NewReader(sessionTurnInput))
		require.NoError(t, err)
		if ticket {
			req = req.WithContext(context.WithValue(ctx, openAICodexTicketReceiptKey{}, &openAICodexTicketReceipt{}))
			_, eligible := f.service.sessionTurnRecoveryEligible(c, req, f.account)
			require.False(t, eligible, "票据绑定交回原发送流程，不得改写其会话")
			continue
		} else {
			req.Header.Set(openAICodexTurnStateHeader, "bound-turn-state")
		}
		_, err = f.service.doOpenAIUpstreamWithSessionTurnRecovery(c, req, "", f.account)
		require.NoError(t, err)
		require.Len(t, f.requests, 1)
	}
}

func TestSessionTurnLimitIdentityPreservesPayload(t *testing.T) {
	body := []byte(`{"input":[{"role":"user","content":"原始历史"}],"prompt_cache_key":"custom-cache","client_metadata":{"session_id":"old-session","thread_id":"old-thread","window_id":"old-thread:8","sequence":9007199254740993,"x-codex-turn-metadata":"{\"session_id\":\"old-session\",\"thread_id\":\"old-thread\",\"request_kind\":\"turn\"}"}}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	req.Header.Set("session-id", "old-session")
	req.Header.Set("thread-id", "old-thread")
	req.Header.Set("x-codex-window-id", "old-thread:8")
	next, err := rewriteOpenAISessionTurnIdentity(req, body, openAISessionTurnIdentity{session: "new-session", thread: "new-thread"})
	require.NoError(t, err)
	raw, err := io.ReadAll(next.Body)
	require.NoError(t, err)
	require.JSONEq(t, gjson.GetBytes(body, "input").Raw, gjson.GetBytes(raw, "input").Raw)
	require.Equal(t, "custom-cache", gjson.GetBytes(raw, "prompt_cache_key").String())
	require.Equal(t, "9007199254740993", gjson.GetBytes(raw, "client_metadata.sequence").Raw)
	require.Equal(t, "new-thread:8", gjson.GetBytes(raw, "client_metadata.window_id").String())
	require.Equal(t, "new-thread:8", next.Header.Get("x-codex-window-id"))
	embedded := gjson.GetBytes(raw, "client_metadata.x-codex-turn-metadata").String()
	require.Equal(t, "new-thread", gjson.Get(embedded, "thread_id").String())
	require.Equal(t, "turn", gjson.Get(embedded, "request_kind").String())
	require.Equal(t, "old-session", req.Header.Get("session-id"), "不能改变原客户端请求")
}

func TestSessionTurnLimitIdentityRemovesNonCanonicalHeaderAliases(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	req.Header["session-id"] = []string{"old-session"}
	req.Header["Session-Id"] = []string{"old-session"}
	req.Header["thread-id"] = []string{"old-thread"}
	next, err := rewriteOpenAISessionTurnIdentity(req, []byte(sessionTurnInput), openAISessionTurnIdentity{session: "new-session", thread: "new-thread"})
	require.NoError(t, err)
	for key, values := range next.Header {
		if strings.EqualFold(key, "session-id") {
			require.Equal(t, "Session-Id", key)
			require.Equal(t, []string{"new-session"}, values)
		}
	}
	require.NotContains(t, next.Header, "thread-id")
	require.Equal(t, "new-thread", next.Header.Get("thread-id"))
}

func TestSessionTurnLimitRecoveryFirstOutputTimeoutDoesNotFailover(t *testing.T) {
	for _, semantic := range []bool{false, true} {
		f := newSessionTurnFixture(t, false)
		f.stallRetry, f.flushRetry = true, semantic
		f.service.cfg.Gateway.OpenAIFirstOutputTimeoutSeconds = 1
		f.service.rateLimitService = nil
		body := strings.Replace(sessionTurnInput, `"stream":false`, `"stream":true`, 1)
		writer, err := f.forward(body, 11)
		require.Error(t, err)
		var failover *UpstreamFailoverError
		require.False(t, errors.As(err, &failover))
		require.Len(t, f.requests, 2)
		require.Contains(t, writer.Body.String(), "session_turn_recovery_failed")
	}
}

func TestSessionTurnLimitRecoveryInvalidMetadataDoesNotPoisonEpoch(t *testing.T) {
	f := newSessionTurnFixture(t, false)
	bad := http.Header{"X-Codex-Turn-Metadata": []string{"invalid-json"}}
	_, err := f.forward(sessionTurnInput, 11, bad)
	require.Error(t, err)
	require.Len(t, f.requests, 1)
	require.Empty(t, f.service.openaiSessionTurnRecovery.entries)
	f.always = true
	_, err = f.forward(sessionTurnInput, 11)
	require.Error(t, err)
	require.Len(t, f.requests, 3)
	_, err = f.forward(sessionTurnInput, 11, bad)
	require.Error(t, err)
	var failover *UpstreamFailoverError
	require.False(t, errors.As(err, &failover))
	require.Len(t, f.requests, 3, "本地metadata错误不能再发送请求")
}
