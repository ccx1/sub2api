package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type guardLoginAccounts struct {
	*guardMemoryAccounts
	findErr  error
	writeErr error
	updates  int
}

func (a *guardLoginAccounts) FindTokenGuardLoginAccounts(_ context.Context, email string) ([]Account, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.findErr != nil {
		return nil, a.findErr
	}
	var result []Account
	for _, account := range a.items {
		if credentialLoginAccountMatches(&account, email) {
			result = append(result, *guardAccountSnapshot(&account))
		}
	}
	return result, nil
}

func (a *guardLoginAccounts) ApplyTokenGuardLoginCredentials(ctx context.Context, expected *Account, credentials map[string]any) (time.Time, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return time.Time{}, err
	}
	if a.writeErr != nil {
		return time.Time{}, a.writeErr
	}
	for i := range a.items {
		account := &a.items[i]
		if account.ID != expected.ID || !reflect.DeepEqual(account, expected) {
			continue
		}
		account.Credentials = credentials
		if account.Status == StatusError {
			account.Status, account.ErrorMessage = StatusActive, ""
		}
		account.UpdatedAt = account.UpdatedAt.Add(time.Microsecond)
		a.updates++
		return account.UpdatedAt, nil
	}
	return time.Time{}, ErrAccountTokenGuardStale
}

type guardLoginAdmin struct {
	AdminService
	accounts *guardLoginAccounts
	input    *CreateAccountInput
	err      error
}

func (a *guardLoginAdmin) CreateAccount(_ context.Context, input *CreateAccountInput) (*Account, error) {
	if a.err != nil {
		return nil, a.err
	}
	a.accounts.mu.Lock()
	defer a.accounts.mu.Unlock()
	a.input = input
	account := guardTestAccount(100)
	account.Name, account.Credentials = input.Name, input.Credentials
	a.accounts.items = append(a.accounts.items, account)
	return &account, nil
}

func guardLoginService(t *testing.T, items []Account, handler http.HandlerFunc) (*AccountTokenGuardService, *guardLoginAccounts, *guardLoginAdmin) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	accounts := &guardLoginAccounts{guardMemoryAccounts: &guardMemoryAccounts{items: items}}
	admin := &guardLoginAdmin{accounts: accounts}
	svc := NewAccountTokenGuardService(&guardConfigSettings{}, &guardMemoryRepo{}, accounts, admin, nil, nil)
	cfg := defaultAccountTokenGuardConfig()
	cfg.Enabled, cfg.AutoRelogin = false, false
	cfg.ReloginEndpoint = server.URL
	cfg.ReloginAccounts = []AccountTokenGuardReloginAccount{{Email: "user@example.com", Password: "test-only-password", MFASecret: "test-only-secret"}}
	_, err := svc.SaveConfig(context.Background(), cfg)
	require.NoError(t, err)
	t.Cleanup(svc.Stop)
	return svc, accounts, admin
}

func awaitCredentialLogin(t *testing.T, svc *AccountTokenGuardService, id string) *AccountTokenGuardLoginJob {
	t.Helper()
	var job *AccountTokenGuardLoginJob
	require.Eventually(t, func() bool {
		var ok bool
		job, ok = svc.CredentialLoginJob(id)
		return ok && job.Status != AccountTokenGuardJobRunning
	}, 3*time.Second, time.Millisecond)
	return job
}

func TestAccountTokenGuardLoginCreatesUngroupedOnlyAfterAuthorization(t *testing.T) {
	entered, release := make(chan struct{}, 1), make(chan struct{})
	svc, _, admin := guardLoginService(t, nil, func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
		require.Equal(t, "user@example.com", payload["email"])
		entered <- struct{}{}
		<-release
		_, _ = io.WriteString(w, `{"credential":{"access_token":"new","refresh_token":"refresh","id_token":"id","password":"echo","mfa_secret":"echo","extra":{"enabled":true}}}`)
	})
	job, err := svc.StartCredentialLogin(context.Background(), " USER@example.com ")
	require.NoError(t, err)
	awaitGuardSignal(t, entered)
	require.Nil(t, admin.input)
	_, err = svc.StartCredentialLogin(context.Background(), "user@example.com")
	require.ErrorIs(t, err, ErrAccountTokenGuardBusy)
	close(release)
	finished := awaitCredentialLogin(t, svc, job.ID)
	require.Equal(t, AccountTokenGuardJobSucceeded, finished.Status)
	require.True(t, finished.Created)
	require.Equal(t, int64(100), finished.AccountID)
	require.Empty(t, admin.input.GroupIDs)
	require.True(t, admin.input.SkipDefaultGroupBind)
	require.Equal(t, "new", admin.input.Credentials["access_token"])
	require.NotContains(t, admin.input.Credentials, "password")
	require.NotContains(t, admin.input.Credentials, "mfa_secret")
	require.NotContains(t, admin.input.Credentials, "extra")
	encoded, err := json.Marshal(finished)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "refresh")
	require.NotContains(t, string(encoded), "test-only")
}

func TestAccountTokenGuardLoginUpdatesAliasAndPreservesDisabledSettings(t *testing.T) {
	account := guardTestAccount(1)
	account.Name, account.Status, account.Schedulable = "custom alias", "inactive", false
	account.Credentials["email"] = "USER@example.com"
	account.Credentials["model_mapping"] = map[string]any{"a": "b"}
	account.Extra = map[string]any{"limit": float64(7)}
	account.GroupIDs = []int64{9}
	svc, accounts, admin := guardLoginService(t, []Account{account}, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, guardSuccessCredentials)
	})
	job, err := svc.StartCredentialLogin(context.Background(), "user@example.com")
	require.NoError(t, err)
	finished := awaitCredentialLogin(t, svc, job.ID)
	require.Equal(t, AccountTokenGuardJobSucceeded, finished.Status)
	require.False(t, finished.Created)
	require.Nil(t, admin.input)
	updated, err := accounts.GetByID(context.Background(), 1)
	require.NoError(t, err)
	require.Equal(t, "inactive", updated.Status)
	require.False(t, updated.Schedulable)
	require.Equal(t, account.GroupIDs, updated.GroupIDs)
	require.Equal(t, account.Extra, updated.Extra)
	require.Equal(t, account.Credentials["model_mapping"], updated.Credentials["model_mapping"])
	require.Equal(t, "new", updated.Credentials["access_token"])
}

func TestAccountTokenGuardLoginRejectsInactiveCredentialsBeforeRequest(t *testing.T) {
	var calls atomic.Int64
	svc, _, _ := guardLoginService(t, nil, func(http.ResponseWriter, *http.Request) { calls.Add(1) })
	for _, lifecycle := range []AccountTokenGuardReloginAccount{
		{Email: "user@example.com", Password: "test-only", Disabled: true},
		{Email: "user@example.com", Password: "test-only", ExpiresAt: time.Now().Add(-time.Minute).Unix()},
	} {
		cfg := svc.currentConfig()
		cfg.ReloginAccounts = []AccountTokenGuardReloginAccount{lifecycle}
		_, err := svc.SaveConfig(context.Background(), cfg)
		require.NoError(t, err)
		_, err = svc.StartCredentialLogin(context.Background(), lifecycle.Email)
		require.Error(t, err)
	}
	_, err := svc.StartCredentialLogin(WithObserverScope(context.Background(), []int64{1}), "user@example.com")
	require.ErrorIs(t, err, ErrObserverScope)
	require.Zero(t, calls.Load())
}

func TestAccountTokenGuardLoginFailsWithoutCreatingEmptyAccount(t *testing.T) {
	svc, _, admin := guardLoginService(t, nil, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"error":{"code":"invalid_password","message":"test-only-secret"}}`)
	})
	job, err := svc.StartCredentialLogin(context.Background(), "user@example.com")
	require.NoError(t, err)
	finished := awaitCredentialLogin(t, svc, job.ID)
	require.Equal(t, AccountTokenGuardJobFailed, finished.Status)
	require.NotContains(t, finished.Error, "test-only-secret")
	require.Nil(t, admin.input)
}

func TestAccountTokenGuardLoginRefusesAmbiguousMatchesAndReadFailures(t *testing.T) {
	var calls atomic.Int64
	first, second := guardTestAccount(1), guardTestAccount(2)
	first.Name, second.Name = "user@example.com", "USER@example.com"
	svc, accounts, admin := guardLoginService(t, []Account{first, second}, func(http.ResponseWriter, *http.Request) { calls.Add(1) })
	for _, cause := range []error{nil, errors.New("database unavailable")} {
		accounts.findErr = cause
		job, err := svc.StartCredentialLogin(context.Background(), "user@example.com")
		require.NoError(t, err)
		finished := awaitCredentialLogin(t, svc, job.ID)
		require.Equal(t, AccountTokenGuardJobFailed, finished.Status)
		require.True(t, strings.Contains(finished.Error, "匹配多个") || strings.Contains(finished.Error, "读取匹配"))
	}
	require.Nil(t, admin.input)
	require.Zero(t, calls.Load())
}
