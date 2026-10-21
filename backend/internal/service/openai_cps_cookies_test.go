package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func cpsCookieAccount(id int64) *Account {
	return &Account{ID: id, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Extra: map[string]any{OpenAICPSEnabledExtraKey: true}, Credentials: map[string]any{"chatgpt_account_id": "workspace", "chatgpt_user_id": "user"}}
}

func cpsCookieRequest(t *testing.T, target string) *http.Request {
	t.Helper()
	request, err := http.NewRequest(http.MethodPost, target, nil)
	require.NoError(t, err)
	request.Header.Set("User-Agent", "codex-test")
	request.Header.Set("ChatGPT-Account-Id", "workspace")
	return request
}

type cpsCookieMemoryRepository struct {
	mu      sync.Mutex
	state   map[string]any
	writes  int
	account int64
	fail    bool
}

type cpsCookieCurrentRepository struct {
	*cpsCookieMemoryRepository
	current *Account
}

func (r *cpsCookieCurrentRepository) GetByID(context.Context, int64) (*Account, error) {
	return r.current, nil
}

func (r *cpsCookieMemoryRepository) UpdateExtra(ctx context.Context, id int64, patch map[string]any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.fail {
		return errors.New("transient storage failure")
	}
	if _, deadline := ctx.Deadline(); !deadline {
		return errors.New("missing persistence deadline")
	}
	encoded, _ := json.Marshal(patch)
	_ = json.Unmarshal(encoded, &r.state)
	r.writes++
	r.account = id
	return nil
}
func TestOpenAICPSCookieLifecycleCaptureReplayDeleteAndRestore(t *testing.T) {
	account, store, repo := cpsCookieAccount(42), newOpenAICPSCookieStore(), &cpsCookieMemoryRepository{}
	request := cpsCookieRequest(t, chatgptCodexURL)
	lease := store.apply(account, request, "http://proxy-a", false)
	require.NotNil(t, lease)
	changed, rejected := lease.observe(http.Header{"Set-Cookie": {"cf_clearance=first; Secure; HttpOnly; Path=/; Max-Age=3600", "oai-did=device; Secure; Path=/backend-api"}})
	require.True(t, changed)
	require.Zero(t, rejected)
	require.NoError(t, lease.persist(context.Background(), repo))
	lease.release()
	require.Equal(t, int64(42), repo.account)
	require.Equal(t, 1, repo.writes)
	require.Len(t, repo.state, 1)
	account.Extra[OpenAICPSCookieStateExtraKey] = repo.state[OpenAICPSCookieStateExtraKey]
	restored := newOpenAICPSCookieStore()
	next := cpsCookieRequest(t, chatgptCodexURL+"/compact")
	second := restored.apply(account, next, "http://proxy-a", false)
	defer second.release()
	require.Equal(t, "oai-did=device; cf_clearance=first", next.Header.Get("Cookie"))
	changed, rejected = second.observe(http.Header{"Set-Cookie": {"cf_clearance=; Secure; Path=/; Max-Age=0"}})
	require.True(t, changed)
	require.Zero(t, rejected)
	after := cpsCookieRequest(t, chatgptCodexURL)
	third := restored.apply(account, after, "http://proxy-a", false)
	defer third.release()
	require.Equal(t, "oai-did=device", after.Header.Get("Cookie"))
}

func TestOpenAICPSCookieIsolationAndBorrowedCookieProtection(t *testing.T) {
	store, account := newOpenAICPSCookieStore(), cpsCookieAccount(1)
	account.Credentials["cookie"] = "cf_clearance=seed; __oailb=borrowed-secret; arbitrary=drop"
	request := cpsCookieRequest(t, chatgptCodexURL)
	first := store.apply(account, request, "proxy-a", false)
	defer first.release()
	require.Equal(t, "cf_clearance=seed", request.Header.Get("Cookie"))
	first.observe(http.Header{"Set-Cookie": {"cf_clearance=old-runtime; Secure; Path=/"}})
	for _, tc := range []struct {
		name    string
		account *Account
		egress  string
		mutate  func(*http.Request)
	}{
		{"egress", account, "proxy-b", nil},
		{"account", cpsCookieAccount(2), "proxy-a", nil},
		{"identity", account, "proxy-a", func(r *http.Request) { r.Header.Set("User-Agent", "different-profile") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next := cpsCookieRequest(t, chatgptCodexURL)
			if tc.mutate != nil {
				tc.mutate(next)
			}
			lease := store.apply(tc.account, next, tc.egress, false)
			defer lease.release()
			if tc.name == "identity" {
				// Explicit legacy account seed belongs to the changed profile;
				// old runtime cookies must not follow that profile change.
				require.NotContains(t, next.Header.Get("Cookie"), "old-runtime")
				require.Equal(t, "cf_clearance=seed", next.Header.Get("Cookie"))
			} else {
				require.Empty(t, next.Header.Get("Cookie"))
			}
		})
	}
	borrowed := cpsCookieRequest(t, chatgptCodexURL)
	borrowed.Header.Set("Cookie", "__oailb=borrowed-secret")
	require.Nil(t, store.apply(account, borrowed, "borrowed-proxy", true))
	require.Equal(t, "__oailb=borrowed-secret", borrowed.Header.Get("Cookie"))
}

func TestOpenAICPSCookiePolicyRejectsWrongOriginScopeAndMalformedValues(t *testing.T) {
	now := time.Now()
	origin, _ := url.Parse(chatgptCodexURL)
	for _, header := range []string{
		"unknown=secret; Secure; Path=/",
		"cf_clearance=secret; Secure; Domain=evil.com; Path=/",
		"cf_clearance=secret; Secure; Domain=openai.com; Path=/",
		"cf_clearance=secret; Secure; Domain=com; Path=/",
		"__Secure-next-auth.session-token=secret; Path=/",
		"cf_clearance=secret; Secure; Path=relative",
		"cf_clearance=has space; Secure; Path=/",
		"cf_clearance=secret\r\nX-Injected: true",
	} {
		t.Run(header, func(t *testing.T) {
			_, valid, _ := openAICPSCookieParse(origin, header, now)
			require.False(t, valid)
		})
	}
	for _, target := range []string{"http://chatgpt.com/backend-api/codex/responses", "https://chatgpt.com.evil.com/responses", "https://user:password@chatgpt.com/responses"} {
		parsed, err := url.Parse(target)
		require.NoError(t, err)
		require.False(t, openAICPSCookieOriginAllowed(parsed))
	}
	cookie, valid, _ := openAICPSCookieParse(origin, "cf_clearance=value; Secure; Domain=.chatgpt.com; Path=/backend-api", now)
	require.True(t, valid)
	target, _ := url.Parse("wss://chatgpt.com/backend-api/codex/responses")
	require.True(t, openAICPSCookieMayReplay(cookie, target))
	target.Path = "/backend-apix"
	require.False(t, openAICPSCookieMayReplay(cookie, target))
}

func TestOpenAICPSCookieExpiryMaxAgeOverridesExpires(t *testing.T) {
	now := time.Date(2026, 10, 11, 0, 0, 0, 0, time.UTC)
	origin, _ := url.Parse(chatgptCodexURL)
	for _, tc := range []struct {
		header string
		delete bool
	}{
		{"cf_clearance=value; Secure; Expires=Fri, 01 Jan 2021 00:00:00 GMT; Max-Age=60", false},
		{"cf_clearance=value; Secure; Expires=Fri, 01 Jan 2038 00:00:00 GMT; Max-Age=0", true},
		{"cf_clearance=value; Secure; Expires=Fri, 01 Jan 2021 00:00:00 GMT", true},
		{"cf_clearance=value; Secure", false},
	} {
		cookie, valid, remove := openAICPSCookieParse(origin, tc.header, now)
		require.True(t, valid)
		require.Equal(t, tc.delete, remove)
		if strings.Contains(tc.header, "Max-Age=60") {
			require.Equal(t, now.Add(time.Minute), cookie.ExpiresAt)
			require.False(t, openAICPSCookieValid(cookie, now.Add(time.Minute)))
		}
	}
}

func TestOpenAICPSCookiePersistenceFailureCanRetryAndStaleLeaseCannotWrite(t *testing.T) {
	store, account, repo := newOpenAICPSCookieStore(), cpsCookieAccount(1), &cpsCookieMemoryRepository{fail: true}
	first := store.apply(account, cpsCookieRequest(t, chatgptCodexURL), "proxy", false)
	defer first.release()
	first.observe(http.Header{"Set-Cookie": {"cf_clearance=first; Secure; Path=/"}})
	require.Error(t, first.persist(context.Background(), repo))
	repo.fail = false
	require.NoError(t, first.persist(context.Background(), repo))
	require.Equal(t, 1, repo.writes)
	account.Credentials["chatgpt_user_id"] = "different-user"
	second := store.apply(account, cpsCookieRequest(t, chatgptCodexURL), "proxy", false)
	defer second.release()
	changed, _ := first.observe(http.Header{"Set-Cookie": {"cf_clearance=stale; Secure; Path=/"}})
	require.False(t, changed)
	require.NoError(t, first.persist(context.Background(), repo))
	require.Equal(t, 1, repo.writes)
}

func TestOpenAICPSCookieBoundedHeadersAndRedactedFormatting(t *testing.T) {
	store, account := newOpenAICPSCookieStore(), cpsCookieAccount(1)
	lease := store.apply(account, cpsCookieRequest(t, chatgptCodexURL), "proxy", false)
	defer lease.release()
	values := make([]string, openAICPSCookieCountLimit+1)
	for i := range values {
		values[i] = "cf_clearance=secret; Secure; Path=/"
	}
	changed, rejected := lease.observe(http.Header{"Set-Cookie": values})
	require.False(t, changed)
	require.Len(t, values, rejected)
	changed, rejected = lease.observe(http.Header{"Set-Cookie": {"cf_clearance=" + strings.Repeat("x", openAICPSCookieHeaderLimit) + "; Secure"}})
	require.False(t, changed)
	require.Equal(t, 1, rejected)
	cookie := openAICPSCookie{Name: "cf_clearance", Value: "never-log-this-secret", Domain: "chatgpt.com", Path: "/"}
	for _, format := range []string{"%v", "%+v", "%#v"} {
		require.NotContains(t, fmt.Sprintf(format, cookie), cookie.Value)
	}
}

func TestOpenAICPSCookieConcurrentResponsesMergeWithoutLosingScopes(t *testing.T) {
	account, store, repo := cpsCookieAccount(1), newOpenAICPSCookieStore(), &cpsCookieMemoryRepository{}
	var wait sync.WaitGroup
	for index, name := range []string{"cf_clearance", "oai-did", "__cf_bm", "_cfuvid"} {
		lease := store.apply(account, cpsCookieRequest(t, chatgptCodexURL), fmt.Sprintf("proxy-%d", index), false)
		require.NotNil(t, lease)
		wait.Add(1)
		go func() {
			defer wait.Done()
			defer lease.release()
			lease.observe(http.Header{"Set-Cookie": {name + "=secret; Secure; Path=/"}})
			require.NoError(t, lease.persist(context.Background(), repo))
		}()
	}
	wait.Wait()
	stateBytes, err := json.Marshal(repo.state[OpenAICPSCookieStateExtraKey])
	require.NoError(t, err)
	var state openAICPSCookieState
	require.NoError(t, json.Unmarshal(stateBytes, &state))
	require.Len(t, state.Scopes, 4)
	for _, scope := range state.Scopes {
		require.Len(t, scope.Cookies, 1)
	}
}

func TestOpenAICPSCookieScopeEvictionNeverEvictsActiveRequest(t *testing.T) {
	store, account := newOpenAICPSCookieStore(), cpsCookieAccount(1)
	active := store.apply(account, cpsCookieRequest(t, chatgptCodexURL), "keep-active", false)
	defer active.release()
	active.observe(http.Header{"Set-Cookie": {"cf_clearance=keep; Secure; Path=/"}})
	for index := 0; index < openAICPSCookieScopesLimit+3; index++ {
		lease := store.apply(account, cpsCookieRequest(t, chatgptCodexURL), fmt.Sprintf("rotate-%d", index), false)
		require.NotNil(t, lease)
		lease.observe(http.Header{"Set-Cookie": {"cf_clearance=rotated; Secure; Path=/"}})
		lease.release()
	}
	next := cpsCookieRequest(t, chatgptCodexURL)
	lease := store.apply(account, next, "keep-active", false)
	defer lease.release()
	require.Equal(t, "cf_clearance=keep", next.Header.Get("Cookie"))
	require.Len(t, active.account.state.Scopes, openAICPSCookieScopesLimit)
}

func TestOpenAICPSCookieRecoveryAndForeignSnapshot(t *testing.T) {
	store, account, repo := newOpenAICPSCookieStore(), cpsCookieAccount(1), &cpsCookieMemoryRepository{}
	lease := store.apply(account, cpsCookieRequest(t, chatgptCodexURL), "proxy", false)
	defer lease.release()
	lease.observe(http.Header{"Set-Cookie": {"cf_clearance=secret; Secure; Path=/"}})
	require.True(t, lease.ExpireOpenAICPSCookiesAt(time.Now().Add(-time.Second)))
	next := cpsCookieRequest(t, chatgptCodexURL)
	second := store.apply(account, next, "proxy", false)
	defer second.release()
	require.Empty(t, next.Header.Get("Cookie"))
	second.observe(http.Header{"Set-Cookie": {"cf_clearance=valid; Secure; Path=/"}})
	require.NoError(t, second.persist(context.Background(), repo))
	foreign := cpsCookieAccount(2)
	foreign.Extra[OpenAICPSCookieStateExtraKey] = repo.state[OpenAICPSCookieStateExtraKey]
	request := cpsCookieRequest(t, chatgptCodexURL)
	third := newOpenAICPSCookieStore().apply(foreign, request, "proxy", false)
	defer third.release()
	require.Empty(t, request.Header.Get("Cookie"))
	require.True(t, second.ClearOpenAICPSCookies())
}

func TestOpenAICPSCookiePersistenceRechecksCurrentAccount(t *testing.T) {
	account, store := cpsCookieAccount(1), newOpenAICPSCookieStore()
	lease := store.apply(account, cpsCookieRequest(t, chatgptCodexURL), "proxy", false)
	defer lease.release()
	lease.observe(http.Header{"Set-Cookie": {"cf_clearance=secret; Secure; Path=/"}})
	current := cpsCookieAccount(1)
	current.Credentials["chatgpt_user_id"] = "replacement-user"
	repo := &cpsCookieCurrentRepository{cpsCookieMemoryRepository: &cpsCookieMemoryRepository{}, current: current}
	require.NoError(t, lease.persist(context.Background(), repo))
	require.Zero(t, repo.writes)
	repo.current = account
	require.NoError(t, lease.persist(context.Background(), repo))
	require.Equal(t, 1, repo.writes)
}
