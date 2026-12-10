package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type oauthAddressTestRepo struct {
	SettingRepository
	mu       sync.Mutex
	values   map[string]string
	readErr  error
	writeErr error
	writes   int
}

func (r *oauthAddressTestRepo) GetValue(_ context.Context, key string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.readErr != nil {
		return "", r.readErr
	}
	if value, ok := r.values[key]; ok {
		return value, nil
	}
	return "", ErrSettingNotFound
}

func (r *oauthAddressTestRepo) SetMultiple(_ context.Context, values map[string]string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.writeErr != nil {
		return r.writeErr
	}
	if r.values == nil {
		r.values = map[string]string{}
	}
	for key, value := range values {
		r.values[key] = value
	}
	r.writes++
	return nil
}

func (r *oauthAddressTestRepo) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.readErr != nil {
		return nil, r.readErr
	}
	values := make(map[string]string)
	for _, key := range keys {
		if value, ok := r.values[key]; ok {
			values[key] = value
		}
	}
	return values, nil
}

func TestOAuthAddressPolicyRoundTripHistoryAndReset(t *testing.T) {
	ctx := context.Background()
	repo := &oauthAddressTestRepo{}
	svc := NewSettingService(repo, nil)
	initial, err := svc.GetOAuthAddressPolicy(ctx)
	require.NoError(t, err)
	require.Len(t, initial.Endpoints, 10)
	require.Zero(t, repo.writes)
	for _, endpoint := range initial.Endpoints {
		require.Equal(t, endpoint.DefaultURL, endpoint.CurrentURL)
		require.False(t, endpoint.Configured)
		require.NotNil(t, endpoint.History)
	}
	a := "https://relay-a.example/custom/responses?mode=oauth"
	b := "https://relay-b.example/full/inference"
	first, err := svc.UpdateOAuthAddress(ctx, "openai.responses", "  "+a+"  ")
	require.NoError(t, err)
	require.Equal(t, a, first.CurrentURL)
	require.Equal(t, a, first.History[0].URL)
	require.Equal(t, chatgptCodexURL, first.History[1].URL)
	_, err = svc.UpdateOAuthAddress(ctx, "openai.responses", b)
	require.NoError(t, err)
	_, err = svc.UpdateOAuthAddress(ctx, "openai.responses", a)
	require.NoError(t, err)
	_, err = svc.UpdateOAuthAddress(ctx, "openai.responses", a)
	require.NoError(t, err)
	require.Equal(t, 3, repo.writes)
	loaded, err := NewSettingService(repo, nil).GetOAuthAddressPolicy(ctx)
	require.NoError(t, err)
	openai := loaded.Endpoints[2]
	require.Equal(t, a, openai.CurrentURL)
	require.True(t, openai.Configured)
	require.Len(t, openai.History, 3)
	_, err = time.Parse(time.RFC3339Nano, openai.History[0].UsedAt)
	require.NoError(t, err)
	reset, err := svc.UpdateOAuthAddress(ctx, "openai.responses", "")
	require.NoError(t, err)
	require.False(t, reset.Configured)
	require.Equal(t, chatgptCodexURL, reset.CurrentURL)
	require.Len(t, reset.History, 3)
	resolved, err := svc.ResolveOAuthAddress(ctx, "openai.responses", "account-specific-fallback")
	require.NoError(t, err)
	require.Equal(t, "account-specific-fallback", resolved)
	require.Len(t, repo.values, 1)
	require.Equal(t, initial.Endpoints[0], loaded.Endpoints[0])
}

func TestOAuthAddressPolicyFailuresDoNotReplaceCurrent(t *testing.T) {
	ctx := context.Background()
	repo := &oauthAddressTestRepo{}
	svc := NewSettingService(repo, nil)
	a := "https://relay.example/responses"
	_, err := svc.UpdateOAuthAddress(ctx, "openai.responses", a)
	require.NoError(t, err)
	before := repo.values[SettingKeyOAuthAddressPrefix+"openai.responses"]
	repo.writeErr = errors.New("fixture write failed")
	_, err = svc.UpdateOAuthAddress(ctx, "openai.responses", "https://other.example/responses")
	require.Error(t, err)
	require.Equal(t, before, repo.values[SettingKeyOAuthAddressPrefix+"openai.responses"])
	resolved, err := svc.ResolveOAuthAddress(ctx, "openai.responses", chatgptCodexURL)
	require.NoError(t, err)
	require.Equal(t, a, resolved)
	repo.readErr = errors.New("fixture unavailable")
	_, err = svc.GetOAuthAddressPolicy(ctx)
	require.Error(t, err)
	svc.oauthAddressCache = nil
	resolved, err = svc.ResolveOAuthAddress(ctx, "openai.responses", chatgptCodexURL)
	require.Error(t, err)
	require.Empty(t, resolved)
}

func TestOAuthAddressPolicyValidationAndStoredCorruption(t *testing.T) {
	ctx := context.Background()
	repo := &oauthAddressTestRepo{}
	svc := NewSettingService(repo, nil)
	for _, address := range []string{
		"https://relay.example", "https://relay.example/", "//relay.example/responses",
		"http://relay.example/responses", "file:///tmp/responses", "https://u:p@relay.example/responses",
		"https://relay.example/responses#fragment", "https://relay.example/has space",
		"https://relay.example:0/responses", "https://relay.example/{unknown}", strings.Repeat("x", 4097),
	} {
		_, err := svc.UpdateOAuthAddress(ctx, "openai.responses", address)
		require.Error(t, err, address)
	}
	for _, address := range []string{
		"https://relay.example/generate", "https://{model}.example/generate", "https://relay.example/generate?model={model}",
		"https://relay.example/{model}/{model}", "https://relay.example/{model}/{action}",
	} {
		_, err := svc.UpdateOAuthAddress(ctx, "gemini.ai_studio.generate", address)
		require.Error(t, err, address)
	}
	_, err := svc.UpdateOAuthAddress(ctx, "unknown", "https://relay.example/responses")
	require.Error(t, err)
	require.Zero(t, repo.writes)
	_, err = svc.UpdateOAuthAddress(ctx, "gemini.ai_studio.generate", "https://relay.example/v1/models/{model}:generateContent?custom=1")
	require.NoError(t, err)
	for _, raw := range []string{"null", "{broken", `{"url":"file:///tmp/request"}`} {
		repo.values[SettingKeyOAuthAddressPrefix+"openai.responses"] = raw
		_, err = svc.GetOAuthAddressPolicy(ctx)
		require.Error(t, err)
		resolved, err := NewSettingService(repo, nil).ResolveOAuthAddress(ctx, "openai.responses", chatgptCodexURL)
		require.Error(t, err)
		require.Empty(t, resolved)
	}
}

func TestOAuthAddressPolicySecurityAndCacheRefresh(t *testing.T) {
	ctx := context.Background()
	cfg := &config.Config{}
	cfg.Security.URLAllowlist.Enabled = true
	cfg.Security.URLAllowlist.UpstreamHosts = []string{"relay.example"}
	repo := &oauthAddressTestRepo{}
	svc := NewSettingService(repo, cfg)
	for _, address := range []string{"https://unlisted.example/responses", "https://127.0.0.1/responses"} {
		_, err := svc.UpdateOAuthAddress(ctx, "openai.responses", address)
		require.Error(t, err)
	}
	a := "https://relay.example/responses?complete=1"
	_, err := svc.UpdateOAuthAddress(ctx, "openai.responses", a)
	require.NoError(t, err)
	resolved, err := svc.ResolveOAuthAddress(ctx, "openai.responses", chatgptCodexURL)
	require.NoError(t, err)
	require.Equal(t, a, resolved)
	b := "https://relay.example/changed"
	_, err = NewSettingService(repo, cfg).UpdateOAuthAddress(ctx, "openai.responses", b)
	require.NoError(t, err)
	_, err = svc.UpdateOAuthAddress(ctx, "openai.responses", b)
	require.NoError(t, err)
	resolved, err = svc.ResolveOAuthAddress(ctx, "openai.responses", chatgptCodexURL)
	require.NoError(t, err)
	require.Equal(t, b, resolved)
	b = "https://relay.example/changed-again"
	raw, err := json.Marshal(storedOAuthAddress{URL: b})
	require.NoError(t, err)
	repo.values[SettingKeyOAuthAddressPrefix+"openai.responses"] = string(raw)
	entry := svc.oauthAddressCache["openai.responses"]
	entry.expiresAt = time.Now().Add(-time.Second)
	svc.oauthAddressCache["openai.responses"] = entry
	resolved, err = svc.ResolveOAuthAddress(ctx, "openai.responses", chatgptCodexURL)
	require.NoError(t, err)
	require.Equal(t, b, resolved)
	var absent *SettingService
	resolved, err = absent.ResolveOAuthAddress(ctx, "openai.responses", chatgptCodexURL)
	require.NoError(t, err)
	require.Equal(t, chatgptCodexURL, resolved)
}

func TestOAuthAddressPolicyConcurrentSavesPreserveHistory(t *testing.T) {
	repo := &oauthAddressTestRepo{}
	svc := NewSettingService(repo, nil)
	var wg sync.WaitGroup
	errorsFound := make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			_, err := svc.UpdateOAuthAddress(context.Background(), "openai.responses", fmt.Sprintf("https://relay.example/%d/responses", n))
			errorsFound <- err
		}(i)
	}
	wg.Wait()
	close(errorsFound)
	for err := range errorsFound {
		require.NoError(t, err)
	}
	policy, err := svc.GetOAuthAddressPolicy(context.Background())
	require.NoError(t, err)
	require.Len(t, policy.Endpoints[2].History, 21)
}
