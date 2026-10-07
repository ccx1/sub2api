package repository

import (
	"strconv"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestAstraSourceProxyHonorsSelectedScopeAndRegionBeforeExclusions(t *testing.T) {
	jp, us, outside := ipGuardCandidate(1, "jp.example"), ipGuardCandidate(2, "us.example"), ipGuardCandidate(3, "outside.example")
	jp.proxy.CountryCode, us.proxy.CountryCode, outside.proxy.CountryCode = "JP", "US", "JP"
	f := newAstraSourceProxyTest(t, 0, jp, us, outside)
	f.extra(t, map[string]any{service.RandomProxyPoolScopeExtraKey: service.RandomProxyPoolSelected, service.RandomProxyPoolIDsExtraKey: []int64{1, 2},
		service.ProxyRegionModeExtraKey: "manual", service.ProxyRegionCountryExtraKey: "JP"})
	lease := f.selectProxy(t, service.AstraSourceProxyRequest{})
	require.EqualValues(t, 1, lease.Proxy.ID)
	_, err := f.repo.SelectAstraSourceProxy(t.Context(), service.AstraSourceProxyRequest{SourceAccountID: f.id, ExcludeProxyIDs: []int64{1}})
	require.ErrorIs(t, err, service.ErrAstraProxyExhausted, "exclusions must not grant a new region or pool scope")
	f.extra(t, map[string]any{service.ProxyRegionCountryExtraKey: "CA", service.RandomProxyRegionFallbackExtraKey: service.RandomProxyRegionFallbackNone})
	_, err = f.repo.SelectAstraSourceProxy(t.Context(), service.AstraSourceProxyRequest{SourceAccountID: f.id})
	require.ErrorIs(t, err, service.ErrRandomProxyUnavailable)
}

func TestAstraSourceProxyGroupMembershipAndPrivateProxyBoundary(t *testing.T) {
	f := newAstraSourceProxyTest(t, 0)
	group, err := f.repo.client.ProxyGroup.Create().SetName("astra-group").Save(t.Context())
	require.NoError(t, err)
	member := createPoolTestProxy(t, f.repo.client, "member")
	other := createPoolTestProxy(t, f.repo.client, "other")
	_, err = member.Update().SetGroupID(group.ID).Save(t.Context())
	require.NoError(t, err)
	f.pool.loadCandidates = astraCandidatesLoader(ipGuardCandidate(member.ID, "member.example"), ipGuardCandidate(other.ID, "other.example"))
	f.extra(t, map[string]any{service.RandomProxyPoolScopeExtraKey: service.RandomProxyPoolGroup, service.RandomProxyGroupIDExtraKey: group.ID})
	lease := f.selectProxy(t, service.AstraSourceProxyRequest{})
	require.Equal(t, member.ID, lease.Proxy.ID)
	_, err = member.Update().ClearGroupID().Save(t.Context())
	require.NoError(t, err)
	require.Error(t, f.repo.ValidateAstraSourceProxy(t.Context(), lease, 0))
	_, err = member.Update().SetGroupID(group.ID).Save(t.Context())
	require.NoError(t, err)
	_, err = f.repo.client.ExecContext(t.Context(), "INSERT INTO shared_pool_proxies(proxy_id, owner_user_id, fingerprint) VALUES(?,?,?)", member.ID, 99, "private")
	require.NoError(t, err)
	_, err = f.repo.SelectAstraSourceProxy(t.Context(), service.AstraSourceProxyRequest{SourceAccountID: f.id})
	require.ErrorIs(t, err, service.ErrRandomProxyUnavailable)
}

func TestAstraSourceProxyBorrowerReservationRetainsApprovedFallback(t *testing.T) {
	proxy := ipGuardCandidate(1, "us.example")
	proxy.proxy.CountryCode = "US"
	f := newAstraSourceProxyTest(t, 2, proxy)
	f.extra(t, map[string]any{service.ProxyRegionModeExtraKey: "manual", service.ProxyRegionCountryExtraKey: "CA"})
	lease := f.selectProxy(t, service.AstraSourceProxyRequest{})
	require.True(t, lease.Proxy.RegionFallback)
	require.NoError(t, f.repo.ValidateAstraSourceProxy(t.Context(), lease, 0))
	require.EqualValues(t, 1, f.pool.rdb.ZCard(t.Context(), proxyPoolLeaseKey(astraLeaseProxyID(lease))).Val(), "read-only check must not reserve another slot")
	borrower := f.account(t)
	require.NoError(t, f.repo.ValidateAstraSourceProxy(t.Context(), lease, borrower))
	require.EqualValues(t, 2, f.pool.rdb.ZCard(t.Context(), proxyPoolLeaseKey(astraLeaseProxyID(lease))).Val())
	require.ErrorIs(t, f.repo.ValidateAstraSourceProxy(t.Context(), lease, f.account(t)), service.ErrAstraProxyUnavailable)
	preferred := ipGuardCandidate(2, "ca.example")
	preferred.proxy.CountryCode = "CA"
	f.pool.loadCandidates = astraCandidatesLoader(proxy, preferred)
	require.ErrorIs(t, f.repo.ValidateAstraSourceProxy(t.Context(), lease, borrower), service.ErrAstraProxyLeaseChanged,
		"a newly preferred region must be evaluated against the whole source pool, not the pinned singleton")
}

func TestAstraSourceProxyCapacityAndCooldownNeverFallBackToDirect(t *testing.T) {
	for _, reason := range []string{"capacity", "transport", "source_failure", "ip"} {
		t.Run(reason, func(t *testing.T) {
			candidate := ipGuardCandidate(1, "203.0.113.1")
			if reason == "capacity" {
				candidate.fixedIDs = []string{"999"}
			}
			f := newAstraSourceProxyTest(t, 1, candidate)
			f.extra(t, map[string]any{service.RandomProxyEmptyPoolPolicyExtraKey: service.RandomProxyEmptyPoolPolicyDirect})
			switch reason {
			case "transport":
				require.NoError(t, f.pool.ReportTransportFailure(t.Context(), f.id, candidate.proxy))
			case "source_failure":
				now, err := f.pool.rdb.Time(t.Context()).Result()
				require.NoError(t, err)
				require.NoError(t, f.pool.rdb.ZAdd(t.Context(), proxyPoolFailureKey(strconv.FormatInt(f.id, 10)), redis.Z{Score: float64(now.Add(time.Minute).Unix()), Member: "1"}).Err())
			case "ip":
				seedProxyIPGuard(t, f.pool, candidate.proxy.Host, true, 0)
			}
			lease, err := f.repo.SelectAstraSourceProxy(t.Context(), service.AstraSourceProxyRequest{SourceAccountID: f.id})
			require.ErrorIs(t, err, service.ErrAstraProxyUnavailable)
			require.Nil(t, lease)
		})
	}
}

func TestAstraSourceProxyBorrowerCannotClearItsCooldown(t *testing.T) {
	f := newAstraSourceProxyTest(t, 0, ipGuardCandidate(1, "203.0.113.1"))
	lease := f.selectProxy(t, service.AstraSourceProxyRequest{})
	borrower := f.account(t)
	now, err := f.pool.rdb.Time(t.Context()).Result()
	require.NoError(t, err)
	key := proxyPoolFailureKey(strconv.FormatInt(borrower, 10))
	require.NoError(t, f.pool.rdb.ZAdd(t.Context(), key, redis.Z{Score: float64(now.Add(time.Minute).Unix()), Member: "1"}).Err())
	require.ErrorIs(t, f.repo.ValidateAstraSourceProxy(t.Context(), lease, borrower), service.ErrAstraProxyUnavailable)
	require.EqualValues(t, 1, f.pool.rdb.ZCard(t.Context(), key).Val())
}

func TestAstraSourceProxyLeaseCannotOutliveProxy(t *testing.T) {
	candidate := ipGuardCandidate(1, "203.0.113.1")
	expires := time.Now().Add(20 * time.Second)
	candidate.proxy.ExpiresAt = &expires
	f := newAstraSourceProxyTest(t, 0, candidate)
	lease := f.selectProxy(t, service.AstraSourceProxyRequest{})
	require.Equal(t, expires, lease.ExpiresAt)
}
