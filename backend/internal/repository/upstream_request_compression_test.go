package repository

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/klauspost/compress/zstd"
	"github.com/stretchr/testify/require"
)

func TestHTTPUpstreamRequestCompressionOnWire(t *testing.T) {
	payload := []byte(`{"input":"` + strings.Repeat("repeated prompt ", 2048) + `"}`)
	for _, coding := range []string{"gzip", "zstd"} {
		t.Run(coding, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				encoded, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				require.Equal(t, coding, r.Header.Get("Content-Encoding"))
				require.Equal(t, int64(len(encoded)), r.ContentLength)
				require.Less(t, len(encoded), len(payload)/10)
				var decoded io.ReadCloser
				if coding == "gzip" {
					decoded, err = gzip.NewReader(bytes.NewReader(encoded))
				} else {
					zr, decodeErr := zstd.NewReader(bytes.NewReader(encoded))
					err = decodeErr
					if err == nil {
						decoded = zr.IOReadCloser()
					}
				}
				require.NoError(t, err)
				got, err := io.ReadAll(decoded)
				require.NoError(t, err)
				require.NoError(t, decoded.Close())
				require.Equal(t, payload, got)
				w.WriteHeader(http.StatusCreated)
			}))
			t.Cleanup(server.Close)
			upstream := NewHTTPUpstream(&config.Config{Gateway: config.GatewayConfig{UpstreamRequestCompression: []config.UpstreamRequestCompressionRule{{Origin: server.URL, Encoding: coding}}}})
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+"/v1/responses", bytes.NewReader(payload))
			require.NoError(t, err)
			req.Header.Set("Content-Type", "application/json")
			resp, err := upstream.Do(req, "", 17, 1)
			require.NoError(t, err)
			require.NoError(t, resp.Body.Close())
			require.Equal(t, http.StatusCreated, resp.StatusCode)
			require.EqualValues(t, 1, calls.Load())
			require.Empty(t, req.Header.Get("Content-Encoding"))
			require.Equal(t, int64(len(payload)), req.ContentLength)
		})
	}
}

func TestHTTPUpstreamCompressionRejectionDoesNotResend(t *testing.T) {
	var calls atomic.Int32
	payload := `{"input":"` + strings.Repeat("repeat ", 1024) + `"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			require.Equal(t, "zstd", r.Header.Get("Content-Encoding"))
			w.Header().Set("Accept-Encoding", "identity")
			w.WriteHeader(http.StatusUnsupportedMediaType)
			_, _ = io.WriteString(w, `{"error":"unsupported request encoding"}`)
			return
		}
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		require.Equal(t, payload, string(body))
		require.Empty(t, r.Header.Get("Content-Encoding"))
		w.WriteHeader(http.StatusCreated)
	}))
	t.Cleanup(server.Close)
	upstream := NewHTTPUpstream(&config.Config{Gateway: config.GatewayConfig{UpstreamRequestCompression: []config.UpstreamRequestCompressionRule{{Origin: server.URL, Encoding: "zstd"}}}})
	for n, status := range []int{415, 201} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+"/v1/responses", strings.NewReader(payload))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		resp, err := upstream.Do(req, "", 17, 1)
		require.NoError(t, err)
		require.Equal(t, status, resp.StatusCode)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		if n == 0 {
			require.JSONEq(t, `{"error":"unsupported request encoding"}`, string(body))
		}
		require.EqualValues(t, n+1, calls.Load(), "one send per independently admitted request")
	}
}

func TestCompressionCodingAndSendEvidenceGuards(t *testing.T) {
	req, err := http.NewRequestWithContext(service.WithOpenAICodexHTTPRequest(t.Context()), http.MethodPost, "https://chatgpt.com/backend-api/codex/responses", strings.NewReader(strings.Repeat("a", 3000)))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	transport := upstreamRequestCompressionTransport{}
	require.Equal(t, "zstd", transport.coding(req, "https://chatgpt.com"))
	transport.rules = []config.UpstreamRequestCompressionRule{{Origin: "https://chatgpt.com", Encoding: "off"}}
	require.Equal(t, "off", transport.coding(req, "https://chatgpt.com"))
	require.True(t, canCompressUpstreamRequest(req))
	req.Header.Set("Content-Digest", "sha-256=:fixture:")
	require.False(t, canCompressUpstreamRequest(req))
	req.Header.Del("Content-Digest")
	req = req.WithContext(service.WithHTTPUpstreamProfile(req.Context(), service.HTTPUpstreamProfileOpenAIHarvest))
	require.False(t, canCompressUpstreamRequest(req))
	require.False(t, acceptsPlainInstead([]string{"zstd;q=0, zstd;q=1"}, "zstd"))
	require.True(t, acceptsPlainInstead([]string{"identity, zstd;q=0"}, "zstd"))
}

func TestHTTPUpstreamCompressionThroughTLSEntry(t *testing.T) {
	payload := `{"input":"` + strings.Repeat("repeat ", 1024) + `"}`
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NotNil(t, r.TLS)
		raw, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		if calls.Add(1) == 1 {
			require.Equal(t, "zstd", r.Header.Get("Content-Encoding"))
			zr, err := zstd.NewReader(bytes.NewReader(raw))
			require.NoError(t, err)
			decoded, err := io.ReadAll(zr)
			require.NoError(t, err)
			zr.Close()
			require.Equal(t, payload, string(decoded))
			w.Header().Set("Accept-Encoding", "identity")
			w.WriteHeader(415)
			return
		}
		require.Empty(t, r.Header.Get("Content-Encoding"))
		require.Equal(t, payload, string(raw))
		w.WriteHeader(201)
	}))
	t.Cleanup(server.Close)
	upstream, send := lifecycleClient(t, server, true)
	upstream.cfg = &config.Config{Gateway: config.GatewayConfig{UpstreamRequestCompression: []config.UpstreamRequestCompressionRule{{Origin: server.URL, Encoding: "zstd"}}}}
	entry, err := upstream.getClientEntryWithTLS("", 1, 1, &tlsfingerprint.Profile{Name: "body-lifecycle-test"}, service.HTTPUpstreamProfileDefault, false, true)
	require.NoError(t, err)
	trusted := server.Client().Transport.(*http.Transport).Clone()
	entry.client = &http.Client{Transport: trusted}
	t.Cleanup(trusted.CloseIdleConnections)
	for n, status := range []int{415, 201} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+"/v1/responses", strings.NewReader(payload))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		resp, err := send(req)
		require.NoError(t, err)
		require.Equal(t, status, resp.StatusCode)
		require.NoError(t, resp.Body.Close())
		require.EqualValues(t, n+1, calls.Load())
	}
	requireNoUpstreamInFlight(t, upstream)
}
