//go:build unit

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
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/stretchr/testify/require"
)

type deepseekLoopbackUpstream struct {
	target string
	client *http.Client
}

func (u *deepseekLoopbackUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	if req.URL.Host != "deepseek-test.invalid" {
		return nil, context.Canceled
	}
	copy := req.Clone(req.Context())
	copy.URL.Scheme = "http"
	copy.URL.Host = strings.TrimPrefix(u.target, "http://")
	copy.Host = "deepseek-test.invalid"
	return u.client.Do(copy)
}

func (u *deepseekLoopbackUpstream) DoWithTLS(req *http.Request, proxy string, id int64, concurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, proxy, id, concurrency)
}

// 真正通过 HTTP 连接验证请求及响应读取；不访问任何外部地址。
func TestDeepseekToolsLoopbackHTTPAndUnknownUpload(t *testing.T) {
	var received atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received.Add(1)
		require.Equal(t, "Bearer sk-dstest", r.Header.Get("Authorization"))
		require.Equal(t, http.MethodPost, r.Method)
		switch r.URL.Path {
		case "/proxy/v1/tools/search":
			body, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			require.JSONEq(t, `{"query":"local fixture"}`, string(body))
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"results":[{"title":"local result"}]}`)
		case "/proxy/v1/files":
			// 响应丢失可能已经创建文件，保持持久配额占位且不重试。
			conn, _, err := w.(http.Hijacker).Hijack()
			require.NoError(t, err)
			_ = conn.Close()
		default:
			t.Errorf("unmodeled request: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotImplemented)
		}
	}))
	defer upstream.Close()
	store := &testDeepseekFileCache{}
	service := &OpenAIGatewayService{cfg: &config.Config{}, cache: store,
		httpUpstream: &deepseekLoopbackUpstream{target: upstream.URL, client: upstream.Client()}}
	account := newDeepseekToolsTestAccount("https://deepseek-test.invalid/proxy")
	body := []byte(`{"query":"local fixture"}`)
	c, response := newDeepseekToolsTestContext(http.MethodPost, "/v1/tools/search", body)
	result, err := forwardDeepseekToolsTest(service, c, account, 7, "search", body, "application/json")
	require.NoError(t, err)
	require.Equal(t, int64(1), received.Load())
	require.Equal(t, 1, result.Usage.Units)
	require.JSONEq(t, `{"results":[{"title":"local result"}]}`, response.Body.String())
	upload, contentType := deepseekUploadForm(t, "user_data")
	c, _ = newDeepseekToolsTestContext(http.MethodPost, "/v1/files", upload)
	_, err = forwardDeepseekToolsTest(service, c, account, 7, "files_create", upload, contentType)
	require.ErrorContains(t, err, "storage remains reserved")
	require.Len(t, store.holds[7], 1)
	require.Equal(t, int64(2), received.Load(), "no automatic replay after ambiguous upload")
}
