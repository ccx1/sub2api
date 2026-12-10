//go:build unit

package service

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/imroc/req/v3"
	"github.com/stretchr/testify/require"
)

type credentialCooldownTestRepo struct {
	AccountRepository
	mu     sync.Mutex
	row    *Account
	clears int
}

func (r *credentialCooldownTestRepo) UpdateExtra(_ context.Context, _ int64, extra map[string]any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	copy := *r.row
	copy.Extra = maps.Clone(r.row.Extra)
	if copy.Extra == nil {
		copy.Extra = map[string]any{}
	}
	maps.Copy(copy.Extra, extra)
	r.row = &copy
	return nil
}

type credentialCooldownUnsupportedRepo struct {
	AccountRepository
	source *credentialCooldownTestRepo
}

type credentialCooldownCASCache struct {
	TempUnschedCache
	mu      sync.Mutex
	state   *TempUnschedState
	deletes int
}

func (c *credentialCooldownCASCache) GetTempUnsched(context.Context, int64) (*TempUnschedState, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state == nil {
		return nil, nil
	}
	copy := *c.state
	return &copy, nil
}
func (c *credentialCooldownCASCache) DeleteTempUnschedIfUnchanged(_ context.Context, _ int64, expected *TempUnschedState) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state != nil && !reflect.DeepEqual(c.state, expected) {
		return false, nil
	}
	c.deletes++
	c.state = nil
	return true, nil
}

func (r *credentialCooldownUnsupportedRepo) GetByID(ctx context.Context, id int64) (*Account, error) {
	return r.source.GetByID(ctx, id)
}
func (r *credentialCooldownUnsupportedRepo) UpdateExtra(ctx context.Context, id int64, extra map[string]any) error {
	return r.source.UpdateExtra(ctx, id, extra)
}

func (r *credentialCooldownTestRepo) GetByID(context.Context, int64) (*Account, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	copy := *r.row
	copy.Credentials = maps.Clone(r.row.Credentials)
	return &copy, nil
}
func (r *credentialCooldownTestRepo) ClearOpenAICredentialCooldownIfUnchanged(_ context.Context, expected *Account) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.row.UpdatedAt != expected.UpdatedAt || !reflect.DeepEqual(r.row.Credentials, expected.Credentials) || !reflect.DeepEqual(r.row.ProxyID, expected.ProxyID) || !r.row.Schedulable || r.row.Status != StatusActive || !reflect.DeepEqual(r.row.TempUnschedulableUntil, expected.TempUnschedulableUntil) || r.row.TempUnschedulableReason != expected.TempUnschedulableReason {
		return false, nil
	}
	r.clears++
	next := *r.row
	next.TempUnschedulableUntil = nil
	next.TempUnschedulableReason = ""
	r.row = &next
	return true, nil
}

type credentialCooldownHTTP struct {
	HTTPUpstream
	client          *http.Client
	proxyURL        string
	profile         *tlsfingerprint.Profile
	upstreamProfile HTTPUpstreamProfile
}

func (u *credentialCooldownHTTP) DoWithTLS(req *http.Request, proxyURL string, _ int64, _ int, profile *tlsfingerprint.Profile) (*http.Response, error) {
	u.proxyURL, u.profile, u.upstreamProfile = proxyURL, profile, HTTPUpstreamProfileFromContext(req.Context())
	return u.client.Do(req)
}

type credentialCooldownProxyRepo struct {
	*credentialCooldownTestRepo
	proxy                *Proxy
	selections, disabled int
}

func (r *credentialCooldownProxyRepo) SelectRandomActiveProxy(context.Context) (*Proxy, error) {
	r.selections++
	return r.proxy, nil
}
func (r *credentialCooldownProxyRepo) DisableRandomProxyAccountIfUnavailable(context.Context, int64) error {
	r.disabled++
	return nil
}

func TestIssue1126CredentialCooldownFreshProbePreservesProxyAndTLS(t *testing.T) {
	for _, policy := range []string{"selected", RandomProxyEmptyPoolPolicyReject, RandomProxyEmptyPoolPolicyDisable} {
		t.Run(policy, func(t *testing.T) {
			until := time.Now().Add(time.Hour)
			a := wsSSETestAccount()
			a.UpdatedAt = time.Now()
			a.TempUnschedulableUntil = &until
			a.TempUnschedulableReason = "Authentication failed (401): fixture"
			a.Extra[ProxyModeExtraKey] = ProxyModeRandom
			a.Extra["anti_degradation"] = true
			a.Extra["tls_fingerprint_builtin"] = "nodejs24"
			if policy != "selected" {
				a.Extra[RandomProxyEmptyPoolPolicyExtraKey] = policy
			}
			repo := &credentialCooldownProxyRepo{credentialCooldownTestRepo: &credentialCooldownTestRepo{row: a}}
			if policy == "selected" {
				repo.proxy = &Proxy{ID: 123, Protocol: "http", Host: "proxy.fixture", Port: 8080, Status: StatusActive}
			}
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests++
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"models":[{"slug":"gpt-5.1","display_name":"fixture"}]}`))
			}))
			defer server.Close()
			previous := chatgptCodexModelsURL
			chatgptCodexModelsURL = server.URL
			t.Cleanup(func() { chatgptCodexModelsURL = previous })
			upstream := &credentialCooldownHTTP{client: server.Client()}
			gateway := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream}
			worker := &TokenRefreshService{accountRepo: repo, runtimeBlocker: gateway}
			require.True(t, worker.recoverOpenAICredentialCooldown(context.Background(), a))
			require.Equal(t, 1, repo.selections)
			require.Zero(t, repo.disabled)
			if policy == "selected" {
				require.Equal(t, 1, requests)
				require.Equal(t, repo.proxy.URL(), upstream.proxyURL)
				require.NotNil(t, upstream.profile)
				require.Equal(t, HTTPUpstreamProfileOpenAI, upstream.upstreamProfile)
				require.Equal(t, 1, repo.clears)
			} else {
				require.Zero(t, requests, "空池不能绕过pool直连")
				require.Zero(t, repo.clears)
				require.NotNil(t, repo.row.TempUnschedulableUntil)
			}
			require.Nil(t, a.ProxyID, "随机出口不能落进原DB快照")
			require.Nil(t, a.Proxy)
			require.Nil(t, repo.row.ProxyID)
		})
	}
}

func TestIssue1126CredentialCooldownFreshProbeAndSnapshotClear(t *testing.T) {
	for _, change := range []string{"current", "probe rejected", "credentials rotated", "new cooldown", "manual pause", "new proxy", "runtime block replaced", "cache replaced"} {
		t.Run(change, func(t *testing.T) {
			until := time.Now().Add(time.Hour)
			a := wsSSETestAccount()
			a.UpdatedAt = time.Now()
			a.TempUnschedulableUntil = &until
			a.TempUnschedulableReason = "Authentication failed (401): invalid or expired credentials"
			repo := &credentialCooldownTestRepo{row: a}
			gateway := &OpenAIGatewayService{cfg: &config.Config{}}
			gateway.BlockAccountScheduling(a, until, "fixture401")
			cache := &credentialCooldownCASCache{state: &TempUnschedState{UntilUnix: until.Unix(), StatusCode: 401, ErrorMessage: a.TempUnschedulableReason}}
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				requests++
				require.Equal(t, "Bearer "+a.GetOpenAIAccessToken(), req.Header.Get("Authorization"))
				require.Empty(t, req.Header.Get("If-None-Match"))
				repo.mu.Lock()
				next := *repo.row
				next.Credentials = maps.Clone(repo.row.Credentials)
				switch change {
				case "credentials rotated":
					next.Credentials["access_token"] = "new-token"
				case "new cooldown":
					u := until.Add(time.Hour)
					next.TempUnschedulableUntil = &u
					next.TempUnschedulableReason = "new failure"
				case "manual pause":
					next.Schedulable = false
				case "new proxy":
					id := int64(9)
					next.ProxyID = &id
				}
				if change != "current" && change != "probe rejected" && change != "runtime block replaced" && change != "cache replaced" {
					next.UpdatedAt = next.UpdatedAt.Add(time.Second)
				}
				repo.row = &next
				repo.mu.Unlock()
				if change == "runtime block replaced" {
					gateway.BlockAccountScheduling(a, until.Add(time.Hour), "new runtime failure")
				}
				if change == "cache replaced" {
					cache.mu.Lock()
					next := *cache.state
					next.TriggeredAtUnix++
					cache.state = &next
					cache.mu.Unlock()
				}
				w.Header().Set("Content-Type", "application/json")
				if change == "probe rejected" {
					w.WriteHeader(401)
					_, _ = w.Write([]byte(`{"error":{"code":"token_revoked"}}`))
					return
				}
				_, _ = w.Write([]byte(`{"models":[{"slug":"gpt-5.1","display_name":"fixture"}]}`))
			}))
			defer server.Close()
			previous := chatgptCodexModelsURL
			chatgptCodexModelsURL = server.URL
			t.Cleanup(func() { chatgptCodexModelsURL = previous })
			gateway.httpUpstream = &credentialCooldownHTTP{client: server.Client()}
			worker := &TokenRefreshService{accountRepo: repo, runtimeBlocker: gateway, tempUnschedCache: cache}
			require.True(t, worker.recoverOpenAICredentialCooldown(context.Background(), a))
			require.Equal(t, 1, requests)
			if change == "current" || change == "runtime block replaced" || change == "cache replaced" {
				require.Equal(t, 1, repo.clears)
				require.Nil(t, repo.row.TempUnschedulableUntil)
			} else {
				require.Zero(t, repo.clears)
				require.NotNil(t, repo.row.TempUnschedulableUntil)
			}
			if change == "current" {
				require.Nil(t, cache.state)
				require.Equal(t, 1, cache.deletes)
				require.False(t, gateway.isOpenAIAccountRuntimeBlocked(a))
			} else {
				require.True(t, gateway.isOpenAIAccountRuntimeBlocked(a), "failed or superseded probe must not clear a newer block")
			}
			if change == "cache replaced" {
				require.NotNil(t, cache.state)
				require.Equal(t, int64(1), cache.state.TriggeredAtUnix)
				require.Zero(t, cache.deletes)
			}
		})
	}
}

func TestIssue1126CredentialCooldownPostRefreshKeepsCacheAndPrivacySync(t *testing.T) {
	for _, mode := range []string{"probe rejected", "missing CAS", "new credentials during probe"} {
		t.Run(mode, func(t *testing.T) {
			until := time.Now().Add(time.Hour)
			a := wsSSETestAccount()
			a.UpdatedAt = time.Now()
			a.TempUnschedulableUntil = &until
			a.TempUnschedulableReason = "Authentication failed (401): invalid or expired credentials"
			repo := &credentialCooldownTestRepo{row: a}
			gateway := &OpenAIGatewayService{cfg: &config.Config{}}
			gateway.BlockAccountScheduling(a, until, "fixture401")
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests++
				if mode == "new credentials during probe" {
					repo.mu.Lock()
					next := *repo.row
					next.Credentials = maps.Clone(repo.row.Credentials)
					next.Credentials["access_token"] = "newer-durable-token"
					next.UpdatedAt = next.UpdatedAt.Add(time.Second)
					repo.row = &next
					repo.mu.Unlock()
				}
				w.WriteHeader(401)
				_, _ = w.Write([]byte(`{"error":{"code":"token_revoked"}}`))
			}))
			defer server.Close()
			previous := chatgptCodexModelsURL
			chatgptCodexModelsURL = server.URL
			t.Cleanup(func() { chatgptCodexModelsURL = previous })
			gateway.httpUpstream = &credentialCooldownHTTP{client: server.Client()}
			invalidator := &tokenCacheInvalidatorStub{}
			scheduler := &tokenRefreshSchedulerCache{}
			privacyCalls := 0
			worker := &TokenRefreshService{accountRepo: repo, runtimeBlocker: gateway, cacheInvalidator: invalidator, schedulerCache: scheduler,
				privacyClientFactory: func(string) (*req.Client, error) { privacyCalls++; return nil, errors.New("fixture privacy failure") }}
			if mode == "missing CAS" {
				worker.accountRepo = &credentialCooldownUnsupportedRepo{source: repo}
			}
			worker.postRefreshActions(context.Background(), a)
			if mode == "missing CAS" {
				require.Zero(t, requests)
			} else {
				require.Equal(t, 1, requests)
			}
			require.Zero(t, repo.clears)
			require.NotNil(t, repo.row.TempUnschedulableUntil)
			require.True(t, gateway.isOpenAIAccountRuntimeBlocked(a))
			require.Equal(t, 1, invalidator.calls)
			require.Equal(t, 1, scheduler.setAccountCalls)
			require.Equal(t, repo.row.Credentials, invalidator.lastAccount.Credentials)
			require.Equal(t, repo.row.Credentials, scheduler.lastAccount.Credentials)
			require.Equal(t, 1, privacyCalls, "健康未恢复不能跳过原privacy收尾")
		})
	}
}
