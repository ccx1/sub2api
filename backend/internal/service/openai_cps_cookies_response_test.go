package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestOpenAICPSCookieChallengeRecoveryBackoffAndRetryAfter(t *testing.T) {
	store, account, now := newOpenAICPSCookieStore(), cpsCookieAccount(910001), time.Now()
	for index, seconds := range []int{10, 30, 90, 120, 120} {
		lease := store.apply(account, cpsCookieRequest(t, chatgptCodexURL), "proxy", false)
		lease.observe(http.Header{"Set-Cookie": {"cf_clearance=fresh; Secure; Path=/; Max-Age=3600"}})
		lease.observeCookieOutcome(403, nil, []byte("Just a moment"), true, now)
		lease.release()
		require.Equal(t, now.Add(time.Duration(seconds)*time.Second), lease.account.state.Scopes[0].Cookies[0].ExpiresAt, "round %d", index)
	}
	lease := store.apply(account, cpsCookieRequest(t, chatgptCodexURL), "proxy", false)
	defer lease.release()
	lease.observe(http.Header{"Set-Cookie": {"cf_clearance=fresh; Secure; Path=/; Max-Age=3600"}})
	lease.observeCookieOutcome(403, http.Header{"Retry-After": {"240"}}, []byte("cf_chl"), true, now)
	require.Equal(t, now.Add(240*time.Second), lease.account.state.Scopes[0].Cookies[0].ExpiresAt)
}

func TestOpenAICPSCookieChallengeCounterSuccessAndStaleRecovery(t *testing.T) {
	for _, reset := range []string{"success", "stale"} {
		t.Run(reset, func(t *testing.T) {
			store, account, now := newOpenAICPSCookieStore(), cpsCookieAccount(910002), time.Now()
			first := store.apply(account, cpsCookieRequest(t, chatgptCodexURL), "proxy", false)
			first.observeCookieOutcome(403, nil, []byte("cf_chl"), true, now)
			first.release()
			second := store.apply(account, cpsCookieRequest(t, chatgptCodexURL), "proxy", false)
			defer second.release()
			if reset == "success" {
				second.observeCookieOutcome(101, nil, nil, true, now)
			} else {
				now = now.Add(time.Hour + time.Second)
			}
			second.observeCookieOutcome(403, nil, []byte("cf_chl"), true, now)
			require.Equal(t, 1, second.account.state.Scopes[0].recovery.challenges)
		})
	}
}

func TestOpenAICPSCookieResponsePreservesErrorBodyAndRecoversActualScope(t *testing.T) {
	store, account := newOpenAICPSCookieStore(), cpsCookieAccount(910003)
	lease := store.apply(account, cpsCookieRequest(t, chatgptCodexURL), "proxy-a", false)
	lease.observe(http.Header{"Set-Cookie": {"cf_clearance=old; Secure; Path=/; Max-Age=3600"}})
	body := "<html>Just a moment</html>" + strings.Repeat("x", 2*openAICPSCookieErrorSampleLimit)
	response := &http.Response{StatusCode: 403, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
	CompleteOpenAICPSCookieResponse(context.Background(), lease, response)
	read, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	require.Equal(t, body, string(read))
	require.NoError(t, response.Body.Close())
	require.WithinDuration(t, time.Now().Add(10*time.Second), lease.account.state.Scopes[0].Cookies[0].ExpiresAt, time.Second)
	require.Zero(t, lease.account.active)
	next := cpsCookieRequest(t, chatgptCodexURL)
	other := store.apply(account, next, "proxy-b", false)
	defer other.release()
	require.Empty(t, next.Header.Get("Cookie"))
}

func TestOpenAICPSCookieEmpty404RequiresCompleteBody(t *testing.T) {
	for _, test := range []struct {
		name, body string
		closeOnly  bool
		cleared    bool
	}{
		{"empty", "", false, true}, {"whitespace", " \n\t", false, true},
		{"json error", `{"error":"not found"}`, false, false}, {"unread", "", true, false},
		{"bounded whitespace", strings.Repeat(" ", openAICPSCookieErrorSampleLimit+1), false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			store, account := newOpenAICPSCookieStore(), cpsCookieAccount(910004)
			lease := store.apply(account, cpsCookieRequest(t, chatgptCodexURL), "proxy", false)
			lease.observe(http.Header{"Set-Cookie": {"cf_clearance=old; Secure; Path=/"}})
			response := &http.Response{StatusCode: 404, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(test.body))}
			CompleteOpenAICPSCookieResponse(context.Background(), lease, response)
			if !test.closeOnly {
				body, err := io.ReadAll(response.Body)
				require.NoError(t, err)
				require.Equal(t, test.body, string(body))
			}
			require.NoError(t, response.Body.Close())
			require.Equal(t, test.cleared, len(lease.account.state.Scopes[0].Cookies) == 0)
			require.Zero(t, lease.account.active)
		})
	}
}

type cpsCookieReadSpy struct {
	reads int
	err   error
}

func (r *cpsCookieReadSpy) Read([]byte) (int, error) { r.reads++; return 0, r.err }
func (r *cpsCookieReadSpy) Close() error             { return nil }

func TestOpenAICPSCookieResponseDoesNotPrefetchOrHideReadErrors(t *testing.T) {
	for _, status := range []int{200, 403, 404} {
		store, account := newOpenAICPSCookieStore(), cpsCookieAccount(910005)
		lease := store.apply(account, cpsCookieRequest(t, chatgptCodexURL), "proxy", false)
		lease.observe(http.Header{"Set-Cookie": {"cf_clearance=old; Secure; Path=/"}})
		failure := errors.New("upstream interrupted body")
		reader := &cpsCookieReadSpy{err: failure}
		response := &http.Response{StatusCode: status, Header: make(http.Header), Body: reader}
		CompleteOpenAICPSCookieResponse(context.Background(), lease, response)
		require.Zero(t, reader.reads)
		if status == 200 {
			require.Same(t, reader, response.Body)
		}
		_, err := response.Body.Read(make([]byte, 1))
		require.ErrorIs(t, err, failure)
		require.NoError(t, response.Body.Close())
		require.Len(t, lease.account.state.Scopes[0].Cookies, 1)
	}
}

func TestOpenAICPSCookieHeaderChallengeAndDuplicateCompletion(t *testing.T) {
	store, account := newOpenAICPSCookieStore(), cpsCookieAccount(910006)
	lease := store.apply(account, cpsCookieRequest(t, chatgptCodexURL), "proxy", false)
	response := &http.Response{StatusCode: 403, Header: http.Header{"Cf-Mitigated": {"challenge"}, "Set-Cookie": {"cf_clearance=new; Secure; Path=/"}}, Body: &cpsCookieReadSpy{err: io.EOF}}
	CompleteOpenAICPSCookieResponse(context.Background(), lease, response)
	CompleteOpenAICPSCookieResponse(context.Background(), lease, response)
	require.Equal(t, 1, lease.account.state.Scopes[0].recovery.challenges)
	require.Zero(t, response.Body.(*cpsCookieReadSpy).reads)
	require.Zero(t, lease.account.active)
}

func TestOpenAICPSCookieLateResponseCannotUndoChallengeRecovery(t *testing.T) {
	store, account := newOpenAICPSCookieStore(), cpsCookieAccount(910007)
	first := store.apply(account, cpsCookieRequest(t, chatgptCodexURL), "proxy", false)
	defer first.release()
	late := store.apply(account, cpsCookieRequest(t, chatgptCodexURL), "proxy", false)
	defer late.release()
	first.observe(http.Header{"Set-Cookie": {"cf_clearance=old; Secure; Path=/"}})
	first.observeCookieOutcome(404, nil, nil, true, time.Now())
	changed, _ := late.observe(http.Header{"Set-Cookie": {"cf_clearance=stale; Secure; Path=/"}})
	require.False(t, changed)
	late.observeCookieOutcome(403, nil, []byte("cf_chl"), true, time.Now())
	require.Empty(t, first.account.state.Scopes[0].Cookies)
	require.Zero(t, first.account.state.Scopes[0].recovery.challenges)
}

func TestOpenAICPSCookieRetryAfterParsingAndClamp(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	require.Equal(t, 30*time.Second, openAICPSCookieRetryAfter("30", now))
	require.Equal(t, time.Minute, openAICPSCookieRetryAfter(now.Add(time.Minute).Format(http.TimeFormat), now))
	require.Equal(t, 400*24*time.Hour, openAICPSCookieRetryAfter("9223372036854775807", now))
	for _, invalid := range []string{"", "-1", "bad", now.Add(-time.Second).Format(http.TimeFormat)} {
		require.Zero(t, openAICPSCookieRetryAfter(invalid, now))
	}
}

func TestOpenAICPSCookieRecoveryPersistsAsynchronousBoundedPatch(t *testing.T) {
	store, account, repo := newOpenAICPSCookieStore(), cpsCookieAccount(910008), &cpsCookieMemoryRepository{}
	lease := store.apply(account, cpsCookieRequest(t, chatgptCodexURL), "proxy", false)
	lease.repo = repo
	lease.observe(http.Header{"Set-Cookie": {"cf_clearance=old; Secure; Path=/"}})
	response := &http.Response{StatusCode: 404, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(""))}
	CompleteOpenAICPSCookieResponse(context.Background(), lease, response)
	_, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())
	require.Eventually(t, func() bool {
		repo.mu.Lock()
		defer repo.mu.Unlock()
		return repo.writes == 1
	}, time.Second, time.Millisecond)
	repo.mu.Lock()
	defer repo.mu.Unlock()
	encoded, err := json.Marshal(repo.state[OpenAICPSCookieStateExtraKey])
	require.NoError(t, err)
	var state openAICPSCookieState
	require.NoError(t, json.Unmarshal(encoded, &state))
	require.Empty(t, state.Scopes[0].Cookies)
	require.NotContains(t, string(encoded), "challenges")
	require.NotContains(t, string(encoded), "epoch")
}

func TestOpenAICPSCookieRecoveryRejectsReplacedIdentity(t *testing.T) {
	store, account := newOpenAICPSCookieStore(), cpsCookieAccount(910009)
	old := store.apply(account, cpsCookieRequest(t, chatgptCodexURL), "proxy", false)
	defer old.release()
	account.Credentials["chatgpt_user_id"] = "replacement"
	current := store.apply(account, cpsCookieRequest(t, chatgptCodexURL), "proxy", false)
	defer current.release()
	current.observe(http.Header{"Set-Cookie": {"cf_clearance=current; Secure; Path=/"}})
	old.observeCookieOutcome(404, nil, nil, true, time.Now())
	require.Len(t, current.account.state.Scopes[0].Cookies, 1)
	require.Equal(t, "current", current.account.state.Scopes[0].Cookies[0].Value)
}

func TestOpenAICPSCookieIdentityRoundTripRejectsOriginalInFlightLease(t *testing.T) {
	store, account, repo := newOpenAICPSCookieStore(), cpsCookieAccount(910010), &cpsCookieMemoryRepository{}
	old := store.apply(account, cpsCookieRequest(t, chatgptCodexURL), "proxy", false)
	defer old.release()
	account.Credentials["chatgpt_user_id"] = "replacement"
	replacement := store.apply(account, cpsCookieRequest(t, chatgptCodexURL), "proxy", false)
	defer replacement.release()
	account.Credentials["chatgpt_user_id"] = "user"
	current := store.apply(account, cpsCookieRequest(t, chatgptCodexURL), "proxy", false)
	defer current.release()
	current.observe(http.Header{"Set-Cookie": {"cf_clearance=current; Secure; Path=/"}})
	changed, _ := old.observe(http.Header{"Set-Cookie": {"cf_clearance=stale; Secure; Path=/"}})
	require.False(t, changed)
	old.observeCookieOutcome(404, nil, nil, true, time.Now())
	require.False(t, old.ClearOpenAICPSCookies())
	require.NoError(t, old.persist(context.Background(), repo))
	require.Zero(t, repo.writes)
	require.Len(t, current.account.state.Scopes[0].Cookies, 1)
	require.Equal(t, "current", current.account.state.Scopes[0].Cookies[0].Value)
	require.NoError(t, current.persist(context.Background(), repo))
	require.Equal(t, 1, repo.writes)
}
