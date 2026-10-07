package repository

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type astraDisableWriteCapture struct {
	sqlExecutor
	count    int
	sourceID int64
}

func (c *astraDisableWriteCapture) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if strings.Contains(query, "WITH disabled AS") {
		c.count++
		c.sourceID, _ = args[0].(int64)
		return sqlmock.NewResult(0, 1), nil
	}
	return c.sqlExecutor.ExecContext(ctx, query, args...)
}

func TestAstraSourceProxyTrueEmptyPoolPolicies(t *testing.T) {
	for _, policy := range []string{service.RandomProxyEmptyPoolPolicyReject, service.RandomProxyEmptyPoolPolicyDirect, service.RandomProxyEmptyPoolPolicyDisable} {
		t.Run(policy, func(t *testing.T) {
			f := newAstraSourceProxyTest(t, 0)
			f.extra(t, map[string]any{service.RandomProxyEmptyPoolPolicyExtraKey: policy})
			capture := &astraDisableWriteCapture{sqlExecutor: f.repo.sql}
			f.repo.sql = capture
			lease, err := f.repo.SelectAstraSourceProxy(t.Context(), service.AstraSourceProxyRequest{SourceAccountID: f.id})
			if policy == service.RandomProxyEmptyPoolPolicyDirect {
				require.NoError(t, err)
				require.NotNil(t, lease)
				require.Empty(t, lease.URL())
				require.Equal(t, "direct", lease.ExitIdentity)
				require.NoError(t, f.repo.ValidateAstraSourceProxy(t.Context(), lease, 0))
				_, err = f.repo.SelectAstraSourceProxy(t.Context(), service.AstraSourceProxyRequest{SourceAccountID: f.id, ExcludeExitIdentities: []string{"direct"}})
				require.ErrorIs(t, err, service.ErrAstraProxyExhausted)
				f.pool.loadCandidates = astraCandidatesLoader(ipGuardCandidate(1, "203.0.113.1"))
				require.ErrorIs(t, f.repo.ValidateAstraSourceProxy(t.Context(), lease, 0), service.ErrAstraProxyLeaseChanged)
			} else {
				require.ErrorIs(t, err, service.ErrRandomProxyUnavailable)
				require.Equal(t, policy, service.RandomProxyUnavailablePolicy(err))
				require.Nil(t, lease)
			}
			if policy == service.RandomProxyEmptyPoolPolicyDisable {
				require.Equal(t, 1, capture.count)
				require.Equal(t, f.id, capture.sourceID)
			} else {
				require.Zero(t, capture.count)
			}
		})
	}
}

func TestAstraSourceProxyDisableRechecksRecoveredPool(t *testing.T) {
	f := newAstraSourceProxyTest(t, 0)
	f.extra(t, map[string]any{service.RandomProxyEmptyPoolPolicyExtraKey: service.RandomProxyEmptyPoolPolicyDisable})
	capture := &astraDisableWriteCapture{sqlExecutor: f.repo.sql}
	f.repo.sql = capture
	reads := 0
	f.pool.loadCandidates = func(context.Context, service.ProxyPoolSelection) ([]proxyPoolCandidate, error) {
		reads++
		if reads == 1 {
			return nil, nil
		}
		return []proxyPoolCandidate{ipGuardCandidate(1, "203.0.113.1")}, nil
	}
	_, err := f.repo.SelectAstraSourceProxy(t.Context(), service.AstraSourceProxyRequest{SourceAccountID: f.id})
	require.ErrorIs(t, err, service.ErrRandomProxyUnavailable)
	require.Equal(t, 2, reads)
	require.Zero(t, capture.count)
}

func TestAstraSourceProxyExhaustionNeverRunsEmptyPolicy(t *testing.T) {
	for _, policy := range []string{service.RandomProxyEmptyPoolPolicyDisable, service.RandomProxyEmptyPoolPolicyDirect} {
		t.Run(policy, func(t *testing.T) {
			f := newAstraSourceProxyTest(t, 0, ipGuardCandidate(1, "203.0.113.1"))
			f.extra(t, map[string]any{service.RandomProxyEmptyPoolPolicyExtraKey: policy})
			capture := &astraDisableWriteCapture{sqlExecutor: f.repo.sql}
			f.repo.sql = capture
			lease, err := f.repo.SelectAstraSourceProxy(t.Context(), service.AstraSourceProxyRequest{SourceAccountID: f.id, ExcludeProxyIDs: []int64{1}})
			require.ErrorIs(t, err, service.ErrAstraProxyExhausted)
			require.Nil(t, lease)
			require.Zero(t, capture.count)
		})
	}
}

type astraFailingQualitySettings struct{ proxyPoolSettingsStub }

func (astraFailingQualitySettings) GetProxyQualityGuardSettings(context.Context) (service.ProxyQualityGuardSettings, error) {
	return service.ProxyQualityGuardSettings{}, errors.New("quality settings unavailable")
}

func TestAstraSourceProxyDependencyFailuresCannotBecomeDirect(t *testing.T) {
	for _, reason := range []string{"database", "redis", "quality_settings", "capacity_settings", "ip_state"} {
		t.Run(reason, func(t *testing.T) {
			candidate := ipGuardCandidate(1, "203.0.113.1")
			f := newAstraSourceProxyTest(t, 0, candidate)
			f.extra(t, map[string]any{service.RandomProxyEmptyPoolPolicyExtraKey: service.RandomProxyEmptyPoolPolicyDirect})
			switch reason {
			case "database":
				f.pool.loadCandidates = func(context.Context, service.ProxyPoolSelection) ([]proxyPoolCandidate, error) {
					return nil, errors.New("database unavailable")
				}
			case "redis":
				require.NoError(t, f.pool.rdb.Close())
			case "quality_settings":
				f.pool.settings = astraFailingQualitySettings{}
			case "capacity_settings":
				f.pool.settings = proxyPoolSettingsStub{err: errors.New("capacity settings unavailable")}
			case "ip_state":
				require.NoError(t, f.pool.rdb.Set(t.Context(), proxyIPGuardKey(candidate.proxy.Host), `{"disabled":"bad"}`, 0).Err())
			}
			lease, err := f.repo.SelectAstraSourceProxy(t.Context(), service.AstraSourceProxyRequest{SourceAccountID: f.id})
			require.Error(t, err)
			require.Nil(t, lease)
		})
	}
}
