//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestOpenAIVideoTaskAliasesPreserveIndependentMetadata(t *testing.T) {
	body := []byte(`{"id":"owned-task","task_id":"owned-task","request_id":"trace-id","status_url":"https://upstream.invalid/v1/videos/owned-task?secret=fixture","poll_url":"/v1/videos/generations/owned-task","task_url":"/v1/videos/other-task","metadata":{"id":"owned-task","request_id":"owned-task"},"data":{"id":"owned-task","task_id":"owned-task","request_id":"owned-task","url":"/v1/videos/generations/owned-task/"}}`)
	updated, err := rewriteOpenAIVideoTask(body, "owned-task", "public-task", "/v1/videos/public-task/content")
	require.NoError(t, err)
	for _, path := range []string{"id", "task_id", "data.id", "data.task_id", "data.request_id"} {
		require.Equal(t, "public-task", gjson.GetBytes(updated, path).String(), path)
	}
	for _, path := range []string{"status_url", "poll_url", "data.url"} {
		require.Equal(t, "/v1/videos/public-task", gjson.GetBytes(updated, path).String(), path)
	}
	require.Equal(t, "trace-id", gjson.GetBytes(updated, "request_id").String())
	require.Equal(t, "owned-task", gjson.GetBytes(updated, "metadata.id").String())
	require.Equal(t, "owned-task", gjson.GetBytes(updated, "metadata.request_id").String())
	require.Equal(t, "/v1/videos/other-task", gjson.GetBytes(updated, "task_url").String())
	require.NotContains(t, string(updated), "secret=")
}

func TestOpenAIVideoTaskAliasesActualHTTPCreateAndPoll(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		require.Equal(t, "Bearer fixture-video-key", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Location", "https://upstream.invalid/v1/videos/owned-task")
		_, _ = io.WriteString(w, `{"id":"owned-task","task_id":"owned-task","request_id":"trace-id","status":"completed","url":"https://upstream.invalid/v1/videos/owned-task","status_url":"https://upstream.invalid/v1/videos/owned-task","data":{"id":"owned-task","task_id":"owned-task","request_id":"owned-task","poll_url":"https://upstream.invalid/v1/videos/generations/owned-task"},"metadata":{"id":"metadata-id","url":"https://cdn.invalid/signed.mp4"}}`)
	}))
	defer server.Close()
	svc := &OpenAIGatewayService{httpUpstream: videoLoopbackUpstream{client: server.Client()}}
	account := videoTransportAccount(server.URL)
	body := []byte(`{"model":"video-public","seconds":5,"prompt":"waves"}`)
	info, err := ParseOpenAIVideoRequest("application/json", body)
	require.NoError(t, err)
	c, rec := videoTransportContext(http.MethodPost, "/v1/videos", body)
	result, creation, err := svc.ForwardOpenAIVideo(context.Background(), c, account, OpenAIVideoEndpointCreate, "", "", body, "application/json", info)
	require.NoError(t, err)
	require.NotNil(t, creation)
	require.Empty(t, rec.Body.String())
	require.Zero(t, result.VideoCount)
	creation.WriteResponse()
	assertOpenAIVideoPublicAliases(t, rec, result.ResponseID)
	require.Equal(t, "queued", gjson.Get(rec.Body.String(), "status").String())
	c, rec = videoTransportContext(http.MethodGet, "/v1/videos/"+result.ResponseID, nil)
	completed, creation, err := svc.ForwardOpenAIVideo(WithOpenAIVideoBinding(context.Background(), OpenAIVideoAccountFingerprint(account)), c, account, OpenAIVideoEndpointStatus, result.ResponseID, "owned-task", nil, "", info)
	require.NoError(t, err)
	require.Nil(t, creation)
	require.Equal(t, 1, completed.VideoCount)
	assertOpenAIVideoPublicAliases(t, rec, result.ResponseID)
	require.Equal(t, int32(2), calls.Load())
}

func assertOpenAIVideoPublicAliases(t *testing.T, rec *httptest.ResponseRecorder, publicID string) {
	t.Helper()
	for _, path := range []string{"id", "task_id", "data.id", "data.task_id", "data.request_id"} {
		require.Equal(t, publicID, gjson.Get(rec.Body.String(), path).String(), path)
	}
	for _, path := range []string{"url", "status_url", "data.poll_url"} {
		require.Equal(t, "/v1/videos/"+publicID, gjson.Get(rec.Body.String(), path).String(), path)
	}
	require.Empty(t, rec.Header().Get("Location"), "默认响应头策略不透传 Location")
	require.Equal(t, "trace-id", gjson.Get(rec.Body.String(), "request_id").String())
	require.Equal(t, "metadata-id", gjson.Get(rec.Body.String(), "metadata.id").String())
	require.Equal(t, "/v1/videos/"+publicID+"/content", gjson.Get(rec.Body.String(), "metadata.url").String())
	require.NotContains(t, rec.Body.String(), "upstream.invalid")
	require.NotContains(t, rec.Body.String(), "cdn.invalid")
}
