package repository

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/klauspost/compress/zstd"
	"github.com/stretchr/testify/require"
)

type compressionBudgetRoundTripper func(*http.Request) (*http.Response, error)

const compressionBudgetEncoderCount = 4

func (f compressionBudgetRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func compressionBudgetRequest(t *testing.T, payload string) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "https://egress.example/v1/responses", strings.NewReader(payload))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	return req
}

func compressionBudgetTransport(observe func(*http.Request) error) *upstreamRequestCompressionTransport {
	return &upstreamRequestCompressionTransport{
		rules:     []config.UpstreamRequestCompressionRule{{Origin: "https://egress.example", Encoding: "gzip"}},
		gzipHosts: []string{"chatgpt.com"},
		base: compressionBudgetRoundTripper(func(req *http.Request) (*http.Response, error) {
			defer req.Body.Close()
			if err := observe(req); err != nil {
				return nil, err
			}
			return &http.Response{StatusCode: http.StatusCreated, Header: make(http.Header), Body: http.NoBody}, nil
		}),
	}
}

func compressionBudgetDecode(req *http.Request) ([]byte, error) {
	switch req.Header.Get("Content-Encoding") {
	case "gzip":
		reader, err := gzip.NewReader(req.Body)
		if err != nil {
			return nil, err
		}
		defer reader.Close()
		return io.ReadAll(reader)
	case "zstd":
		reader, err := zstd.NewReader(req.Body)
		if err != nil {
			return nil, err
		}
		defer reader.Close()
		return io.ReadAll(reader)
	default:
		return io.ReadAll(req.Body)
	}
}

func holdCompressionBudget(t *testing.T, transport http.RoundTripper, payload string) func() {
	t.Helper()
	entered, release := make(chan struct{}, compressionBudgetEncoderCount), make(chan struct{})
	results := make(chan error, compressionBudgetEncoderCount)
	var once sync.Once
	finish := func() {
		once.Do(func() {
			close(release)
			for range compressionBudgetEncoderCount {
				require.NoError(t, <-results)
			}
		})
	}
	t.Cleanup(finish)
	for range compressionBudgetEncoderCount {
		req := compressionBudgetRequest(t, payload)
		req.GetBody = func() (io.ReadCloser, error) {
			entered <- struct{}{}
			<-release
			return io.NopCloser(strings.NewReader(payload)), nil
		}
		go func() { _, err := transport.RoundTrip(req); results <- err }()
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for range compressionBudgetEncoderCount {
		select {
		case <-entered:
		case <-ctx.Done():
			t.Fatal("gzip requests did not enter all encoding slots")
		}
	}
	return finish
}

func requireCompressionBudgetRoundTrip(t *testing.T, transport http.RoundTripper, req *http.Request) {
	t.Helper()
	result := make(chan error, 1)
	go func() { _, err := transport.RoundTrip(req); result <- err }()
	select {
	case err := <-result:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("compression budget must not queue outbound requests")
	}
}

func TestUpstreamGzipBudgetBusyForwardsOriginalAndPreservesZstd(t *testing.T) {
	payload := `{"input":"` + strings.Repeat("budget payload ", 2048) + `"}`
	var gzipCalls, plainCalls, zstdCalls atomic.Int32
	transport := compressionBudgetTransport(func(req *http.Request) error {
		body, err := compressionBudgetDecode(req)
		if err != nil || !bytes.Equal(body, []byte(payload)) {
			return errors.New("outbound request body was changed")
		}
		switch req.Header.Get("Content-Encoding") {
		case "gzip":
			gzipCalls.Add(1)
		case "zstd":
			zstdCalls.Add(1)
		default:
			plainCalls.Add(1)
		}
		return nil
	})
	release := holdCompressionBudget(t, transport, payload)
	var replayCalls atomic.Int32
	busy := compressionBudgetRequest(t, payload)
	busy.GetBody = func() (io.ReadCloser, error) { replayCalls.Add(1); return nil, errors.New("must not replay") }
	requireCompressionBudgetRoundTrip(t, transport, busy)
	require.Zero(t, replayCalls.Load())
	require.EqualValues(t, 1, plainCalls.Load())
	require.Empty(t, busy.Header.Get("Content-Encoding"))
	require.EqualValues(t, len(payload), busy.ContentLength)
	codex := compressionBudgetRequest(t, payload)
	endpoint, err := url.Parse("https://chatgpt.com/backend-api/codex/responses")
	require.NoError(t, err)
	codex.URL = endpoint
	codex.Host = endpoint.Host
	ctx := service.WithOpenAICodexHTTPRequest(codex.Context())
	ctx = service.WithCodexAccountRequestCompression(ctx, &service.Account{Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Extra: map[string]any{"codex_request_compression": true}})
	requireCompressionBudgetRoundTrip(t, transport, codex.WithContext(ctx))
	require.EqualValues(t, 1, zstdCalls.Load())
	release()
	require.EqualValues(t, compressionBudgetEncoderCount, gzipCalls.Load())
	_, err = transport.RoundTrip(compressionBudgetRequest(t, payload))
	require.NoError(t, err)
	require.EqualValues(t, compressionBudgetEncoderCount+1, gzipCalls.Load())
}

type compressionBudgetBrokenReader struct{}

func (compressionBudgetBrokenReader) Read([]byte) (int, error) {
	return 0, errors.New("synthetic replay read failure")
}

func TestUpstreamGzipBudgetFailuresReleaseSlotsAndPreserveBody(t *testing.T) {
	payload := `{"input":"` + strings.Repeat("budget payload ", 2048) + `"}`
	for name, replay := range map[string]func() (io.ReadCloser, error){
		"get_body_error": func() (io.ReadCloser, error) { return nil, errors.New("synthetic replay failure") },
		"nil_replay":     func() (io.ReadCloser, error) { return nil, nil },
		"read_error":     func() (io.ReadCloser, error) { return io.NopCloser(compressionBudgetBrokenReader{}), nil },
		"short_body":     func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(payload[:len(payload)-1])), nil },
		"long_body":      func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(payload + " ")), nil },
	} {
		t.Run(name, func(t *testing.T) {
			var codings []string
			transport := compressionBudgetTransport(func(req *http.Request) error {
				body, err := compressionBudgetDecode(req)
				require.NoError(t, err)
				require.Equal(t, payload, string(body))
				codings = append(codings, req.Header.Get("Content-Encoding"))
				return nil
			})
			for range compressionBudgetEncoderCount {
				req := compressionBudgetRequest(t, payload)
				req.GetBody = replay
				_, err := transport.RoundTrip(req)
				require.NoError(t, err)
			}
			_, err := transport.RoundTrip(compressionBudgetRequest(t, payload))
			require.NoError(t, err)
			require.Equal(t, []string{"", "", "", "", "gzip"}, codings)
		})
	}
}

func TestUpstreamGzipBudgetReleasesBeforeNetworkFailure(t *testing.T) {
	payload := `{"input":"` + strings.Repeat("budget payload ", 2048) + `"}`
	var calls int
	transport := compressionBudgetTransport(func(req *http.Request) error {
		require.Equal(t, "gzip", req.Header.Get("Content-Encoding"))
		body, err := compressionBudgetDecode(req)
		require.NoError(t, err)
		require.Equal(t, payload, string(body))
		calls++
		if calls <= compressionBudgetEncoderCount {
			return errors.New("synthetic network failure")
		}
		return nil
	})
	for range compressionBudgetEncoderCount {
		_, err := transport.RoundTrip(compressionBudgetRequest(t, payload))
		require.EqualError(t, err, "synthetic network failure")
	}
	_, err := transport.RoundTrip(compressionBudgetRequest(t, payload))
	require.NoError(t, err)
	require.Equal(t, compressionBudgetEncoderCount+1, calls)
}
