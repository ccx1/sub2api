package service

import (
	"context"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/require"
)

// CPS 兼容 TLS（默认）走 HTTP/1.1：Go 的分块读取器和 gzip 解压常把末事件与 io.EOF
// 放在同一次 Read 里返回。预取在首个语义输出/终态处提前返回时必须保留这个结束状态，
// 否则交付阶段回放完前缀后会一直阻塞到流空闲超时（默认 180 秒）才结算用量、释放并发。
func TestOpenAICPSHTTPFinishesWhenFinalEventArrivesWithEOF(t *testing.T) {
	split := strings.Index(cpsHTTPStream, "event: response.completed")
	require.Positive(t, split)
	for name, newBody := range map[string]func() io.ReadCloser{
		"whole_stream_with_eof": func() io.ReadCloser {
			return io.NopCloser(iotest.DataErrReader(strings.NewReader(cpsHTTPStream)))
		},
		"final_chunk_with_eof": func() io.ReadCloser {
			return io.NopCloser(io.MultiReader(strings.NewReader(cpsHTTPStream[:split]), iotest.DataErrReader(strings.NewReader(cpsHTTPStream[split:]))))
		},
	} {
		t.Run(name, func(t *testing.T) {
			body := []byte(`{"model":"gpt-5.5","stream":true}`)
			s, u, a, c, w := cpsHTTPFixture(t, body, "")
			// 修复前这里会等满空闲超时并返回 upstream SSE data interval timeout。
			s.cfg.Gateway.StreamDataIntervalTimeout = 2
			u.resp.Body = newBody()

			result, err := s.Forward(context.Background(), c, a, body)

			require.NoError(t, err)
			require.NotNil(t, result)
			require.False(t, result.UsageUnavailable)
			require.Equal(t, 8, result.Usage.InputTokens)
			require.Equal(t, 3, result.Usage.CacheReadInputTokens)
			require.Equal(t, "response.completed", result.UpstreamTerminalEvent)
			require.Equal(t, cpsHTTPStream, w.Body.String())
		})
	}
}
