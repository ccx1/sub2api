package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestVM2APIManagementRateLimitSharesCooldownAcrossClientEntrypoints(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(429)
		_, _ = w.Write([]byte(`{"error":{"code":"gateway_rate_limit","message":"Bearer SECRET","token":"SECRET"}}`))
	}))
	defer server.Close()
	s, repo, _, _ := vm2apiFixture(t)
	repo.connection.BaseURL = server.URL
	for i := 0; i < 2; i++ {
		client, err := s.managementClient(repo.connection)
		require.NoError(t, err)
		err = client.validateTenant(context.Background(), "tenant")
		require.True(t, vm2apiHasStatus(err, 429))
		var remote = err.(*vm2apiHTTPError)
		require.Greater(t, remote.RetryAfter, time.Minute)
		raw, err := json.Marshal(vm2apiDescribeError(err))
		require.NoError(t, err)
		require.NotContains(t, string(raw), "SECRET")
	}
	require.Equal(t, 1, requests)
	other := *repo.connection
	other.ManagementKeyCiphertext = "cipher:other-management-key"
	client, err := s.managementClient(&other)
	require.NoError(t, err)
	require.Error(t, client.validateTenant(context.Background(), "tenant"))
	require.Equal(t, 2, requests)
}

func TestVM2APIRetryAfterAcceptsSecondsAndHTTPDate(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	require.Equal(t, 90*time.Second, vm2apiRetryAfter("90", now))
	require.Equal(t, time.Minute, vm2apiRetryAfter(now.Add(time.Minute).Format(http.TimeFormat), now))
	require.Zero(t, vm2apiRetryAfter("invalid", now))
	require.Zero(t, vm2apiRetryAfter("-1", now))
}
