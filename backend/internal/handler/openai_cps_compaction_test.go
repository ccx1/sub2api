package handler

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/klauspost/compress/zstd"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"
)

type cpsCompactionUpstream struct {
	service.HTTPUpstream
	path     string
	body     []byte
	encoding string
	profile  *tlsfingerprint.Profile
}

func (u *cpsCompactionUpstream) DoWithTLS(req *http.Request, proxy string, id int64, concurrency int, profile *tlsfingerprint.Profile) (*http.Response, error) {
	u.profile = profile
	return u.Do(req, proxy, id, concurrency)
}

func (u *cpsCompactionUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	u.path, u.encoding = req.URL.Path, req.Header.Get("Content-Encoding")
	var reader io.Reader = req.Body
	if u.encoding == "zstd" {
		decoder, err := zstd.NewReader(req.Body)
		if err != nil {
			return nil, err
		}
		defer decoder.Close()
		reader = decoder
	}
	var err error
	u.body, err = io.ReadAll(reader)
	if err != nil {
		return nil, err
	}
	response := `{"id":"resp_compact_path","model":"gpt-5.5","output":[],"usage":{"input_tokens":5,"output_tokens":1}}`
	contentType := "application/json"
	if !strings.HasSuffix(u.path, "/compact") {
		contentType = "text/event-stream"
		response = "data: {\"type\":\"response.completed\",\"response\":" + response + "}\n\n"
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {contentType}}, Body: io.NopCloser(strings.NewReader(response))}, nil
}

func TestOpenAICPSCompactionHandlerPreservesPerAccountPath(t *testing.T) {
	for _, test := range []struct {
		name     string
		path     string
		cps      bool
		wantPath string
	}{
		{"cps_body_signal", "/v1/responses", true, "/backend-api/codex/responses"},
		{"normal_body_signal", "/v1/responses", false, "/backend-api/codex/responses/compact"},
		{"explicit_cps_compact", "/v1/responses/compact", true, "/backend-api/codex/responses/compact"},
	} {
		t.Run(test.name, func(t *testing.T) {
			body := []byte(`{"model":"gpt-5.5","stream":false,"input":[{"type":"compaction_trigger"}],"unknown":"keep"}`)
			c := newCompactBodySignalTestContext(t, test.path, body)
			service.SetOpenAICPSRequestBody(c, body)
			h := &OpenAIGatewayHandler{}
			normalized, ok := h.normalizeOpenAIResponsesCompactRequest(c, zap.NewNop(), body)
			require.True(t, ok)
			account := &service.Account{ID: 1, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Status: service.StatusActive, Schedulable: true,
				Credentials: map[string]any{"access_token": "test-token", "chatgpt_account_id": "test-account"},
				Extra:       map[string]any{"openai_cps_enabled": test.cps}}
			upstream := &cpsCompactionUpstream{}
			gateway := service.NewOpenAIGatewayService(excelBPSErrorAccountRepo{account: account}, nil, nil, nil, nil, nil, nil, nil, &config.Config{}, nil, nil, nil, nil, nil, upstream, nil, nil, nil, nil, nil, nil, nil, nil)
			_, err := gateway.Forward(c.Request.Context(), c, account, normalized)
			require.NoError(t, err)
			require.Equal(t, test.wantPath, upstream.path)
			if test.cps {
				require.NotNil(t, upstream.profile)
				require.Equal(t, tlsfingerprint.CPSCompatibilityProfile("http").CacheKey(), upstream.profile.CacheKey())
				require.Equal(t, "zstd", upstream.encoding)
				require.Equal(t, "keep", gjson.GetBytes(upstream.body, "unknown").String())
			} else {
				require.Empty(t, upstream.encoding)
				require.False(t, gjson.GetBytes(upstream.body, "unknown").Exists())
			}
			if test.path == "/v1/responses" {
				require.Equal(t, test.cps, gjson.GetBytes(upstream.body, "stream").Bool())
			}
		})
	}
}

var _ service.HTTPUpstream = (*cpsCompactionUpstream)(nil)
