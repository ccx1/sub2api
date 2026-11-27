//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/stretchr/testify/require"
)

type cachedHTTPFixtureClient struct {
	client *http.Client
	origin string
}

func (s *cachedHTTPFixtureClient) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	if req.URL.Scheme+"://"+req.URL.Host != s.origin {
		return nil, errors.New("unmodeled upstream destination")
	}
	return s.client.Do(req)
}

func (s *cachedHTTPFixtureClient) DoWithTLS(req *http.Request, proxy string, id int64, concurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return s.Do(req, proxy, id, concurrency)
}

func TestGeminiCachedContentRealHTTPLifecycleAndFailure(t *testing.T) {
	var calls []string
	rejectPatch := false
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "fixture-key", r.Header.Get("x-goog-api-key"))
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch r.Method {
		case http.MethodPost:
			var payload map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
			require.Equal(t, "models/gemini-3.8-flash", payload["model"])
			require.Equal(t, "3600s", payload["ttl"])
			require.True(t, strings.HasPrefix(payload["displayName"].(string), "s2a-"))
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "cachedContents/fixture", "model": "models/gemini-3.8-flash", "usageMetadata": map[string]int{"totalTokenCount": 3000}, "expireTime": time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)})
		case http.MethodPatch:
			require.Equal(t, "ttl", r.URL.Query().Get("updateMask"))
			if rejectPatch {
				w.WriteHeader(503)
				_, _ = w.Write([]byte(`{"error":{"code":503,"message":"unavailable"}}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"expireTime": time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339Nano)})
		case http.MethodDelete:
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotImplemented)
		}
	}))
	defer upstream.Close()
	cfg := &config.Config{}
	cfg.Security.URLAllowlist.AllowInsecureHTTP = true
	client := &cachedHTTPFixtureClient{client: upstream.Client(), origin: upstream.URL}
	svc := NewGeminiCachedContentService(nil, &GeminiMessagesCompatService{cfg: cfg, httpUpstream: client}, cfg)
	account := &Account{ID: 3, Platform: PlatformGemini, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "fixture-key", "base_url": upstream.URL, GeminiExplicitCacheUpstreamCredentialKey: true}}
	req, err := ParseGeminiCachedContentCreateRequest([]byte(`{"model":"gemini-3.8-flash","contents":[{"role":"user","parts":[{"text":"fixture"}]}]}`), time.Now(), 24*time.Hour)
	require.NoError(t, err)
	created, err := svc.CreateUpstream(t.Context(), account, req, "gemini-3.8-flash", "publicfixture", time.Hour)
	require.NoError(t, err)
	require.EqualValues(t, 3000, created.TotalTokenCount)
	record := &GeminiCachedContent{UpstreamName: created.Name}
	_, err = svc.PatchUpstream(t.Context(), account, record, 2*time.Hour)
	require.NoError(t, err)
	rejectPatch = true
	_, err = svc.PatchUpstream(t.Context(), account, record, 2*time.Hour)
	var upErr *GeminiCachedContentUpstreamError
	require.ErrorAs(t, err, &upErr)
	require.Equal(t, 503, upErr.StatusCode)
	require.NoError(t, svc.DeleteUpstream(context.Background(), account, record))
	require.Equal(t, []string{"POST /v1beta/cachedContents", "PATCH /v1beta/cachedContents/fixture", "PATCH /v1beta/cachedContents/fixture", "DELETE /v1beta/cachedContents/fixture"}, calls)
}
