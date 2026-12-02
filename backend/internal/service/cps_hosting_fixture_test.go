package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type cpsHostingTestRemote struct {
	t                              *testing.T
	group                          *cpsHostingGroup
	account                        *cpsHostingAccount
	key                            *cpsHostingKey
	plain                          string
	imports                        int
	lostImport, lostGroup, lostKey bool
	unknownImport                  bool
	status                         int
	foreignMember                  bool
	beforeImport                   func()
	beforeDetail                   func()
	expectAccess                   string
	calls                          []string
}

func cpsHostingTestReply(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "message": "OK", "data": data})
}

func cpsHostingTestLoseReply(w http.ResponseWriter) {
	connection, _, _ := w.(http.Hijacker).Hijack()
	_ = connection.Close()
}

func (r *cpsHostingTestRemote) serve(w http.ResponseWriter, request *http.Request) {
	r.calls = append(r.calls, request.Method+" "+request.URL.Path)
	require.Equal(r.t, "master-cps-test", request.Header.Get("x-api-key"))
	require.Empty(r.t, request.Header.Get("Authorization"))
	if r.status != 0 {
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(r.status)
		_, _ = w.Write([]byte(`{"message":"secret-management-key-and-token"}`))
		return
	}
	var body map[string]json.RawMessage
	if request.Method == http.MethodPost {
		require.NoError(r.t, json.NewDecoder(request.Body).Decode(&body))
	}
	switch request.Method + " " + request.URL.Path {
	case "GET /api/admin/accounts":
		items := []cpsHostingAccount{}
		group := request.URL.Query().Get("groupId")
		if r.account != nil && (group == "" || len(r.account.Groups) == 1 && r.account.Groups[0].ID == group) {
			items = append(items, *r.account)
		}
		if r.foreignMember && group != "" {
			items = append(items, cpsHostingAccount{ID: "acct_foreign", Provider: "xai"})
		}
		cpsHostingTestReply(w, map[string]any{"items": items, "page": map[string]any{"total": len(items)}})
	case "GET /api/admin/accounts/detail":
		if r.account == nil || request.URL.Query().Get("accountId") != r.account.ID {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.beforeDetail != nil {
			r.beforeDetail()
		}
		cpsHostingTestReply(w, map[string]any{"account": r.account})
	case "GET /api/admin/account-groups":
		items := []cpsHostingGroup{}
		if r.group != nil {
			items = append(items, *r.group)
		}
		cpsHostingTestReply(w, map[string]any{"items": items, "page": map[string]any{"total": len(items)}})
	case "POST /api/admin/account-groups/create":
		require.Nil(r.t, r.group)
		var name, description, color string
		require.NoError(r.t, json.Unmarshal(body["name"], &name))
		require.NoError(r.t, json.Unmarshal(body["description"], &description))
		require.NoError(r.t, json.Unmarshal(body["color"], &color))
		require.Equal(r.t, "#10B981FF", color)
		r.group = &cpsHostingGroup{ID: "grp_owned", Name: name, Description: description, Enabled: true}
		if r.lostGroup {
			r.lostGroup = false
			cpsHostingTestLoseReply(w)
			return
		}
		cpsHostingTestReply(w, map[string]any{"id": r.group.ID})
	case "POST /api/admin/accounts/import":
		r.imports++
		if r.beforeImport != nil {
			r.beforeImport()
		}
		var provider string
		var data struct {
			Name   string            `json:"name"`
			Tokens map[string]string `json:"tokens"`
		}
		var settings struct {
			Enabled          bool     `json:"enabled"`
			ConcurrencyLimit *int     `json:"concurrencyLimit"`
			Weight           int      `json:"weight"`
			GroupIDs         []string `json:"groupIds"`
		}
		require.NoError(r.t, json.Unmarshal(body["provider"], &provider))
		require.NoError(r.t, json.Unmarshal(body["data"], &data))
		require.NoError(r.t, json.Unmarshal(body["settings"], &settings))
		require.Equal(r.t, PlatformOpenAI, provider)
		expectedAccess := r.expectAccess
		if expectedAccess == "" {
			expectedAccess = cpsHostingTestAccessToken("first")
		}
		require.Equal(r.t, expectedAccess, data.Tokens["access_token"])
		require.Equal(r.t, "refresh-cps-test", data.Tokens["refresh_token"])
		require.False(r.t, settings.Enabled)
		require.Nil(r.t, settings.ConcurrencyLimit)
		require.Equal(r.t, 100, settings.Weight)
		require.Equal(r.t, []string{r.group.ID}, settings.GroupIDs)
		if r.unknownImport {
			cpsHostingTestLoseReply(w)
			return
		}
		r.account = &cpsHostingAccount{ID: "acct_owned", Name: data.Name, Provider: PlatformOpenAI,
			AuthenticationKind: "oauth", UserID: "upstream-user", AccountID: "upstream-workspace",
			Email: "test@example.invalid", Status: "disabled", Groups: []cpsHostingGroup{*r.group}}
		if r.lostImport {
			r.lostImport = false
			cpsHostingTestLoseReply(w)
			return
		}
		w.WriteHeader(http.StatusCreated)
		cpsHostingTestReply(w, map[string]any{"importedCount": 1, "accountIds": []string{r.account.ID}})
	case "GET /api/admin/client-keys":
		require.NotContains(r.t, request.URL.Query(), "cursor")
		items := []cpsHostingKey{}
		if r.key != nil {
			items = append(items, *r.key)
		}
		cpsHostingTestReply(w, map[string]any{"items": items, "nextCursor": nil, "total": len(items)})
	case "POST /api/admin/client-keys/create":
		var name string
		var groups []string
		require.NoError(r.t, json.Unmarshal(body["name"], &name))
		require.NoError(r.t, json.Unmarshal(body["groupIds"], &groups))
		require.Equal(r.t, []string{r.group.ID}, groups)
		require.NoError(r.t, json.Unmarshal(body["customKey"], &r.plain))
		require.NotEmpty(r.t, r.plain)
		r.key = &cpsHostingKey{ID: "key_owned", Name: name, RoutingScope: "groups", Enabled: true, Groups: []cpsHostingGroup{*r.group}}
		if r.lostKey {
			r.lostKey = false
			cpsHostingTestLoseReply(w)
			return
		}
		cpsHostingTestReply(w, map[string]any{"id": r.key.ID, "plaintextKey": r.plain})
	case "GET /api/admin/client-keys/reveal":
		require.Equal(r.t, r.key.ID, request.URL.Query().Get("id"))
		cpsHostingTestReply(w, map[string]any{"id": r.key.ID, "plaintextKey": r.plain})
	case "POST /api/admin/client-keys/enable", "POST /api/admin/client-keys/disable":
		require.JSONEq(r.t, `"`+r.key.ID+`"`, string(body["id"]))
		r.key.Enabled = strings.HasSuffix(request.URL.Path, "/enable")
		cpsHostingTestReply(w, map[string]any{"id": r.key.ID})
	case "POST /api/admin/accounts/batch-update":
		require.JSONEq(r.t, `["`+r.account.ID+`"]`, string(body["accountIds"]))
		require.NoError(r.t, json.Unmarshal(body["enabled"], &r.account.Enabled))
		r.account.Status = "disabled"
		if r.account.Enabled {
			r.account.Status = "normal"
		}
		cpsHostingTestReply(w, map[string]any{"accountIds": []string{r.account.ID}})
	case "POST /api/admin/client-keys/delete":
		require.False(r.t, r.key.Enabled)
		r.key = nil
		cpsHostingTestReply(w, map[string]any{})
	case "POST /api/admin/accounts/delete":
		require.False(r.t, r.account.Enabled)
		r.account = nil
		cpsHostingTestReply(w, map[string]any{})
	case "POST /api/admin/account-groups/delete":
		require.Nil(r.t, r.key)
		require.Nil(r.t, r.account)
		r.group = nil
		cpsHostingTestReply(w, map[string]any{})
	default:
		r.t.Errorf("unexpected CPS contract request: %s %s", request.Method, request.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}
}

func newCPSHostingFixture(t *testing.T) (*VM2APIService, *vm2apiMemoryRepo, *cpsHostingTestRemote) {
	t.Helper()
	remote := &cpsHostingTestRemote{t: t}
	server := httptest.NewServer(http.HandlerFunc(remote.serve))
	t.Cleanup(server.Close)
	account := &Account{ID: 51, Platform: PlatformOpenAI, Type: AccountTypeOAuth,
		Status: StatusActive, Schedulable: true, Concurrency: 2,
		Credentials: map[string]any{"access_token": cpsHostingTestAccessToken("first"), "refresh_token": "refresh-cps-test",
			"chatgpt_user_id": "upstream-user", "chatgpt_account_id": "upstream-workspace", "email": "test@example.invalid"},
		Extra: map[string]any{AccountExecutionModeExtraKey: "vm2api", "vm2api_connection_id": "cps-connection"}}
	repo := &vm2apiMemoryRepo{account: account,
		connection: &VM2APIConnection{ID: "cps-connection", Provider: ExternalHostingProviderCPS,
			BaseURL: server.URL, ManagementKeyCiphertext: "cipher:master-cps-test", Enabled: true},
		binding: &VM2APIAccountBinding{AccountID: account.ID, ConnectionID: "cps-connection", VMID: "sub2api-stable-resource",
			Generation: 1, DesiredState: "ready", ObservedState: "pending"}}
	return NewVM2APIService(repo, vm2apiTestEncryptor{}), repo, remote
}

func processCPSHostingFixture(ctx context.Context, service *VM2APIService, repo *vm2apiMemoryRepo) error {
	return service.processCPSHostingWork(ctx, vm2apiHandoffWork(repo), repo.account, repo.connection)
}

func cpsHostingTestAccessToken(nonce string) string {
	claims := `{"https://api.openai.com/auth":{"chatgpt_user_id":"upstream-user","chatgpt_account_id":"upstream-workspace"},"nonce":"` + nonce + `"}`
	return "e30." + base64.RawURLEncoding.EncodeToString([]byte(claims)) + ".sig"
}
