package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVM2APICreateAllocatesProxyAndPinsUSTimezone(t *testing.T) {
	for _, platform := range []string{PlatformAnthropic, PlatformOpenAI} {
		t.Run(platform, func(t *testing.T) {
			s, repo, remote, work := vm2apiFixture(t)
			repo.account.Platform = platform
			require.NoError(t, s.processWork(context.Background(), work))
			require.Equal(t, true, remote.createRequest["auto_allocate_proxy"])
			require.Equal(t, "America/New_York", remote.createRequest["timezone"])
			require.Equal(t, false, remote.createRequest["start"])
			require.Equal(t, "px-auto", remote.proxyID)
			require.Zero(t, remote.allocated)
			remote.proxyID, remote.timezone = "px-manual", "America/Chicago"
			require.NoError(t, s.processWork(context.Background(), work))
			require.Equal(t, 1, remote.created)
			require.Equal(t, "px-manual", remote.proxyID)
			require.Equal(t, "America/Chicago", remote.timezone)
		})
	}
}

func TestVM2APICreatePreservesExplicitProxy(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	repo.connection.ProxyID = "px-configured"
	require.NoError(t, s.processWork(context.Background(), work))
	require.Equal(t, "px-configured", remote.createRequest["proxy_id"])
	require.Equal(t, "px-configured", remote.proxyID)
	require.Zero(t, remote.allocated)
}

func TestVM2APINoProxyCapacityWaitsBeforeOAuthImportAndRecovers(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	remote.poolEmpty = true
	require.Error(t, s.processWork(context.Background(), work))
	require.Equal(t, 1, remote.created)
	require.Zero(t, remote.imported)
	require.Zero(t, remote.started)
	require.Nil(t, remote.key)
	require.False(t, repo.completed)
	require.NotEmpty(t, repo.account.GetCredential("access_token"))
	remote.poolEmpty = false
	require.NoError(t, s.processWork(context.Background(), work))
	require.Equal(t, 1, remote.created, "补充代理后复用原 VM")
	require.Equal(t, "px-recovered", remote.proxyID)
	require.Equal(t, 1, remote.imported)
	require.True(t, repo.completed)
}

func TestVM2APIAllocateProxyMustBeConfirmedBeforeImport(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	remote.deferAllocation, remote.allocationMissing = true, true
	require.Error(t, s.processWork(context.Background(), work))
	require.Equal(t, 1, remote.allocated)
	require.Zero(t, remote.imported)
	require.False(t, repo.completed)
}

func TestVM2APIMissingExplicitProxyRetriesConfiguredBinding(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	repo.connection.ProxyID = "px-configured"
	remote.poolEmpty = true
	require.Error(t, s.processWork(context.Background(), work))
	require.Zero(t, remote.imported)
	require.Zero(t, remote.allocated, "指定代理失败不能改选其它出口")
	remote.poolEmpty = false
	require.NoError(t, s.processWork(context.Background(), work))
	require.Equal(t, 1, remote.created)
	require.Equal(t, "px-configured", remote.proxyID)
}

func TestVM2APIUnavailableBoundProxyBlocksImportWithoutRotation(t *testing.T) {
	s, repo, remote, work := vm2apiFixture(t)
	remote.proxyUnavailable = true
	require.Error(t, s.processWork(context.Background(), work))
	require.Equal(t, "px-auto", remote.proxyID)
	require.Zero(t, remote.allocated)
	require.Zero(t, remote.imported)
	require.False(t, repo.completed)
}
