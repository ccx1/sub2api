package repository

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/pkg/poolguard"
	"github.com/stretchr/testify/require"
)

func TestPoolGuardPauseRejectsStaleConfigurationOrRecovery(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	g := &accountPoolErrorGuard{db: db}
	a := poolGuardAccount{policy: poolguard.Policy{Enabled: true, Threshold: 90, WindowMinutes: 5, MinSamples: 20}, raw: `{"enabled":true}`, state: `{"generation":"old"}`, identity: "old-wire"}
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta("UPDATE accounts SET status='error'")).WithArgs(int64(7), sqlmock.AnyArg(), sqlmock.AnyArg(), a.raw, a.state, a.identity).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()
	require.NoError(t, g.pause(context.Background(), 7, a, poolguard.Evidence{Ready: true, Total: 20, Failures: 18}))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPoolGuardOutboxFailureRollsBackState(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	g := &accountPoolErrorGuard{db: db}
	a := poolGuardAccount{policy: poolguard.Policy{Enabled: true, Threshold: 90, WindowMinutes: 5, MinSamples: 20}, raw: `{"enabled":true}`, state: `{}`}
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE accounts SET status='error'").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO scheduler_outbox").WillReturnError(context.DeadlineExceeded)
	mock.ExpectRollback()
	require.Error(t, g.pause(context.Background(), 7, a, poolguard.Evidence{Ready: true, Total: 20, Failures: 18}))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPoolGuardTransportCloseDoesNotBecomeCallerCancellation(t *testing.T) {
	caller, cancelCaller := context.WithCancel(context.Background())
	t.Cleanup(cancelCaller)
	inner, cancelInner := context.WithCancel(caller)
	req, _ := http.NewRequestWithContext(inner, http.MethodPost, "https://upstream.invalid/v1/messages", nil)
	resp := &http.Response{StatusCode: 503, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"error":{}}`))}
	var got poolguard.Outcome
	observePoolGuard(req, resp, nil, caller, func(o poolguard.Outcome) { got = o })
	cancelInner()
	require.NoError(t, resp.Body.Close())
	require.Equal(t, poolguard.Outcome{Known: true, Failed: true}, got)
	require.Empty(t, poolGuardProtocol(&http.Request{URL: &url.URL{Path: "/v1/responses/compact"}}))
}

func TestPoolGuardTransportSkipsUnsupportedEncoding(t *testing.T) {
	req, _ := http.NewRequest(http.MethodPost, "https://upstream.invalid/v1/messages", nil)
	resp := &http.Response{StatusCode: 503, Header: http.Header{"Content-Encoding": []string{"gzip"}}, Body: io.NopCloser(strings.NewReader("compressed"))}
	var got poolguard.Outcome
	called := false
	observePoolGuard(req, resp, nil, context.Background(), func(o poolguard.Outcome) { got = o; called = true })
	require.True(t, called)
	require.False(t, got.Known)
	require.True(t, got.Incomplete)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, "compressed", string(body))
	require.NoError(t, resp.Body.Close())
}

func TestPoolGuardRequestMatchesCurrentCredentialIdentity(t *testing.T) {
	a := poolGuardAccount{apiKeyHash: "e5cba4412cf4087d49649486687b332d", origin: "https://relay.example/base"}
	req, _ := http.NewRequest(http.MethodPost, "https://relay.example/base/v1/messages", nil)
	req.Header.Set("Authorization", "Bearer fixture-key")
	// Compute the fixture through the same one-way digest, without retaining credentials in state.
	digest := md5.Sum([]byte("fixture-key"))
	a.apiKeyHash = hex.EncodeToString(digest[:])
	require.True(t, a.matchesRequest(req))
	req.Header.Set("Authorization", "Bearer stale-key")
	require.False(t, a.matchesRequest(req))
	req.Header.Set("Authorization", "Bearer fixture-key")
	req.URL.Host = "other.example"
	require.False(t, a.matchesRequest(req))
}
