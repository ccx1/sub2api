package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type cpsProfileTransport func(*http.Request) (*http.Response, error)

func (f cpsProfileTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func cpsProfileNoNetwork() *http.Client {
	return &http.Client{Transport: cpsProfileTransport(func(*http.Request) (*http.Response, error) { return nil, context.Canceled })}
}
func cpsProfileSelection(client, platform, mode string) OpenAICPSProfileSelection {
	return OpenAICPSProfileSelection{Client: client, Platform: platform, VersionMode: mode}
}

func TestOpenAICPSProfileSourceBaselines(t *testing.T) {
	r := NewOpenAICPSProfileResolver(cpsProfileNoNetwork())
	p, err := r.ResolveSelection(context.Background(), defaultOpenAICPSProfileSelection())
	require.NoError(t, err)
	require.Equal(t, "Codex Desktop/0.153.4 (Mac OS 15.7.1; arm64) unknown (Codex Desktop; 26.901.51231)", p.UserAgent())
	require.Equal(t, "8109", p.DesktopBuild)
	for _, platform := range []string{"linux", "windows", "macos"} {
		p, err = r.ResolveSelection(context.Background(), cpsProfileSelection("cli", platform, "latest"))
		require.NoError(t, err)
		require.Equal(t, "0.155.0", p.CodexVersion)
		require.Empty(t, p.DesktopVersion)
	}
	p, err = r.ResolveSelection(context.Background(), cpsProfileSelection("desktop", "windows", "latest"))
	require.NoError(t, err)
	require.Equal(t, "0.154.0-alpha.6.2", p.CodexVersion)
	require.Equal(t, "26.908.70816", p.DesktopVersion)
	p, err = r.ResolveSelection(context.Background(), cpsProfileSelection("desktop", "linux", "latest"))
	require.NoError(t, err)
	require.Equal(t, "0.155.0-alpha.9", p.CodexVersion)
	require.Equal(t, "26.915.31029", p.DesktopVersion)
}

func TestOpenAICPSProfileParsingRejectsInvalidAndCustomConflicts(t *testing.T) {
	_, err := ParseOpenAICPSProfile(map[string]any{"client": "cli", "platform": "linux", "versionMode": "latest", "codexVersion": "0.155.0"})
	require.Error(t, err)
	_, err = ParseOpenAICPSProfile(map[string]any{"client": "desktop", "platform": "linux", "versionMode": "fixed", "codexVersion": "0.155.0"})
	require.Error(t, err)
	_, err = ParseOpenAICPSProfile(map[string]any{"client": "cli", "platform": "linux", "versionMode": "latest", "versionLag": 0})
	require.Error(t, err)
	_, err = ParseOpenAICPSProfile(map[string]any{"mode": "custom", "userAgent": "unknown/1.0"})
	require.Error(t, err)
	_, err = ParseOpenAICPSProfile(map[string]any{"mode": "custom", "userAgent": "codex-tui/0.155.0", "codexVersion": "0.154.0"})
	require.Error(t, err)
	_, err = ParseOpenAICPSProfile(map[string]any{"mode": "custom", "userAgent": "bad\r\nvalue", "originator": "test", "codexVersion": "0.155.0"})
	require.Error(t, err)
	_, err = ParseOpenAICPSProfile(map[string]any{"client": "cli", "platform": "linux", "versionMode": "latest", "unknown": true})
	require.Error(t, err)
	s, err := ParseOpenAICPSProfile(map[string]any{"mode": "custom", "userAgent": "codex-tui/0.155.0 (Linux 6.8.0; x86_64) terminal"})
	require.NoError(t, err)
	p, err := s.customWire()
	require.NoError(t, err)
	require.Equal(t, "codex-tui", p.Originator)
	require.Equal(t, s.UserAgent, p.UserAgent())
	require.Equal(t, "cli", p.Client)
	require.Equal(t, "Linux", p.OSType)
	require.Equal(t, "6.8.0", p.OSVersion)
	require.Equal(t, "x86_64", p.Arch)
	s, err = ParseOpenAICPSProfile(map[string]any{"mode": "custom", "userAgent": "My Client/1.0", "originator": "My Client", "codexVersion": "0.155.0"})
	require.NoError(t, err)
	p, err = s.customWire()
	require.NoError(t, err)
	require.Equal(t, "0.155.0", p.CodexVersion)
}

func TestOpenAICPSProfileCLITupleHistoryAndTTL(t *testing.T) {
	var calls atomic.Int64
	version := "0.156.0"
	r := NewOpenAICPSProfileResolver(&http.Client{Transport: cpsProfileTransport(func(request *http.Request) (*http.Response, error) {
		calls.Add(1)
		require.Equal(t, openAICPSCLIReleaseURL, request.URL.String())
		deps := map[string]string{}
		for _, target := range []string{"darwin-arm64", "darwin-x64", "linux-arm64", "linux-x64", "win32-arm64", "win32-x64"} {
			deps["@openai/codex-"+target] = "npm:@openai/codex@" + version + "-" + target
		}
		body, _ := json.Marshal(map[string]any{"name": "@openai/codex", "version": version, "optionalDependencies": deps})
		return &http.Response{StatusCode: 200, ContentLength: int64(len(body)), Body: io.NopCloser(strings.NewReader(string(body)))}, nil
	})})
	s := cpsProfileSelection("cli", "linux", "latest")
	require.NoError(t, r.Refresh(context.Background(), s))
	p, err := r.ResolveSelection(context.Background(), s)
	require.NoError(t, err)
	require.Equal(t, "0.156.0", p.CodexVersion)
	lag := uint32(10)
	s.VersionLag = &lag
	p, err = r.ResolveSelection(context.Background(), s)
	require.NoError(t, err)
	require.Equal(t, "0.155.0", p.CodexVersion)
	require.Equal(t, int64(1), calls.Load())
	version = "0.154.0"
	require.Error(t, r.Refresh(context.Background(), s))
	p, err = r.ResolveSelection(context.Background(), s)
	require.NoError(t, err)
	require.Equal(t, "0.155.0", p.CodexVersion)
	r.mu.Lock()
	require.Len(t, r.observations["cli/linux/x86_64"].history, 2)
	r.mu.Unlock()
	s.CLIEntry = "exec"
	s.Originator = "custom"
	p, err = r.ResolveSelection(context.Background(), s)
	require.NoError(t, err)
	require.Contains(t, p.UserAgent(), "custom/0.155.0")
	require.Contains(t, p.UserAgent(), "(codex_exec; 0.155.0)")
}

func TestOpenAICPSProfileRejectsPartialNPMAndLimits(t *testing.T) {
	for _, body := range []string{`{"name":"@openai/codex","version":"0.156.0","optionalDependencies":{}}`, strings.Repeat("x", 256*1024+1)} {
		r := NewOpenAICPSProfileResolver(&http.Client{Transport: cpsProfileTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, ContentLength: -1, Body: io.NopCloser(strings.NewReader(body))}, nil
		})})
		require.Error(t, r.Refresh(context.Background(), cpsProfileSelection("cli", "linux", "latest")))
		r.mu.Lock()
		require.Equal(t, "0.155.0", r.observations["cli/linux/x86_64"].history[0].CodexVersion)
		r.mu.Unlock()
	}
	r := NewOpenAICPSProfileResolver(cpsProfileNoNetwork())
	s := cpsProfileSelection("desktop", "macos", "latest")
	s.Arch = "x86_64"
	_, err := r.ResolveSelection(context.Background(), s)
	require.Error(t, err)
	s = cpsProfileSelection("desktop", "linux", "latest")
	require.Error(t, r.Refresh(context.Background(), s))
	p, err := r.ResolveSelection(context.Background(), s)
	require.NoError(t, err)
	require.Equal(t, "0.155.0-alpha.9", p.CodexVersion)
	require.Equal(t, 24*time.Hour, openAICPSProfileTTL)
}
