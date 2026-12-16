package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/stretchr/testify/require"
)

func TestAPIKeyImagesStreamTerminalFailure(t *testing.T) {
	refusal := `{"type":"error","error":{"type":"image_generation_user_error","code":"content_policy_violation","message":"Rejected by the safety system"}}`
	complete := `{"type":"image_generation.completed","b64_json":"ZmluYWw=","usage":{"input_tokens":10,"output_tokens":18}}`
	for _, interval := range []int{0, 60} {
		for _, tc := range []struct {
			name, wire string
			count      int
			status     int
			safety     bool
		}{
			{"safety_event", "data: " + refusal + "\n\ndata: [DONE]\n\n", 0, 400, true},
			{"flat_error", "event: error\ndata: {\"type\":\"error\",\"code\":\"content_filter\",\"message\":\"Rejected\"}\n\n", 0, 400, true},
			{"untyped_error", "data: {\"error\":{\"type\":\"api_error\",\"message\":\"Generation failed\"}}\n\n", 0, 502, false},
			{"response_failed", "data: {\"type\":\"response.failed\",\"response\":{\"id\":\"resp_mock\",\"error\":{\"type\":\"server_error\",\"message\":\"Failed\"}}}\n\n", 0, 502, false},
			{"response_incomplete", "data: {\"type\":\"response.incomplete\",\"response\":{\"id\":\"resp_mock\",\"incomplete_details\":{\"reason\":\"max_output_tokens\"}}}\n\n", 0, 502, false},
			{"raw_json_error", `{"error":{"type":"invalid_request_error","code":"content_filter","message":"Rejected"}}`, 0, 400, true},
			{"partial_success_then_refusal", "data: " + complete + "\n\ndata: " + refusal + "\n\n", 1, 400, true},
			{"partial_without_final", "data: {\"type\":\"image_generation.partial_image\",\"b64_json\":\"AA==\",\"partial_image_index\":0}\n\n", 0, 0, false},
			{"empty_stream", "data: [DONE]\n\n", 0, 0, false},
		} {
			t.Run(fmt.Sprintf("interval_%d/%s", interval, tc.name), func(t *testing.T) {
				body := []byte(`{"model":"gpt-image-2","prompt":"mock image","stream":true}`)
				c, rec := newOpenAIImagesTestContext(t, body)
				upstream := &httpUpstreamRecorder{resp: &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": {"text/event-stream"}},
					Body:       io.NopCloser(strings.NewReader(tc.wire)),
				}}
				svc := newOpenAIImagesTestService(upstream)
				svc.cfg.Gateway.ImageStreamDataIntervalTimeout = interval
				parsed, err := svc.ParseOpenAIImagesRequest(c, body)
				require.NoError(t, err)
				account := &Account{ID: 7, Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
					Credentials: map[string]any{"api_key": "mock-key"}}
				result, err := svc.ForwardImages(context.Background(), c, account, body, parsed, "")
				require.Error(t, err, "a failed stream must not enter the success/zero-cost usage path")
				if tc.status > 0 {
					var upstreamErr *OpenAIImagesUpstreamError
					require.ErrorAs(t, err, &upstreamErr)
					require.Equal(t, tc.status, upstreamErr.StatusCode)
					marker, ok := GetOpsStreamError(c)
					require.True(t, ok)
					require.Equal(t, tc.status, marker.IntendedStatus)
					require.Equal(t, tc.safety, marker.RequestScoped)
				} else {
					marker, ok := GetOpsStreamError(c)
					require.True(t, ok, "无图片终态也必须留下失败证据")
					require.Equal(t, http.StatusBadGateway, marker.IntendedStatus)
					require.False(t, marker.RequestScoped)
				}
				if tc.count == 0 {
					require.Nil(t, result)
				} else {
					require.NotNil(t, result, "completed images remain available for billing after a later error")
					require.Equal(t, tc.count, result.ImageCount)
					require.Equal(t, 18, result.Usage.OutputTokens)
				}
				require.Equal(t, http.StatusOK, rec.Code, "the stream's committed HTTP status is preserved")
				require.Equal(t, tc.wire, rec.Body.String(), "passthrough must deliver the original events once")
			})
		}
	}
}

type imageFailureLoopbackUpstream struct{ client *http.Client }

func (u *imageFailureLoopbackUpstream) Do(r *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	return u.client.Do(r)
}

func (u *imageFailureLoopbackUpstream) DoWithTLS(r *http.Request, p string, id int64, concurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(r, p, id, concurrency)
}

func TestAPIKeyImagesStreamTerminalFailureActualHTTP(t *testing.T) {
	for _, tc := range []struct {
		name, wire string
		failed     bool
	}{
		{"rejected", "data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"type\":\"server_error\",\"message\":\"fixture failure\"}}}\n\n", true},
		{"completed", "data: {\"type\":\"image_generation.completed\",\"b64_json\":\"ZmluYWw=\"}\n\ndata: [DONE]\n\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				require.Equal(t, http.MethodPost, r.Method)
				require.Equal(t, "/v1/images/generations", r.URL.Path)
				require.Equal(t, "Bearer sk-test", r.Header.Get("Authorization"))
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				require.Contains(t, string(body), `"prompt":"fixture"`)
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, tc.wire)
			}))
			t.Cleanup(server.Close)
			body := []byte(`{"model":"gpt-image-2","prompt":"fixture","stream":true}`)
			c, rec := newOpenAIImagesTestContext(t, body)
			svc := newOpenAIImagesTestService(&imageFailureLoopbackUpstream{client: server.Client()})
			account := newOpenAIImagesAPIKeyAccount()
			account.Credentials["base_url"] = server.URL
			parsed, err := svc.ParseOpenAIImagesRequest(c, body)
			require.NoError(t, err)
			result, err := svc.ForwardImages(context.Background(), c, account, body, parsed, "")
			if tc.failed {
				require.Error(t, err)
				require.Nil(t, result)
			} else {
				require.NoError(t, err)
				require.Equal(t, 1, result.ImageCount)
			}
			require.Equal(t, 1, calls, "流内错误不得重放上游请求")
			require.Equal(t, tc.wire, rec.Body.String())
		})
	}
}

func TestAPIKeyImagesStreamErrorRequestID(t *testing.T) {
	const refusal = `{"type":"error","error":{"code":"moderation_blocked","message":"Rejected"}}`
	for _, tc := range []struct {
		name, event, headerID, wantID string
	}{
		{"header_fallback", refusal, " req_header ", "req_header"},
		{"event_precedence", `{"type":"response.failed","response":{"id":"resp_event","error":{"code":"moderation_blocked","message":"Rejected"}}}`, "req_header", "resp_event"},
		{"no_id", refusal, "", ""},
	} {
		for _, count := range []int{0, 1} {
			t.Run(fmt.Sprintf("%s/images_%d", tc.name, count), func(t *testing.T) {
				body := []byte(`{"model":"gpt-image-2","prompt":"mock image","stream":true}`)
				c, rec := newOpenAIImagesTestContext(t, body)
				wire := ""
				if count > 0 {
					wire = "data: {\"type\":\"image_generation.completed\",\"b64_json\":\"ZmluYWw=\"}\n\n"
				}
				wire += "data: " + tc.event + "\n\n"
				svc := newOpenAIImagesTestService(&httpUpstreamRecorder{resp: &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": {"text/event-stream"}, "X-Request-Id": {tc.headerID}},
					Body:       io.NopCloser(strings.NewReader(wire)),
				}})
				parsed, err := svc.ParseOpenAIImagesRequest(c, body)
				require.NoError(t, err)
				result, err := svc.ForwardImages(context.Background(), c, newOpenAIImagesAPIKeyAccount(), body, parsed, "")
				var upstreamErr *OpenAIImagesUpstreamError
				require.ErrorAs(t, err, &upstreamErr)
				require.Equal(t, tc.wantID, upstreamErr.UpstreamRequestID)
				if count == 0 {
					require.Nil(t, result)
				} else {
					require.NotNil(t, result)
					require.Equal(t, count, result.ImageCount)
				}
				require.Equal(t, wire, rec.Body.String(), "request ID fallback must not rewrite the stream")
			})
		}
	}
}

func TestAPIKeyImagesStreamCompletedWithNullErrorRemainsSuccessful(t *testing.T) {
	body := []byte(`{"model":"gpt-image-2","prompt":"mock image","stream":true}`)
	c, rec := newOpenAIImagesTestContext(t, body)
	wire := "data: {\"type\":\"image_generation.completed\",\"b64_json\":\"ZmluYWw=\",\"error\":null}\n\ndata: [DONE]\n\n"
	svc := newOpenAIImagesTestService(&httpUpstreamRecorder{resp: &http.Response{
		StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}},
		Body: io.NopCloser(strings.NewReader(wire)),
	}})
	parsed, err := svc.ParseOpenAIImagesRequest(c, body)
	require.NoError(t, err)
	result, err := svc.ForwardImages(context.Background(), c, newOpenAIImagesAPIKeyAccount(), body, parsed, "")
	require.NoError(t, err)
	require.Equal(t, 1, result.ImageCount)
	require.Equal(t, wire, rec.Body.String())
}

func TestAPIKeyImagesJSONFailureHasNoSuccessfulResult(t *testing.T) {
	for _, stream := range []bool{false, true} {
		for _, wire := range []string{
			`{"error":{"type":"invalid_request_error","code":"content_filter","message":"Rejected"}}`,
			`{"data":[]}`, `{"usage":{"input_tokens":3}}`, `{invalid`,
		} {
			t.Run(fmt.Sprintf("stream_%t/%s", stream, wire), func(t *testing.T) {
				body := []byte(fmt.Sprintf(`{"model":"gpt-image-2","prompt":"fixture","stream":%t}`, stream))
				c, rec := newOpenAIImagesTestContext(t, body)
				svc := newOpenAIImagesTestService(&httpUpstreamRecorder{resp: &http.Response{
					StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
					Body: io.NopCloser(strings.NewReader(wire)),
				}})
				parsed, err := svc.ParseOpenAIImagesRequest(c, body)
				require.NoError(t, err)
				result, err := svc.ForwardImages(context.Background(), c, newOpenAIImagesAPIKeyAccount(), body, parsed, "")
				require.Error(t, err)
				require.Nil(t, result)
				require.GreaterOrEqual(t, rec.Code, 400)
				require.Contains(t, rec.Body.String(), `"error"`)
			})
		}
	}
}
