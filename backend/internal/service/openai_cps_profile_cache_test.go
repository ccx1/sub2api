package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestOpenAICPSProfileCacheMaintainsCombinationAndLag(t *testing.T) {
	r := NewOpenAICPSProfileResolver(cpsProfileNoNetwork())
	r.now = func() time.Time { return time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC) }
	cache := openAICPSReleaseCache{SchemaVersion: 1, Releases: map[string]OpenAICPSRelease{"cli/linux/x86_64": {CodexVersion: "0.156.0", VerifiedAt: r.now()}}}
	body, err := json.Marshal(cache)
	require.NoError(t, err)
	require.NoError(t, r.RestoreCache(body))
	s := cpsProfileSelection("cli", "linux", "latest")
	p, err := r.ResolveSelection(context.Background(), s)
	require.NoError(t, err)
	require.Equal(t, "0.156.0", p.CodexVersion)
	lag := uint32(1)
	s.VersionLag = &lag
	p, err = r.ResolveSelection(context.Background(), s)
	require.NoError(t, err)
	require.Equal(t, "0.155.0", p.CodexVersion)
	p, err = r.ResolveSelection(context.Background(), cpsProfileSelection("cli", "windows", "latest"))
	require.NoError(t, err)
	require.Equal(t, "0.155.0", p.CodexVersion)
	exported, err := r.ExportCache()
	require.NoError(t, err)
	require.Contains(t, string(exported), "0.156.0")
}

func TestOpenAICPSProfileCacheRejectsMixedOrExpiredMetadata(t *testing.T) {
	r := NewOpenAICPSProfileResolver(cpsProfileNoNetwork())
	r.now = func() time.Time { return time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC) }
	for _, body := range []string{strings.Repeat("x", 64*1024+1), `{"schemaVersion":2,"releases":{}}`, `{"schemaVersion":1,"releases":{"cli/linux/x86_64":{"CodexVersion":"0.156.0","DesktopVersion":"26.901.51231","VerifiedAt":"2026-10-01T00:00:00Z"}}}`} {
		require.Error(t, r.RestoreCache([]byte(body)))
	}
	cache := openAICPSReleaseCache{SchemaVersion: 1, Releases: map[string]OpenAICPSRelease{"cli/linux/x86_64": {CodexVersion: "0.156.0", VerifiedAt: r.now().Add(-31 * 24 * time.Hour)}}}
	body, err := json.Marshal(cache)
	require.NoError(t, err)
	require.NoError(t, r.RestoreCache(body))
	r.mu.Lock()
	require.Equal(t, "0.155.0", r.observations["cli/linux/x86_64"].history[0].CodexVersion)
	r.mu.Unlock()
}

func TestOpenAICPSProfileCacheRejectsUnorderableDesktopBuilds(t *testing.T) {
	r := NewOpenAICPSProfileResolver(cpsProfileNoNetwork())
	cpsProfileFixedClock(r)
	for _, build := range []string{"0", "18446744073709551616", "99999999999999999999999999999999"} {
		cache := openAICPSReleaseCache{SchemaVersion: 2, Observations: map[string]openAICPSCachedObservation{
			"desktop/linux/x86_64": {History: []OpenAICPSRelease{{CodexVersion: "0.157.0", DesktopVersion: "26.1001.1", DesktopBuild: build, VerifiedAt: r.now()}}, CheckedAt: r.now()},
		}}
		body, err := json.Marshal(cache)
		require.NoError(t, err)
		require.Error(t, r.RestoreCache(body), build)
	}
}
