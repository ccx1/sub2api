package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/stretchr/testify/require"
)

type excelGrantMemoryRepo struct {
	mu     sync.Mutex
	record *OpenAIExcelGrantRecord
	state  ExcelBPSCredentialState
}

func (r *excelGrantMemoryRepo) GetExcelGrant(context.Context, int64) (*OpenAIExcelGrantRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.record == nil {
		return nil, nil
	}
	copy := *r.record
	return &copy, nil
}

func (r *excelGrantMemoryRepo) MutateExcelGrant(_ context.Context, m OpenAIExcelGrantMutation) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	current := ""
	if r.record != nil {
		current = r.record.Revision
	}
	if current != m.ExpectedRevision {
		return false, nil
	}
	r.record, r.state = m.Record, m.State
	return true, nil
}

func (*excelGrantMemoryRepo) RejectPrimaryExcelAccessToken(context.Context, int64, string) (bool, error) {
	return false, nil
}

type excelGrantAccountRepo struct {
	AccountRepository
	account *Account
}

func (r excelGrantAccountRepo) GetByID(context.Context, int64) (*Account, error) {
	return r.account, nil
}

type excelGrantCipher struct{}

func (excelGrantCipher) Encrypt(s string) (string, error) { return "encrypted:" + s, nil }
func (excelGrantCipher) Decrypt(s string) (string, error) { return s[len("encrypted:"):], nil }

type excelGrantCache struct{ OpenAITokenCache }

func (excelGrantCache) AcquireRefreshLock(context.Context, string, time.Duration) (bool, error) {
	return true, nil
}
func (excelGrantCache) ReleaseRefreshLock(context.Context, string) error { return nil }

type excelGrantOAuthClient struct {
	OpenAIOAuthClient
	refresh func(context.Context, string, string, string) (*openai.TokenResponse, error)
}

func (c excelGrantOAuthClient) RefreshTokenWithClientID(ctx context.Context, rt, proxy, client string) (*openai.TokenResponse, error) {
	return c.refresh(ctx, rt, proxy, client)
}

func syntheticExcelGrant(t *testing.T, label string, expiry time.Time) map[string]any {
	t.Helper()
	claims := map[string]any{"client_id": openai.ExcelClientID, "exp": expiry.Unix(), "nonce": label, "https://api.openai.com/auth": map[string]string{"chatgpt_account_id": "workspace", "chatgpt_user_id": "user"}}
	raw, err := json.Marshal(claims)
	require.NoError(t, err)
	return map[string]any{"client_id": openai.ExcelClientID, "access_token": "header." + base64.RawURLEncoding.EncodeToString(raw) + ".signature", "refresh_token": "rt-" + label, "chatgpt_account_id": "workspace", "chatgpt_user_id": "user"}
}

func excelGrantTestService(t *testing.T) (*OpenAIExcelOAuthService, *excelGrantMemoryRepo, *Account) {
	t.Helper()
	account := &Account{ID: 42, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, Credentials: map[string]any{"access_token": "codex-at", "refresh_token": "codex-rt", "client_id": openai.ClientID, "chatgpt_account_id": "workspace", "chatgpt_user_id": "user"}, Extra: map[string]any{"openai_excel_bps": true}}
	repo := &excelGrantMemoryRepo{}
	svc := NewOpenAIExcelOAuthService(repo, excelGrantAccountRepo{account: account}, excelGrantCipher{}, NewOpenAIOAuthService(nil, nil), excelGrantCache{})
	t.Cleanup(svc.oauth.Stop)
	return svc, repo, account
}

func TestExcelGrantSaveCASIdentityAndManualDisable(t *testing.T) {
	svc, repo, account := excelGrantTestService(t)
	account.Status, account.Schedulable = "disabled", false
	grant := syntheticExcelGrant(t, "first", time.Now().Add(time.Hour))
	state, err := svc.SaveGrant(context.Background(), account.ID, "", grant)
	require.NoError(t, err)
	require.True(t, state.RequiresManualResume)
	require.Equal(t, "codex-at", account.GetCredential("access_token"))
	require.False(t, account.Schedulable)
	_, err = svc.SaveGrant(context.Background(), account.ID, "", grant)
	require.Error(t, err)
	unchanged := repo.record.Revision
	wrong := syntheticExcelGrant(t, "wrong", time.Now().Add(time.Hour))
	wrong["chatgpt_account_id"] = "other"
	_, err = svc.SaveGrant(context.Background(), account.ID, state.Revision, wrong)
	require.Error(t, err)
	require.Equal(t, unchanged, repo.record.Revision)
	account.Credentials["access_token"] = "rotated-codex-at"
	token, err := svc.AccessToken(context.Background(), account)
	require.NoError(t, err)
	require.Equal(t, grant["access_token"], token)
}

func TestExcelGrantLate401RetainsRefreshAndNewAuthorization(t *testing.T) {
	svc, repo, account := excelGrantTestService(t)
	old := syntheticExcelGrant(t, "old", time.Now().Add(time.Hour))
	state, err := svc.SaveGrant(context.Background(), account.ID, "", old)
	require.NoError(t, err)
	require.NoError(t, svc.RejectAccessToken(context.Background(), account.ID, old["access_token"].(string)))
	_, rejected, err := svc.readGrant(context.Background(), account)
	require.NoError(t, err)
	require.Equal(t, old["refresh_token"], rejected["refresh_token"])
	require.Equal(t, true, rejected[excelAccessTokenRejectedKey])
	state.Revision = repo.record.Revision
	fresh := syntheticExcelGrant(t, "fresh", time.Now().Add(time.Hour))
	state, err = svc.SaveGrant(context.Background(), account.ID, state.Revision, fresh)
	require.NoError(t, err)
	require.NoError(t, svc.RejectAccessToken(context.Background(), account.ID, old["access_token"].(string)))
	require.Equal(t, state.Revision, repo.record.Revision)
	token, err := svc.AccessToken(context.Background(), account)
	require.NoError(t, err)
	require.Equal(t, fresh["access_token"], token)
}

func TestExcelGrantRefreshConcurrencyAndTransientFailure(t *testing.T) {
	svc, repo, account := excelGrantTestService(t)
	grant := syntheticExcelGrant(t, "due", time.Now().Add(time.Minute))
	_, err := svc.SaveGrant(context.Background(), account.ID, "", grant)
	require.NoError(t, err)
	fresh := syntheticExcelGrant(t, "refreshed", time.Now().Add(time.Hour))
	var calls atomic.Int32
	svc.oauth.oauthClient = excelGrantOAuthClient{refresh: func(ctx context.Context, rt, proxy, client string) (*openai.TokenResponse, error) {
		calls.Add(1)
		require.Equal(t, openai.ExcelClientID, client)
		require.Equal(t, grant["refresh_token"], rt)
		return &openai.TokenResponse{AccessToken: fresh["access_token"].(string), ExpiresIn: 3600}, nil
	}}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			token, err := svc.AccessToken(context.Background(), account)
			require.NoError(t, err)
			require.Equal(t, fresh["access_token"], token)
		}()
	}
	wg.Wait()
	require.EqualValues(t, 1, calls.Load())
	_, stored, err := svc.readGrant(context.Background(), account)
	require.NoError(t, err)
	require.Equal(t, grant["refresh_token"], stored["refresh_token"])
	require.NoError(t, svc.RejectAccessToken(context.Background(), account.ID, fresh["access_token"].(string)))
	revision := repo.record.Revision
	svc.oauth.oauthClient = excelGrantOAuthClient{refresh: func(context.Context, string, string, string) (*openai.TokenResponse, error) {
		return nil, errors.New("temporary transport error")
	}}
	_, err = svc.AccessToken(context.Background(), account)
	require.Error(t, err)
	require.Equal(t, revision, repo.record.Revision)
}

func TestExcelGrantInvalidRefreshDoesNotDeleteConcurrentReplacement(t *testing.T) {
	svc, repo, account := excelGrantTestService(t)
	_, err := svc.SaveGrant(context.Background(), account.ID, "", syntheticExcelGrant(t, "due", time.Now().Add(time.Minute)))
	require.NoError(t, err)
	fresh := syntheticExcelGrant(t, "replacement", time.Now().Add(time.Hour))
	svc.oauth.oauthClient = excelGrantOAuthClient{refresh: func(context.Context, string, string, string) (*openai.TokenResponse, error) {
		_, err := svc.SaveGrant(context.Background(), account.ID, repo.record.Revision, fresh)
		require.NoError(t, err)
		return nil, errors.New("invalid_grant")
	}}
	token, err := svc.AccessToken(context.Background(), account)
	require.NoError(t, err)
	require.Equal(t, fresh["access_token"], token)
	require.NotNil(t, repo.record)
}

func TestExcelGrantExpiredInvalidAndMissingDistributedLock(t *testing.T) {
	svc, repo, account := excelGrantTestService(t)
	_, err := svc.SaveGrant(context.Background(), account.ID, "", syntheticExcelGrant(t, "due", time.Now().Add(time.Minute)))
	require.NoError(t, err)
	original := repo.record.Revision
	svc.cache = nil
	_, err = svc.AccessToken(context.Background(), account)
	require.ErrorContains(t, err, "distributed")
	require.Equal(t, original, repo.record.Revision)
	svc.cache = excelGrantCache{}
	svc.oauth.oauthClient = excelGrantOAuthClient{refresh: func(context.Context, string, string, string) (*openai.TokenResponse, error) {
		return nil, errors.New("invalid_grant")
	}}
	_, err = svc.AccessToken(context.Background(), account)
	require.Error(t, err)
	require.Nil(t, repo.record)
	require.Equal(t, "codex-rt", account.GetCredential("refresh_token"))
	_, err = svc.SaveGrant(context.Background(), account.ID, "", syntheticExcelGrant(t, "expired", time.Now().Add(-time.Minute)))
	require.Error(t, err)
}

func TestExcelGrantAccountIdentityChangeAndPendingActivation(t *testing.T) {
	svc, _, account := excelGrantTestService(t)
	require.NoError(t, svc.PrepareActivation(context.Background(), account))
	require.Equal(t, true, account.Extra[ExcelBPSAuthorizationPendingKey])
	_, err := svc.SaveGrant(context.Background(), account.ID, "", syntheticExcelGrant(t, "ready", time.Now().Add(time.Hour)))
	require.NoError(t, err)
	require.NoError(t, svc.PrepareActivation(context.Background(), account))
	require.NotContains(t, account.Extra, ExcelBPSAuthorizationPendingKey)
	account.Credentials["chatgpt_account_id"] = "replacement-workspace"
	_, err = svc.AccessToken(context.Background(), account)
	require.Error(t, err)
	require.NoError(t, svc.PrepareActivation(context.Background(), account))
	require.Equal(t, true, account.Extra[ExcelBPSAuthorizationPendingKey])
}
