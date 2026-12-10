//go:build unit

package service

import (
	"context"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestOpenAIWSHTTPBridgeUsesLatestRPMAndCredential(t *testing.T) {
	selected := &Account{ID: 73, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, GroupIDs: []int64{9}, Credentials: map[string]any{"access_token": "synthetic-old"}}
	latest := *selected
	latest.Extra = map[string]any{"base_rpm": 1}
	latest.Credentials = maps.Clone(selected.Credentials)
	latest.Credentials["access_token"] = "synthetic-new"
	cache := &openAIRPMTestCache{counts: map[int64]int{}}
	calls := 0
	svc := &OpenAIGatewayService{cfg: &config.Config{}, accountRepo: &turnAdmissionRepo{account: &latest}, rpmCache: cache, httpUpstream: &codexTicketFuncUpstream{do: func(req *http.Request) (*http.Response, error) {
		calls++
		require.Equal(t, "Bearer synthetic-new", req.Header.Get("Authorization"))
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(`data: {"type":"response.completed","response":{"id":"resp_latest_test","status":"completed","output":[],"usage":{"input_tokens":1,"output_tokens":1}}}` + "\n\n"))}, nil
	}}}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/responses", nil)
	group := int64(9)
	c.Set("api_key", &APIKey{ID: 7, GroupID: &group, AllowLongContext: true})
	body := []byte(`{"type":"response.create","model":"gpt-6-astra","input":"synthetic-current-task"}`)
	forward := func() error {
		_, err := svc.proxyOpenAIWSHTTPBridgeTurn(context.Background(), c, selected, "synthetic-old", body, len(body), "gpt-6-astra", "", "", "", "", 2, nil, func([]byte) error { return nil })
		return err
	}
	require.NoError(t, forward())
	require.ErrorIs(t, forward(), ErrOpenAIRPMExhausted)
	require.Equal(t, 1, calls, "the latest strict limit blocks the next provider write")
	require.Equal(t, 1, cache.counts[selected.ID])
}
