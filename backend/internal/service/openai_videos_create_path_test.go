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
)

func TestOpenAIVideoCreatePathActualHTTP(t *testing.T) {
	for _, configured := range []string{"", "/v1/videos", " /v1/videos/generations "} {
		for _, alias := range []string{"/v1/videos", "/v1/videos/generations"} {
			t.Run(configured+alias, func(t *testing.T) {
				want := "/prefix/v1/videos"
				if configured == " /v1/videos/generations " {
					want += "/generations"
				}
				var calls atomic.Int32
				server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls.Add(1)
					require.Equal(t, want, r.URL.Path)
					require.Equal(t, http.MethodPost, r.Method)
					require.Equal(t, "Bearer fixture-video-key", r.Header.Get("Authorization"))
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, `{"id":"upstream-task","status":"queued"}`)
				}))
				t.Cleanup(server.Close)
				account := videoTransportAccount(server.URL + "/prefix/v1/")
				account.Credentials["openai_video_create_path"] = configured
				svc := &OpenAIGatewayService{httpUpstream: videoLoopbackUpstream{client: server.Client()}}
				body := []byte(`{"model":"video-public","seconds":5}`)
				c, recorder := videoTransportContext(http.MethodPost, alias, body)
				result, created, err := svc.ForwardOpenAIVideo(context.Background(), c, account,
					OpenAIVideoEndpointCreate, "", "", body, "application/json", GrokMediaRequestInfo{Model: "video-public", DurationSeconds: 5})
				require.NoError(t, err)
				require.NotNil(t, result)
				require.Equal(t, "upstream-task", created.UpstreamTaskID)
				require.Empty(t, recorder.Body.String())
				require.Equal(t, int32(1), calls.Load())
			})
		}
	}
}

func TestOpenAIVideoCreatePathRejectsUnsafeBeforeHTTP(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusNotImplemented)
	}))
	defer server.Close()
	for _, value := range []any{"https://elsewhere.invalid/v1/videos", "//elsewhere.invalid/videos", "/v1/videos?key=secret", "/v1/videos#x", "/v1/videos/../responses", "/v1/videos/generations/", true, 1} {
		account := videoTransportAccount(server.URL)
		account.Credentials["openai_video_create_path"] = value
		svc := &OpenAIGatewayService{httpUpstream: videoLoopbackUpstream{client: server.Client()}}
		c, _ := videoTransportContext(http.MethodPost, "/v1/videos", nil)
		_, _, err := svc.ForwardOpenAIVideo(context.Background(), c, account, OpenAIVideoEndpointCreate,
			"", "", []byte(`{"model":"video-public","seconds":5}`), "application/json", GrokMediaRequestInfo{Model: "video-public", DurationSeconds: 5})
		require.ErrorContains(t, err, "openai_video_create_path")
	}
	require.Zero(t, calls.Load())
}

func TestOpenAIVideoCreatePathDoesNotChangeLookup(t *testing.T) {
	for _, endpoint := range []GrokMediaEndpoint{OpenAIVideoEndpointStatus, OpenAIVideoEndpointContent} {
		t.Run(string(endpoint), func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				want := "/v1/videos/upstream-task"
				if endpoint == OpenAIVideoEndpointContent {
					want += "/content"
					w.Header().Set("Content-Type", "video/mp4")
				} else {
					w.Header().Set("Content-Type", "application/json")
				}
				require.Equal(t, http.MethodGet, r.Method)
				require.Equal(t, want, r.URL.Path)
				_, _ = io.WriteString(w, `{"id":"upstream-task","status":"completed"}`)
			}))
			defer server.Close()
			account := videoTransportAccount(server.URL)
			account.Credentials["openai_video_create_path"] = "/v1/videos/generations"
			svc := &OpenAIGatewayService{httpUpstream: videoLoopbackUpstream{client: server.Client()}}
			c, _ := videoTransportContext(http.MethodGet, "/v1/videos/video_proxy_fixture", nil)
			_, _, err := svc.ForwardOpenAIVideo(context.Background(), c, account, endpoint,
				"video_proxy_fixture", "upstream-task", nil, "", GrokMediaRequestInfo{})
			require.NoError(t, err)
		})
	}
}
