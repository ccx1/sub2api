package service

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/stretchr/testify/require"
)

type cpsDelayedHeaders struct {
	HTTPUpstream
	delay    time.Duration
	response *http.Response
	calls    int
}

func prepareCPSTimeoutTest(t *testing.T) {
	t.Helper()
	// 共享编码器在虚拟时间 bubble 外创建，避免其内部 channel 绑定到某个用例。
	_, err := compressOpenAICPSBody([]byte(`{}`))
	require.NoError(t, err)
}

func (u *cpsDelayedHeaders) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	u.calls++
	select {
	case <-req.Context().Done():
		return nil, req.Context().Err()
	case <-time.After(u.delay):
		return u.response, nil
	}
}

func (u *cpsDelayedHeaders) DoWithTLS(req *http.Request, proxy string, id int64, concurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, proxy, id, concurrency)
}

func TestOpenAICPSHTTPFirstOutputIncludesHeaderWait(t *testing.T) {
	prepareCPSTimeoutTest(t)
	synctest.Test(t, func(t *testing.T) {
		body := []byte(`{"model":"gpt-5.5","stream":true}`)
		s, u, account, c, _ := cpsHTTPFixture(t, body, cpsHTTPStream)
		s.cfg.Gateway.OpenAIFirstOutputTimeoutSeconds = 1
		delayed := &cpsDelayedHeaders{delay: 2 * time.Second, response: u.resp}
		s.httpUpstream = delayed
		start := time.Now()
		_, err := s.Forward(t.Context(), c, account, body)
		require.ErrorIs(t, err, errOpenAISSEFirstOutput)
		require.Equal(t, time.Second, time.Since(start))
		require.Equal(t, 1, delayed.calls)
		var failover *UpstreamFailoverError
		require.NotErrorAs(t, err, &failover, "发送后的超时不能自动重放")
	})
}

func TestOpenAICPSHTTPFirstOutputSharesBudgetAcrossHeadersAndBody(t *testing.T) {
	prepareCPSTimeoutTest(t)
	synctest.Test(t, func(t *testing.T) {
		body := []byte(`{"model":"gpt-5.5","stream":true}`)
		s, u, account, c, _ := cpsHTTPFixture(t, body, "")
		s.cfg.Gateway.OpenAIFirstOutputTimeoutSeconds = 2
		reader, writer := io.Pipe()
		u.resp.Body = reader
		s.httpUpstream = &cpsDelayedHeaders{delay: time.Second, response: u.resp}
		done := make(chan struct{})
		go func() {
			defer close(done)
			defer writer.Close()
			time.Sleep(2500 * time.Millisecond)
			_, _ = io.WriteString(writer, cpsHTTPStream)
		}()
		start := time.Now()
		_, err := s.Forward(t.Context(), c, account, body)
		require.ErrorIs(t, err, errOpenAISSEFirstOutput)
		require.Equal(t, 2*time.Second, time.Since(start))
		<-done
	})
}

func TestOpenAICPSHTTPHeaderBudgetRespectsHighEffortAndDisabledTimeout(t *testing.T) {
	prepareCPSTimeoutTest(t)
	for _, test := range []struct {
		name         string
		effort       string
		normal, high int
	}{
		{"high effort", "high", 1, 3},
		{"disabled", "low", 0, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				body := []byte(`{"model":"gpt-5.5","stream":true,"reasoning":{"effort":"` + test.effort + `"}}`)
				s, u, account, c, w := cpsHTTPFixture(t, body, cpsHTTPStream)
				s.cfg.Gateway.OpenAIFirstOutputTimeoutSeconds = test.normal
				s.cfg.Gateway.OpenAIHighEffortFirstOutputTimeoutSeconds = test.high
				s.httpUpstream = &cpsDelayedHeaders{delay: 2 * time.Second, response: u.resp}
				_, err := s.Forward(t.Context(), c, account, body)
				require.NoError(t, err)
				require.Equal(t, cpsHTTPStream, w.Body.String())
			})
		})
	}
}

func TestOpenAICPSHTTPFirstOutputTimerStopsAfterOutput(t *testing.T) {
	prepareCPSTimeoutTest(t)
	synctest.Test(t, func(t *testing.T) {
		body := []byte(`{"model":"gpt-5.5","stream":true}`)
		s, u, account, c, _ := cpsHTTPFixture(t, body, "")
		s.cfg.Gateway.OpenAIFirstOutputTimeoutSeconds = 1
		reader, writer := io.Pipe()
		u.resp.Body = reader
		go func() {
			defer writer.Close()
			_, _ = io.WriteString(writer, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\n")
			time.Sleep(2 * time.Second)
			_, _ = io.WriteString(writer, "data: {\"type\":\"response.completed\",\"response\":"+strings.TrimSpace(cpsHTTPFinal)+"}\n\n")
		}()
		_, err := s.Forward(t.Context(), c, account, body)
		require.NoError(t, err)
	})
}
