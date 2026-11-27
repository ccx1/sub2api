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

func TestWanVideoActualHTTPNativeWireAndUsage(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		require.Equal(t, "Bearer fixture-video-key", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			require.Equal(t, "/prefix/api/v1/services/aigc/video-generation/video-synthesis", r.URL.Path)
			require.Equal(t, "enable", r.Header.Get("X-DashScope-Async"))
			body, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			require.Equal(t, "wan3.0-video", gjson.GetBytes(body, "model").String())
			require.Equal(t, "fixture", gjson.GetBytes(body, "input.prompt").String())
			require.Equal(t, int64(30), gjson.GetBytes(body, "parameters.duration").Int())
			require.Equal(t, "720P", gjson.GetBytes(body, "parameters.resolution").String())
			_, _ = io.WriteString(w, `{"output":{"task_id":"wan-task","task_status":"PENDING"}}`)
		} else {
			require.Equal(t, "/prefix/api/v1/tasks/wan-task", r.URL.Path)
			_, _ = io.WriteString(w, `{"output":{"task_id":"wan-task","task_status":"SUCCEEDED","video_url":"https://media.example.invalid/complete.mp4"},"usage":{"duration":31.25,"SR":720}}`)
		}
	}))
	defer server.Close()
	svc := &OpenAIGatewayService{httpUpstream: videoLoopbackUpstream{client: server.Client()}}
	account := videoTransportAccount(server.URL + "/prefix/compatible-mode/v1")
	account.Platform = PlatformQwen
	account.Credentials["qwen_video_protocol"] = "dashscope"
	body := []byte(`{"model":"wan3.0-video","prompt":"fixture","seconds":30,"resolution":"720p"}`)
	info, err := ParseWanVideoRequest("application/json", body)
	require.NoError(t, err)
	c, rec := videoTransportContext(http.MethodPost, "/v1/videos", body)
	result, creation, err := svc.ForwardOpenAIVideo(context.Background(), c, account, OpenAIVideoEndpointCreate, "", "", body, "application/json", info)
	require.NoError(t, err)
	require.Empty(t, rec.Body.String())
	creation.WriteResponse()
	require.Equal(t, "queued", gjson.Get(rec.Body.String(), "status").String())
	require.Equal(t, 30, result.VideoDurationSeconds)
	c, rec = videoTransportContext(http.MethodGet, "/v1/videos/"+result.ResponseID, nil)
	completed, _, err := svc.ForwardOpenAIVideo(context.Background(), c, account, OpenAIVideoEndpointStatus, result.ResponseID, creation.UpstreamTaskID, nil, "", info)
	require.NoError(t, err)
	require.Equal(t, 1, completed.VideoCount)
	require.Equal(t, 31.25, completed.WanBilledSeconds)
	require.Equal(t, 32, completed.VideoDurationSeconds)
	require.Equal(t, "720p", completed.VideoResolution)
	require.Equal(t, int32(2), calls.Load())
}

func TestWanFixedDurationRejectsUnmeteredRequestBeforeHTTP(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(http.StatusNotImplemented) }))
	defer server.Close()
	svc := &OpenAIGatewayService{httpUpstream: videoLoopbackUpstream{client: server.Client()}}
	account := videoTransportAccount(server.URL)
	account.Platform = PlatformQwen
	account.Credentials["qwen_video_protocol"] = "fixed_duration"
	for _, body := range []string{
		`{"model":"wan3.0-video","prompt":"fixture","seconds":2,"media":[{"type":"reference_video","url":"https://media.example.invalid/input.mp4"}]}`,
		`{"model":"wan3.0-video","prompt":"fixture","seconds":2,"audio":true}`,
	} {
		info, err := ParseWanVideoRequest("application/json", []byte(body))
		require.NoError(t, err)
		c, rec := videoTransportContext(http.MethodPost, "/v1/videos", []byte(body))
		_, _, err = svc.ForwardOpenAIVideo(context.Background(), c, account, OpenAIVideoEndpointCreate, "", "", []byte(body), "application/json", info)
		require.Error(t, err)
		require.Equal(t, http.StatusBadRequest, rec.Code)
	}
	require.Zero(t, calls.Load())
}

func TestOpenAIVideoBindingFingerprintChangesOnlyWithConnection(t *testing.T) {
	account := videoTransportAccount("https://video.example.invalid")
	first := OpenAIVideoAccountFingerprint(account)
	account.Extra = map[string]any{"unrelated_note": "changed"}
	require.Equal(t, first, OpenAIVideoAccountFingerprint(account))
	for _, key := range []string{"api_key", "base_url", "qwen_video_protocol"} {
		previous := account.Credentials[key]
		account.Credentials[key] = "changed"
		require.NotEqual(t, first, OpenAIVideoAccountFingerprint(account), key)
		account.Credentials[key] = previous
	}
}

func TestWanVideoAliasesReachEveryUpstreamProtocol(t *testing.T) {
	for _, protocol := range []string{"openai", "dashscope", "fixed_duration"} {
		t.Run(protocol, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				require.Equal(t, wanVideoModel, gjson.GetBytes(body, "model").String())
				w.Header().Set("Content-Type", "application/json")
				if protocol == "dashscope" {
					_, _ = io.WriteString(w, `{"output":{"task_id":"alias-task","task_status":"PENDING"}}`)
				} else {
					_, _ = io.WriteString(w, `{"id":"alias-task","status":"queued"}`)
				}
			}))
			defer server.Close()
			svc := &OpenAIGatewayService{httpUpstream: videoLoopbackUpstream{client: server.Client()}}
			account := videoTransportAccount(server.URL)
			account.Platform = PlatformQwen
			account.Credentials["qwen_video_protocol"] = protocol
			account.Credentials["model_mapping"] = map[string]any{"public-wan": wanVideoModel}
			body := []byte(`{"model":"public-wan","prompt":"alias fixture","seconds":5}`)
			info, err := ParseWanVideoRequest("application/json", body)
			require.NoError(t, err)
			c, _ := videoTransportContext(http.MethodPost, "/v1/videos", body)
			result, creation, err := svc.ForwardOpenAIVideo(context.Background(), c, account, OpenAIVideoEndpointCreate, "", "", body, "application/json", info)
			require.NoError(t, err)
			require.NotNil(t, creation)
			require.Equal(t, "public-wan", result.Model)
			require.Equal(t, wanVideoModel, result.UpstreamModel)
			account.Credentials["model_mapping"] = map[string]any{}
			_, _, err = svc.ForwardOpenAIVideo(context.Background(), c, account, OpenAIVideoEndpointCreate, "", "", body, "application/json", info)
			require.Error(t, err)
			require.Equal(t, int32(1), calls.Load(), "unmapped aliases must fail before upstream generation")
		})
	}
}
