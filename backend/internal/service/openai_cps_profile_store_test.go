package service

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type cpsProfileMemoryCache struct {
	mu       sync.Mutex
	body     []byte
	reads    int
	conflict bool
	failure  error
}

func (c *cpsProfileMemoryCache) GetOpenAICPSProfileCache(context.Context) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reads++
	return append([]byte(nil), c.body...), c.failure
}

func (c *cpsProfileMemoryCache) CompareAndSwapOpenAICPSProfileCache(_ context.Context, previous, next []byte, _ time.Duration) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conflict {
		c.conflict = false
		return false, nil
	}
	if !bytes.Equal(c.body, previous) {
		return false, nil
	}
	c.body = append([]byte(nil), next...)
	return true, nil
}

func cpsProfileCLIReleaseClient(version *string) *http.Client {
	return &http.Client{Transport: cpsProfileTransport(func(*http.Request) (*http.Response, error) {
		deps := map[string]string{}
		for _, target := range []string{"darwin-arm64", "darwin-x64", "linux-arm64", "linux-x64", "win32-arm64", "win32-x64"} {
			deps["@openai/codex-"+target] = "npm:@openai/codex@" + *version + "-" + target
		}
		body, _ := json.Marshal(map[string]any{"name": "@openai/codex", "version": *version, "optionalDependencies": deps})
		return &http.Response{StatusCode: 200, ContentLength: int64(len(body)), Body: io.NopCloser(strings.NewReader(string(body)))}, nil
	})}
}

func cpsProfileFixedClock(r *OpenAICPSProfileResolver) {
	r.now = func() time.Time { return time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC) }
}

func TestOpenAICPSProfilePersistentRestartPreservesLagHistory(t *testing.T) {
	cache := &cpsProfileMemoryCache{conflict: true}
	version := "0.156.0"
	r := NewOpenAICPSProfileResolverWithCache(cpsProfileCLIReleaseClient(&version), cache)
	cpsProfileFixedClock(r)
	s := cpsProfileSelection("cli", "linux", "latest")
	for _, next := range []string{"0.156.0", "0.157.0", "0.158.0"} {
		version = next
		require.NoError(t, r.Refresh(context.Background(), s))
	}
	restarted := NewOpenAICPSProfileResolverWithCache(cpsProfileNoNetwork(), cache)
	cpsProfileFixedClock(restarted)
	p, err := restarted.ResolveSelection(context.Background(), s)
	require.NoError(t, err)
	require.Equal(t, "0.158.0", p.CodexVersion)
	lag := uint32(2)
	s.VersionLag = &lag
	p, err = restarted.ResolveSelection(context.Background(), s)
	require.NoError(t, err)
	require.Equal(t, "0.156.0", p.CodexVersion)
	require.Equal(t, r.Status(s).CheckedAt, restarted.Status(s).CheckedAt)
	require.NotEmpty(t, cache.body)
}

func TestOpenAICPSProfilePersistentLateWriterCannotRollback(t *testing.T) {
	cache := &cpsProfileMemoryCache{}
	olderVersion, newerVersion := "0.156.0", "0.157.0"
	older := NewOpenAICPSProfileResolverWithCache(cpsProfileCLIReleaseClient(&olderVersion), cache)
	newer := NewOpenAICPSProfileResolverWithCache(cpsProfileCLIReleaseClient(&newerVersion), cache)
	cpsProfileFixedClock(older)
	cpsProfileFixedClock(newer)
	s := cpsProfileSelection("cli", "linux", "latest")
	require.NoError(t, older.Refresh(context.Background(), s))
	require.NoError(t, newer.Refresh(context.Background(), s))
	require.NoError(t, older.Refresh(context.Background(), s))
	restarted := NewOpenAICPSProfileResolverWithCache(cpsProfileNoNetwork(), cache)
	cpsProfileFixedClock(restarted)
	p, err := restarted.ResolveSelection(context.Background(), s)
	require.NoError(t, err)
	require.Equal(t, "0.157.0", p.CodexVersion)
	lag := uint32(1)
	s.VersionLag = &lag
	p, err = restarted.ResolveSelection(context.Background(), s)
	require.NoError(t, err)
	require.Equal(t, "0.156.0", p.CodexVersion)
}

func TestOpenAICPSProfilePersistentErrorsKeepVerifiedTuple(t *testing.T) {
	cache := &cpsProfileMemoryCache{failure: context.DeadlineExceeded}
	version := "0.156.0"
	r := NewOpenAICPSProfileResolverWithCache(cpsProfileCLIReleaseClient(&version), cache)
	cpsProfileFixedClock(r)
	s := cpsProfileSelection("cli", "linux", "latest")
	require.Error(t, r.Refresh(context.Background(), s))
	p, err := r.ResolveSelection(context.Background(), s)
	require.NoError(t, err)
	require.Equal(t, "0.156.0", p.CodexVersion)
	require.Contains(t, r.Status(s).CacheError, "deadline exceeded")
}

func TestOpenAICPSProfileCacheHistoryBoundsAndConflict(t *testing.T) {
	r := NewOpenAICPSProfileResolver(cpsProfileNoNetwork())
	cpsProfileFixedClock(r)
	for _, body := range []string{
		`{"schemaVersion":2,"observations":{"cli/linux/x86_64":{"history":[]}}}`,
		`{"schemaVersion":2,"observations":{"cli/linux/x86_64":{"history":[{"CodexVersion":"0.156.0","VerifiedAt":"2026-10-01T00:00:00Z"},{"CodexVersion":"0.157.0","VerifiedAt":"2026-10-01T00:00:00Z"}]}}}`,
		`{"schemaVersion":1,"releases":{}} {}`,
	} {
		require.Error(t, r.RestoreCache([]byte(body)))
	}
	history := []OpenAICPSRelease{{CodexVersion: "0.156.0", DesktopVersion: "26.1.1", DesktopBuild: "9771", VerifiedAt: r.now()}}
	cache := openAICPSReleaseCache{SchemaVersion: 2, Observations: map[string]openAICPSCachedObservation{"desktop/linux/x86_64": {History: history}}}
	body, err := json.Marshal(cache)
	require.NoError(t, err)
	require.NoError(t, r.RestoreCache(body))
	r.mu.Lock()
	require.Equal(t, "0.155.0-alpha.9", r.observations["desktop/linux/x86_64"].history[0].CodexVersion)
	r.mu.Unlock()
}

func TestOpenAICPSProfilePersistentSameBuildConflictKeepsStoredIdentity(t *testing.T) {
	cache := &cpsProfileMemoryCache{}
	first := NewOpenAICPSProfileResolverWithCache(cpsProfileNoNetwork(), cache)
	cpsProfileFixedClock(first)
	first.mu.Lock()
	first.observation("desktop/linux/x86_64").history = []OpenAICPSRelease{{CodexVersion: "0.157.0-alpha.2", DesktopVersion: "26.1001.12345", DesktopBuild: "9800", VerifiedAt: first.now()}}
	first.mu.Unlock()
	require.NoError(t, first.persistProfileCache(context.Background()))
	late := NewOpenAICPSProfileResolverWithCache(cpsProfileNoNetwork(), cache)
	cpsProfileFixedClock(late)
	late.mu.Lock()
	late.observation("desktop/linux/x86_64").history = []OpenAICPSRelease{{CodexVersion: "0.158.0-alpha.2", DesktopVersion: "26.1001.12345", DesktopBuild: "9800", VerifiedAt: late.now()}}
	late.mu.Unlock()
	require.ErrorContains(t, late.persistProfileCache(context.Background()), "same-build")
	late.mu.Lock()
	require.Equal(t, "0.157.0-alpha.2", late.observations["desktop/linux/x86_64"].history[0].CodexVersion)
	late.mu.Unlock()
}

func TestOpenAICPSProfilePersistentRestoreRetriesTransientFailure(t *testing.T) {
	cache := &cpsProfileMemoryCache{failure: context.DeadlineExceeded}
	r := NewOpenAICPSProfileResolverWithCache(cpsProfileNoNetwork(), cache)
	now := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	r.now = func() time.Time { return now }
	r.restoreProfileCache(context.Background())
	require.False(t, r.restored)
	cache.failure = nil
	now = now.Add(2 * time.Minute)
	r.restoreProfileCache(context.Background())
	require.True(t, r.restored)
	require.Empty(t, r.Status(cpsProfileSelection("cli", "linux", "latest")).CacheError)
	require.Equal(t, 2, cache.reads)
}
