package repository

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestUpstreamGzipHostAllowlist(t *testing.T) {
	for _, tt := range []struct {
		host     string
		patterns []string
		want     bool
	}{
		{"api.example.com", []string{"*.example.com"}, true},
		{"example.com", []string{"*.example.com"}, false},
		{"badexample.com", []string{"*.example.com"}, false},
		{"example.com.attacker.test", []string{"*.example.com"}, false},
		{"API.EXAMPLE.COM", []string{" api.example.com "}, true},
		{"api.example.com", nil, false},
		{"", []string{""}, false},
	} {
		require.Equal(t, tt.want, upstreamGzipHostAllowed(tt.host, tt.patterns), tt.host)
	}
}

func TestCodexAccountZstdPrecedesGzipHostAllowlist(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		ctx := service.WithOpenAICodexHTTPRequest(t.Context())
		ctx = service.WithCodexAccountRequestCompression(ctx, &service.Account{Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Extra: map[string]any{"codex_request_compression": enabled}})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://chatgpt.com/backend-api/codex/responses", nil)
		require.NoError(t, err)
		transport := &upstreamRequestCompressionTransport{gzipHosts: []string{"chatgpt.com"}, codexMode: "off"}
		want := "gzip"
		if enabled {
			want = "zstd"
		}
		require.Equal(t, want, transport.coding(req, "https://chatgpt.com"))
	}
}

func TestHTTPUpstreamGzipHostConfigOnWire(t *testing.T) {
	payload := []byte(`{"input":"` + strings.Repeat("request body ", 4096) + `"}`)
	for _, enabled := range []bool{false, true} {
		t.Run(map[bool]string{false: "disabled", true: "enabled"}[enabled], func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var reader io.Reader = r.Body
				if enabled {
					require.Equal(t, "gzip", r.Header.Get("Content-Encoding"))
					zr, err := gzip.NewReader(r.Body)
					require.NoError(t, err)
					defer zr.Close()
					reader = zr
				} else {
					require.Empty(t, r.Header.Get("Content-Encoding"))
				}
				got, err := io.ReadAll(reader)
				require.NoError(t, err)
				require.Equal(t, payload, got)
				w.WriteHeader(http.StatusCreated)
			}))
			defer server.Close()
			cfg := &config.Config{Gateway: config.GatewayConfig{OpenAICodexRequestCompression: "off"}}
			if enabled {
				endpoint, err := url.Parse(server.URL)
				require.NoError(t, err)
				cfg.Gateway.UpstreamGzipRequestHosts = []string{endpoint.Hostname()}
			}
			upstream := NewHTTPUpstream(cfg)
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+"/v1/responses", bytes.NewReader(payload))
			require.NoError(t, err)
			req.Header.Set("Content-Type", "application/json")
			resp, err := upstream.Do(req, "", 17, 1)
			require.NoError(t, err)
			require.NoError(t, resp.Body.Close())
			require.Equal(t, http.StatusCreated, resp.StatusCode)
			require.Empty(t, req.Header.Get("Content-Encoding"))
		})
	}
}
