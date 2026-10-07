package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type astraSourceProxyFixture struct {
	repo *accountRepository
	pool *ProxyPoolAllocator
	id   int64
}

func newAstraSourceProxyTest(t *testing.T, limit int, candidates ...proxyPoolCandidate) astraSourceProxyFixture {
	t.Helper()
	apiRepo, client := newAPIKeyRepoSQLite(t)
	pool, _ := newProxyPoolAllocatorTest(t, limit, candidates...)
	repo := newAccountRepositoryWithSQL(client, apiRepo.sql, nil)
	repo.proxyPool = pool
	f := astraSourceProxyFixture{repo: repo, pool: pool}
	f.id = f.account(t)
	return f
}

func (f astraSourceProxyFixture) account(t *testing.T) int64 {
	t.Helper()
	account, err := f.repo.client.Account.Create().SetName("astra-source").SetPlatform(service.PlatformOpenAI).
		SetType(service.AccountTypeOAuth).SetStatus(service.StatusActive).SetSchedulable(false).
		SetCredentials(map[string]any{"access_token": "test-token"}).
		SetExtra(map[string]any{service.ProxyModeExtraKey: service.ProxyModeRandom, service.ProxyRegionModeExtraKey: "off"}).Save(t.Context())
	require.NoError(t, err)
	return account.ID
}

func (f astraSourceProxyFixture) extra(t *testing.T, fields map[string]any) {
	t.Helper()
	account, err := f.repo.GetByID(t.Context(), f.id)
	require.NoError(t, err)
	for key, value := range fields {
		account.Extra[key] = value
	}
	require.NoError(t, f.repo.client.Account.UpdateOneID(f.id).SetExtra(account.Extra).Exec(t.Context()))
}

func (f astraSourceProxyFixture) selectProxy(t *testing.T, request service.AstraSourceProxyRequest) *service.AstraSourceProxyLease {
	t.Helper()
	request.SourceAccountID = f.id
	lease, err := f.repo.SelectAstraSourceProxy(t.Context(), request)
	require.NoError(t, err)
	require.NotNil(t, lease)
	return lease
}

func TestAstraSourceProxyRotatesWithoutPersistingOrReusingExcludedAffinity(t *testing.T) {
	f := newAstraSourceProxyTest(t, 0, ipGuardCandidate(1, "203.0.113.1"), ipGuardCandidate(2, "203.0.113.2"))
	first := f.selectProxy(t, service.AstraSourceProxyRequest{})
	second := f.selectProxy(t, service.AstraSourceProxyRequest{ExcludeProxyIDs: []int64{first.Proxy.ID}})
	require.NotEqual(t, first.Proxy.ID, second.Proxy.ID)
	require.NoError(t, f.repo.ValidateAstraSourceProxy(t.Context(), second, 0))
	account, err := f.repo.GetByID(t.Context(), f.id)
	require.NoError(t, err)
	require.Nil(t, account.ProxyID)
	require.True(t, account.IsRandomProxy())
	require.False(t, account.Schedulable, "donor need not be available to business scheduling")
	require.LessOrEqual(t, time.Until(second.ExpiresAt), 4*time.Minute)
}

func TestAstraSourceProxyExcludesSharedKnownAndUnknownExits(t *testing.T) {
	for _, known := range []bool{true, false} {
		t.Run(strconv.FormatBool(known), func(t *testing.T) {
			first, second, third := ipGuardCandidate(1, "same.example"), ipGuardCandidate(2, "same.example"), ipGuardCandidate(3, "other.example")
			f := newAstraSourceProxyTest(t, 0, first, second, third)
			if known {
				second.proxy.Host = "alias.example"
				for _, candidate := range []proxyPoolCandidate{first, second} {
					require.NoError(t, f.pool.latencyCache.SetProxyLatency(t.Context(), candidate.proxy.ID, &service.ProxyLatencyInfo{
						Success: true, IPAddress: "203.0.113.7", UpdatedAt: time.Now(), ProxyIdentity: service.ProxyProbeIdentity(candidate.proxy)}))
				}
			}
			lease := f.selectProxy(t, service.AstraSourceProxyRequest{ExcludeProxyIDs: []int64{3}})
			if known {
				require.Equal(t, "203.0.113.7", lease.ExitIdentity)
			} else {
				require.Contains(t, lease.ExitIdentity, "proxy:")
			}
			next := f.selectProxy(t, service.AstraSourceProxyRequest{ExcludeExitIdentities: []string{lease.ExitIdentity}})
			require.EqualValues(t, 3, next.Proxy.ID)
		})
	}
}

func TestAstraSourceProxyIdentitySharedBySourcesAndSecretsStayInternal(t *testing.T) {
	candidate := ipGuardCandidate(1, "proxy.example")
	candidate.proxy.Username, candidate.proxy.Password = "private-user", "private-password"
	f := newAstraSourceProxyTest(t, 0, candidate)
	first := f.selectProxy(t, service.AstraSourceProxyRequest{})
	second, err := f.repo.SelectAstraSourceProxy(t.Context(), service.AstraSourceProxyRequest{SourceAccountID: f.account(t)})
	require.NoError(t, err)
	require.Equal(t, first.Identity, second.Identity)
	require.NotEqual(t, first.PolicyIdentity, second.PolicyIdentity)
	raw, err := json.Marshal(first)
	require.NoError(t, err)
	require.JSONEq(t, `{}`, string(raw))
	_, err = f.repo.SelectAstraSourceProxy(t.Context(), service.AstraSourceProxyRequest{SourceAccountID: f.id, ExcludeIdentities: []string{first.Identity}})
	require.ErrorIs(t, err, service.ErrAstraProxyExhausted)
}

func TestAstraSourceProxyLeaseExpiryAndRuntimeChanges(t *testing.T) {
	for _, change := range []string{"expired_lease", "expired_proxy", "endpoint", "exit", "policy", "source_disabled", "source_expired", "source_fixed"} {
		t.Run(change, func(t *testing.T) {
			candidate := ipGuardCandidate(1, "proxy.example")
			f := newAstraSourceProxyTest(t, 0, candidate)
			lease := f.selectProxy(t, service.AstraSourceProxyRequest{})
			switch change {
			case "expired_lease":
				lease.ExpiresAt = time.Now().Add(-time.Second)
			case "expired_proxy":
				past := time.Now().Add(-time.Second)
				candidate.proxy.ExpiresAt = &past
			case "endpoint":
				candidate.proxy.Password = "changed"
			case "exit":
				require.NoError(t, f.pool.latencyCache.SetProxyLatency(t.Context(), 1, &service.ProxyLatencyInfo{Success: true, IPAddress: "203.0.113.9", UpdatedAt: time.Now(), ProxyIdentity: service.ProxyProbeIdentity(candidate.proxy)}))
			case "policy":
				f.extra(t, map[string]any{service.RandomProxyPoolScopeExtraKey: service.RandomProxyPoolSelected, service.RandomProxyPoolIDsExtraKey: []int64{1}})
			case "source_disabled":
				require.NoError(t, f.repo.client.Account.UpdateOneID(f.id).SetStatus(service.StatusDisabled).Exec(t.Context()))
			case "source_expired":
				require.NoError(t, f.repo.client.Account.UpdateOneID(f.id).SetExpiresAt(time.Now().Add(-time.Second)).Exec(t.Context()))
			case "source_fixed":
				f.extra(t, map[string]any{service.ProxyModeExtraKey: "fixed"})
			}
			require.Error(t, f.repo.ValidateAstraSourceProxy(t.Context(), lease, 0))
		})
	}
}

func TestAstraSourceProxyLeaseIgnoresUnrelatedAccountAndProxyMetadata(t *testing.T) {
	candidate := ipGuardCandidate(1, "proxy.example")
	f := newAstraSourceProxyTest(t, 0, candidate)
	f.extra(t, map[string]any{service.RandomProxyMaxReuseMinutesExtraKey: 1})
	lease := f.selectProxy(t, service.AstraSourceProxyRequest{})
	require.LessOrEqual(t, time.Until(lease.ExpiresAt), time.Minute)
	f.extra(t, map[string]any{"random_proxy_last_used": "observation", "unrelated": true})
	require.NoError(t, f.repo.client.Account.UpdateOneID(f.id).SetCredentials(map[string]any{"access_token": "rotated-token"}).Exec(t.Context()))
	candidate.proxy.Name = "renamed"
	require.NoError(t, f.repo.ValidateAstraSourceProxy(t.Context(), lease, 0))
}

func TestAstraSourceProxyRejectsFixedShadowAndNonOAuthSources(t *testing.T) {
	for _, kind := range []string{"fixed", "shadow", "apikey", "setup-token"} {
		t.Run(kind, func(t *testing.T) {
			f := newAstraSourceProxyTest(t, 0, ipGuardCandidate(1, "203.0.113.1"))
			switch kind {
			case "fixed":
				f.extra(t, map[string]any{service.ProxyModeExtraKey: "fixed"})
			case "shadow":
				require.NoError(t, f.repo.client.Account.UpdateOneID(f.id).SetParentAccountID(f.account(t)).Exec(t.Context()))
			default:
				require.NoError(t, f.repo.client.Account.UpdateOneID(f.id).SetType(kind).Exec(t.Context()))
			}
			lease, err := f.repo.SelectAstraSourceProxy(t.Context(), service.AstraSourceProxyRequest{SourceAccountID: f.id})
			if kind == "setup-token" {
				require.NoError(t, err)
				require.NotNil(t, lease)
			} else {
				require.Error(t, err)
				require.Nil(t, lease)
			}
		})
	}
}

func astraCandidatesLoader(candidates ...proxyPoolCandidate) func(context.Context, service.ProxyPoolSelection) ([]proxyPoolCandidate, error) {
	return func(_ context.Context, selection service.ProxyPoolSelection) ([]proxyPoolCandidate, error) {
		return candidates, nil
	}
}

func astraLeaseProxyID(lease *service.AstraSourceProxyLease) string {
	return fmt.Sprintf("%d", lease.Proxy.ID)
}
