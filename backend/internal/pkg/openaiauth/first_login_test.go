package openaiauth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestLoginContextRequiresWorkspaceUnlessFirstLogin(t *testing.T) {
	_, err := LoginContext(context.Background(), LoginInput{ProxyURL: ":invalid"})
	if err == nil || err.Error() != "original workspace is missing" {
		t.Fatalf("relogin error = %v, want missing original workspace", err)
	}
	_, err = LoginContext(context.Background(), LoginInput{AllowNewWorkspace: true, ProxyURL: ":invalid"})
	if err == nil || !strings.Contains(err.Error(), "invalid proxy url") {
		t.Fatalf("first login did not reach transport initialization: %v", err)
	}
}

func TestFirstLoginAuthorizeURL(t *testing.T) {
	for _, workspace := range []string{"", "original-workspace"} {
		u, err := url.Parse(authorizeURL(workspace, "test-state", "test-verifier"))
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		if q.Has("allowed_workspace_id") != (workspace != "") || q.Get("allowed_workspace_id") != workspace {
			t.Fatalf("workspace binding = %v for %q", q["allowed_workspace_id"], workspace)
		}
		if q.Get("state") != "test-state" || q.Get("code_challenge") != pkceChallenge("test-verifier") || q.Get("code_challenge_method") != "S256" {
			t.Fatal("first login lost state or PKCE")
		}
	}
}

func TestFirstLoginWorkspaceSelection(t *testing.T) {
	cases := []struct {
		name, payload, want, code string
	}{
		{"unique", `{"workspaces":[{"id":"ws-one"}]}`, "ws-one", ""},
		{"nested session", `{"oai-client-auth-session":{"workspaces":[{"id":"ws-one"}]}}`, "ws-one", ""},
		{"data payload", `{"data":{"workspaces":[{"id":"ws-one"}]}}`, "ws-one", ""},
		{"page payload", `{"page":{"payload":{"workspaces":[{"workspace_id":"ws-one"}]}}}`, "ws-one", ""},
		{"default flag", `{"workspaces":[{"id":"ws-one"},{"id":"ws-two","is_default":true}]}`, "ws-two", ""},
		{"default id", `{"workspaces":[{"id":"ws-one"},{"id":"ws-two"}],"default_workspace_id":"ws-two"}`, "ws-two", ""},
		{"ambiguous", `{"workspaces":[{"id":"ws-one"},{"id":"ws-two"}]}`, "", "workspace_selection_required"},
		{"multiple defaults", `{"workspaces":[{"id":"ws-one","is_default":true},{"id":"ws-two","is_default":true}]}`, "", "workspace_selection_required"},
		{"conflicting defaults", `{"workspaces":[{"id":"ws-one","is_default":true},{"id":"ws-two"}],"default_workspace_id":"ws-two"}`, "", "workspace_selection_required"},
		{"empty", `{"workspaces":[]}`, "", "workspace_selection_required"},
		{"invalid item", `{"workspaces":[false]}`, "", "invalid_auth_session"},
		{"invalid id", `{"workspaces":[{"id":"bad/id"}]}`, "", "invalid_auth_session"},
		{"conflicting id", `{"workspaces":[{"id":"ws-one","workspace_id":"ws-two"}]}`, "", "invalid_auth_session"},
		{"wrong id type", `{"workspaces":[{"id":1,"workspace_id":"ws-one"}]}`, "", "invalid_auth_session"},
		{"wrong default type", `{"workspaces":[{"id":"ws-one","is_default":"true"}]}`, "", "invalid_auth_session"},
		{"unknown default", `{"workspaces":[{"id":"ws-one"}],"default_workspace_id":"ws-other"}`, "", "invalid_auth_session"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var data map[string]any
			if err := json.Unmarshal([]byte(tc.payload), &data); err != nil {
				t.Fatal(err)
			}
			got, err := firstLoginWorkspace(data, "")
			assertFirstLoginWorkspace(t, got, err, tc.want, tc.code)
			if tc.name == "data payload" || tc.name == "page payload" {
				return
			}
			got, err = firstLoginWorkspace(nil, firstLoginSession(tc.payload))
			assertFirstLoginWorkspace(t, got, err, tc.want, tc.code)
		})
	}
}

func TestFirstLoginRejectsMalformedSession(t *testing.T) {
	for _, session := range []string{"not-base64!", "%zz", firstLoginSession(`[]`), firstLoginSession(`null`), strings.Repeat("a", (32<<10)+1)} {
		workspace, err := firstLoginWorkspace(nil, session)
		assertFirstLoginWorkspace(t, workspace, err, "", "invalid_auth_session")
	}
	workspace, err := firstLoginWorkspace(nil, firstLoginSession(`{}`))
	assertFirstLoginWorkspace(t, workspace, err, "", "workspace_selection_required")
	workspace, err = firstLoginWorkspace(nil, "")
	assertFirstLoginWorkspace(t, workspace, err, "", "workspace_selection_required")
}

func TestFirstLoginCookieAcceptsPaddingAndEscaping(t *testing.T) {
	raw := `{"workspaces":[{"id":"ws-one"}]}`
	for _, session := range []string{base64.URLEncoding.EncodeToString([]byte(raw)) + ".signature", url.PathEscape(firstLoginSession(raw)), `"` + firstLoginSession(raw) + `"`} {
		workspace, err := firstLoginWorkspace(nil, session)
		assertFirstLoginWorkspace(t, workspace, err, "ws-one", "")
	}
}

func TestFirstLoginCompletesWorkspaceAndTokenExchange(t *testing.T) {
	tr := firstLoginTransport(t, `{"workspaces":[{"id":"new-workspace"}]}`, "new-workspace", nil)
	result, err := login(tr, "test@example.com", "test-password", "JBSWY3DPEHPK3PXP", "", "test-state", "test-verifier")
	if err != nil || result == nil || result.AccessToken != "test-access" || result.RefreshToken != "test-refresh" {
		t.Fatalf("first login result = %+v, err = %v", result, err)
	}
}

func TestReloginKeepsOriginalWorkspace(t *testing.T) {
	tr := firstLoginTransport(t, `{"workspaces":[{"id":"another-workspace"}]}`, "original-workspace", nil)
	result, err := login(tr, "test@example.com", "test-password", "JBSWY3DPEHPK3PXP", "original-workspace", "test-state", "test-verifier")
	if err != nil || result == nil {
		t.Fatalf("relogin lost original workspace: %v", err)
	}
}

func TestFirstLoginDoesNotSelectAmbiguousWorkspace(t *testing.T) {
	tr := firstLoginTransport(t, `{"workspaces":[{"id":"ws-one"},{"id":"ws-two"}]}`, "", nil)
	result, err := login(tr, "test@example.com", "test-password", "JBSWY3DPEHPK3PXP", "", "test-state", "test-verifier")
	if result != nil {
		t.Fatal("ambiguous first login returned credentials")
	}
	assertFirstLoginWorkspace(t, "", err, "", "workspace_selection_required")
}

func TestFirstLoginPreservesCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tr := firstLoginTransport(t, `{"workspaces":[{"id":"new-workspace"}]}`, "new-workspace", cancel)
	tr.ctx = ctx
	result, err := login(tr, "test@example.com", "test-password", "JBSWY3DPEHPK3PXP", "", "test-state", "test-verifier")
	if result != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled first login = %+v, err = %v", result, err)
	}
}

func TestFirstLoginRejectsWrongOAuthState(t *testing.T) {
	tr := firstLoginTransport(t, "", "", nil)
	tr.client.Transport = contextRoundTripper(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusFound, Request: req, Body: io.NopCloser(strings.NewReader("")),
			Header: http.Header{"Location": {oauthCallback + "?code=test-code&state=wrong-state"}}}, nil
	})
	result, err := login(tr, "test@example.com", "test-password", "JBSWY3DPEHPK3PXP", "", "test-state", "test-verifier")
	if result != nil {
		t.Fatal("wrong OAuth state returned credentials")
	}
	assertFirstLoginWorkspace(t, "", err, "", "oauth_state_mismatch")
}

func TestAuthSessionCookieUsesAuthOrigin(t *testing.T) {
	jar, _ := cookiejar.New(nil)
	sentinel, _ := url.Parse("https://sentinel.openai.com/")
	auth, _ := url.Parse(authOrigin + "/")
	jar.SetCookies(sentinel, []*http.Cookie{{Name: "oai-client-auth-session", Value: "wrong-session", Path: "/"}})
	tr := &transport{client: &http.Client{Jar: jar}}
	if session := authSessionCookie(tr); session != "" {
		t.Fatal("auth session trusted a different origin")
	}
	jar.SetCookies(auth, []*http.Cookie{{Name: "oai-client-auth-session", Value: "auth-session", Path: "/api/accounts"}})
	if session := authSessionCookie(tr); session != "auth-session" {
		t.Fatalf("auth session = %q", session)
	}
}

func firstLoginSession(payload string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + ".signature"
}

func assertFirstLoginWorkspace(t *testing.T, got string, err error, want, code string) {
	t.Helper()
	if got != want || (code == "" && err != nil) || (code != "" && (err == nil || err.Error() != code)) {
		t.Fatalf("workspace = %q, err = %v; want %q, %q", got, err, want, code)
	}
}

func firstLoginTransport(t *testing.T, sessionJSON, wantWorkspace string, cancel context.CancelFunc) *transport {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	client.Transport = contextRoundTripper(func(req *http.Request) (*http.Response, error) {
		if err := req.Context().Err(); err != nil {
			return nil, err
		}
		header, body, status := make(http.Header), "", http.StatusOK
		switch req.Method + " " + req.URL.Path {
		case "GET /oauth/authorize":
			header.Set("Location", authOrigin+"/consent")
			header.Set("Set-Cookie", "oai-client-auth-session="+firstLoginSession(sessionJSON)+"; Path=/; Secure; HttpOnly")
			status = http.StatusFound
		case "GET /consent":
			if cancel != nil {
				cancel()
			}
		case "POST /api/accounts/workspace/select":
			var input map[string]string
			if err := json.NewDecoder(req.Body).Decode(&input); err != nil {
				t.Fatal(err)
			}
			if wantWorkspace == "" || input["workspace_id"] != wantWorkspace {
				t.Fatalf("selected workspace = %q, want %q", input["workspace_id"], wantWorkspace)
			}
			body = `{"continue_url":"http://localhost:1455/auth/callback?code=test-code&state=test-state"}`
		case "POST /oauth/token":
			if err := req.ParseForm(); err != nil {
				t.Fatal(err)
			}
			if req.Form.Get("code") != "test-code" || req.Form.Get("code_verifier") != "test-verifier" {
				t.Fatal("token exchange lost code or verifier")
			}
			body = `{"access_token":"test-access","refresh_token":"test-refresh","expires_in":3600}`
		default:
			t.Fatalf("unexpected request: %s %s", req.Method, req.URL.Path)
		}
		return &http.Response{StatusCode: status, Header: header, Request: req, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	return &transport{client: client, deadline: time.Now().Add(time.Minute)}
}
