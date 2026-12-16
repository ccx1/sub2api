package repository

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGitHubCodexContract(t *testing.T) {
	const version = "0.177.4"
	const path = "codex-api/src/common.rs"
	calls := 0
	status := 200
	contents := "public source"
	client := &githubReleaseClient{updateGitHubToken: t.Name(), httpClient: &http.Client{Transport: githubReleaseRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		require.Equal(t, "https://raw.githubusercontent.com/openai/codex/rust-v0.177.4/codex-rs/codex-api/src/common.rs", r.URL.String())
		require.Equal(t, http.MethodGet, r.Method)
		require.Empty(t, r.Header.Get("Authorization"))
		require.Empty(t, r.Header.Get("Cookie"))
		return &http.Response{StatusCode: status, Header: http.Header{"Location": []string{"https://example.invalid"}}, Body: io.NopCloser(strings.NewReader(contents))}, nil
	})}}
	ctx := context.Background()
	for _, v := range []string{"", "0.177.4-rc.1", "0.177.4/other", "rust-v0.177.4"} {
		_, err := client.FetchCodexContract(ctx, v, path)
		require.Error(t, err)
	}
	_, err := client.FetchCodexContract(ctx, version, "unlisted")
	require.Error(t, err)
	require.Zero(t, calls)
	data, err := client.FetchCodexContract(ctx, version, path)
	require.NoError(t, err)
	require.Equal(t, contents, string(data))
	for _, code := range []int{http.StatusFound, http.StatusNotFound} {
		status = code
		_, err = client.FetchCodexContract(ctx, version, path)
		require.Error(t, err)
	}
	status = 200
	contents = strings.Repeat("a", 4<<20+1)
	_, err = client.FetchCodexContract(ctx, version, path)
	require.Error(t, err)
	require.Equal(t, 4, calls)
}
