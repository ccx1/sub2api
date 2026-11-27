package handler

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/service"
	coderws "github.com/coder/websocket"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// Only the final network destination is replaced for OAuth's fixed endpoint.
// Admission, request construction, identity projection, WS framing and the real
// HTTP transport still run. The adapter fails closed for every other host.
type issue600LocalTransport struct {
	target    *url.URL
	transport http.RoundTripper
}

func (u issue600LocalTransport) local(req *http.Request) (*http.Request, error) {
	if req.URL.Host != "chatgpt.com" && req.URL.Host != u.target.Host {
		return nil, fmt.Errorf("unexpected fixture destination %s", req.URL.Host)
	}
	cloned := req.Clone(req.Context())
	cloned.URL.Scheme = u.target.Scheme
	cloned.URL.Host = u.target.Host
	cloned.Host = u.target.Host
	return cloned, nil
}
func (u issue600LocalTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// The test client also uses http.DefaultClient for its downstream handshake.
	// Loopback requests keep their own destination; only the fixed OAuth host
	// needs redirecting into the synthetic upstream.
	if host := req.URL.Hostname(); host == "127.0.0.1" || host == "::1" || host == "localhost" {
		return u.transport.RoundTrip(req)
	}
	local, err := u.local(req)
	if err != nil {
		return nil, err
	}
	return u.transport.RoundTrip(local)
}

type issue600LocalHTTPUpstream struct {
	service.HTTPUpstream
	route issue600LocalTransport
}

func (u issue600LocalHTTPUpstream) Do(req *http.Request, proxy string, id int64, concurrency int) (*http.Response, error) {
	local, err := u.route.local(req)
	if err != nil {
		return nil, err
	}
	return u.HTTPUpstream.Do(local, proxy, id, concurrency)
}
func (u issue600LocalHTTPUpstream) DoWithTLS(req *http.Request, proxy string, id int64, concurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, proxy, id, concurrency)
}

type issue600SwitchRepo struct {
	*openAIWSFailoverHandlerAccountRepoStub
}

// Snapshot writes are irrelevant to the fixed account fixture. Quota cooldown
// still uses the existing SetRateLimited stub and production runtime blocker.
func (r *issue600SwitchRepo) UpdateExtra(context.Context, int64, map[string]any) error { return nil }

type issue600FixtureOptions struct {
	moderationSettings map[string]string
	modelMapping       map[string]string
	switchAccount      bool
	switchAfterTurns   int
	disableCyber       bool
}

type issue600Upstream struct {
	mu              sync.Mutex
	frames          [][]byte
	headers         []http.Header
	rejectedHeaders []http.Header
	rejectedBodies  [][]byte
}

func (u *issue600Upstream) record(r *http.Request, body []byte) int {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.frames = append(u.frames, append([]byte(nil), body...))
	u.headers = append(u.headers, r.Header.Clone())
	return len(u.frames)
}
func (u *issue600Upstream) snapshot() ([][]byte, []http.Header) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([][]byte(nil), u.frames...), append([]http.Header(nil), u.headers...)
}

func (u *issue600Upstream) rejectedSnapshot() ([]http.Header, [][]byte) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]http.Header(nil), u.rejectedHeaders...), append([][]byte(nil), u.rejectedBodies...)
}

// The HTTP request builder deliberately omits thread-id. WS handshakes carry
// its projected value. Assert each actual transport policy explicitly.
func issue600ProjectedHeader(t *testing.T, mode string, header http.Header, projected string) {
	t.Helper()
	if mode == service.OpenAIWSIngressModeHTTPBridge {
		require.Empty(t, header.Get("thread-id"), "HTTP bridge must keep the existing thread-header allowlist")
	} else {
		require.Equal(t, projected, header.Get("thread-id"), "outbound header/body projection must agree")
	}
}

func issue600Thread(body []byte) string {
	if v := gjson.GetBytes(body, "client_metadata.thread_id").String(); v != "" {
		return v
	}
	return gjson.GetBytes(body, "response.client_metadata.thread_id").String()
}
func newIssue600NetworkHarness(t *testing.T, mode, namespace string, strict bool, headers http.Header, options ...issue600FixtureOptions) (*openAIWSPassthroughHandlerHarness, *issue600Upstream) {
	t.Helper()
	observed := &issue600Upstream{}
	opts := issue600FixtureOptions{}
	if len(options) > 0 {
		opts = options[0]
	}
	failover := opts.switchAccount || opts.switchAfterTurns > 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		observed.mu.Lock()
		completedGenerations := len(observed.frames)
		observed.mu.Unlock()
		if failover && completedGenerations >= opts.switchAfterTurns && r.Header.Get("Authorization") == "Bearer fixture-account-a" {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
				return
			}
			observed.mu.Lock()
			observed.rejectedHeaders = append(observed.rejectedHeaders, r.Header.Clone())
			observed.rejectedBodies = append(observed.rejectedBodies, body)
			observed.mu.Unlock()
			// A pre-generation refusal is safe for the existing account failover.
			w.Header().Set("Retry-After", "60")
			w.Header().Set("x-codex-primary-used-percent", "100")
			w.Header().Set("x-codex-primary-reset-after-seconds", "60")
			w.Header().Set("x-codex-primary-window-minutes", "300")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"error":{"code":"rate_limit_exceeded","message":"fixture pre-generation refusal"}}`)
			return
		}
		completed := func(n int) []byte {
			return []byte(fmt.Sprintf(`{"type":"response.completed","response":{"id":"resp_issue600_%d","model":"gpt-5.1","status":"completed","output":[],"usage":{"input_tokens":2,"output_tokens":1}}}`, n))
		}
		if mode == service.OpenAIWSIngressModeHTTPBridge {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
				return
			}
			n := observed.record(r, body)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprintf(w, "data: %s\n\n", completed(n))
			return
		}
		conn, err := coderws.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.CloseNow() }()
		for {
			ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
			_, body, err := conn.Read(ctx)
			cancel()
			if err != nil {
				return
			}
			n := observed.record(r, body)
			ctx, cancel = context.WithTimeout(r.Context(), 5*time.Second)
			err = conn.Write(ctx, coderws.MessageText, completed(n))
			cancel()
			if err != nil {
				return
			}
		}
	}))
	t.Cleanup(upstream.Close)
	target, err := url.Parse(upstream.URL)
	require.NoError(t, err)
	transport, ok := http.DefaultTransport.(*http.Transport)
	require.True(t, ok, "fixture requires the standard HTTP transport")
	transport = transport.Clone()
	t.Cleanup(transport.CloseIdleConnections)
	route := issue600LocalTransport{target: target, transport: transport}
	oldClient := http.DefaultClient
	http.DefaultClient = &http.Client{Transport: route}
	t.Cleanup(func() { http.DefaultClient = oldClient })
	settings := map[string]string{service.SettingKeyCyberSessionIdentityStrictEnabled: strconv.FormatBool(strict)}
	for key, value := range opts.moderationSettings {
		settings[key] = value
	}
	if opts.disableCyber {
		settings[service.SettingKeyCyberSessionBlockEnabled] = "false"
	}
	var gatewayCache service.GatewayCache
	h := newOpenAIWSPassthroughHandlerHarnessWithKey(t, upstream.URL, headers, settings, gatewayCache, func(key *service.APIKey) { key.ModelMapping = opts.modelMapping }, func(a *service.Account, cfg *config.Config, up *service.HTTPUpstream, repo *service.AccountRepository) {
		a.Extra["codex_fingerprint_mode"] = "off"
		a.Extra["openai_apikey_responses_websockets_v2_mode"] = mode
		if namespace != "none" {
			a.Type = service.AccountTypeOAuth
			a.Credentials["access_token"] = "fixture-access-token"
			a.Credentials["chatgpt_account_id"] = "fixture-upstream-account-" + namespace
			a.Extra["openai_oauth_responses_websockets_v2_enabled"] = true
			a.Extra["openai_oauth_responses_websockets_v2_mode"] = mode
			cfg.Gateway.OpenAIWS.OAuthEnabled = true

		}
		cfg.Gateway.OpenAIWS.ModeRouterV2Enabled = mode != "legacy"
		*up = issue600LocalHTTPUpstream{HTTPUpstream: &nativeImageRouteUpstream{target: target, client: upstream.Client()}, route: route}
		if failover {
			cfg.Gateway.MaxAccountSwitches = 2
			a.Priority = 2
			a.Credentials["access_token"] = "fixture-account-b"
			first := *a
			first.ID = a.ID + 1
			first.Priority = 1
			first.Credentials = map[string]any{"access_token": "fixture-account-a", "chatgpt_account_id": "fixture-other-account"}

			*repo = &issue600SwitchRepo{&openAIWSFailoverHandlerAccountRepoStub{accounts: []service.Account{first, *a}}}
		}
	})
	return h, observed
}
func issue600Send(t *testing.T, h *openAIWSPassthroughHandlerHarness, payload string, turn int, rejected bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, h.clientConn.Write(ctx, coderws.MessageText, []byte(payload)))
	for {
		_, event, err := h.clientConn.Read(ctx)
		if rejected {
			if err != nil {
				require.Equal(t, coderws.StatusPolicyViolation, coderws.CloseStatus(err))
				return
			}
			require.Equal(t, "error", gjson.GetBytes(event, "type").String(), "rejected turn must have no response generation: %s", event)
			require.Contains(t, []string{"cyber_session_identity_conflict", "cyber_session_identity_invalid", "cyber_session_identity_required"}, gjson.GetBytes(event, "error.code").String())
			_, _, err = h.clientConn.Read(ctx)
			require.Equal(t, coderws.StatusPolicyViolation, coderws.CloseStatus(err))
			return
		}
		require.NoError(t, err, "stable original client identity must admit turn %d", turn)
		require.NotEqual(t, "error", gjson.GetBytes(event, "type").String(), "stable original client identity must admit turn %d: %s", turn, event)
		if gjson.GetBytes(event, "type").String() == "response.completed" {
			return
		}
	}
}
func issue600Finish(t *testing.T, h *openAIWSPassthroughHandlerHarness, headers http.Header) {
	t.Helper()
	_ = h.clientConn.CloseNow()
	select {
	case <-h.handlerDone:
	case <-time.After(5 * time.Second):
		t.Fatal("handler did not release connection")
	}
	select {
	case final := <-h.finalHeaders:
		for key, values := range headers {
			require.Equal(t, values, final.Values(key), "original upgrade header %s must stay untouched", key)
		}
		require.Equal(t, headers.Get("thread-id"), final.Get("thread-id"))
		require.Equal(t, headers.Get("session_id"), final.Get("session_id"))
	default:
		t.Fatal("original upgrade headers were not captured")
	}
}
