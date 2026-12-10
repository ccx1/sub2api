//go:build unit

package service

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type credentialHealthTestRepo struct {
	AccountRepository
	row            *Account
	calls, applied int
	mutation       OpenAICredentialHealthMutation
	writeErr       error
}

func (r *credentialHealthTestRepo) GetByID(context.Context, int64) (*Account, error) {
	return r.row, nil
}

func TestIssue1126CredentialHealthWithoutCASDoesNotMutate(t *testing.T) {
	a := wsSSETestAccount()
	repo := &rateLimitAccountRepoStub{}
	s := &OpenAIGatewayService{cfg: &config.Config{}}
	withoutCAS := &struct{ AccountRepository }{AccountRepository: repo}
	rates := NewRateLimitService(withoutCAS, nil, s.cfg, nil, nil)
	rates.SetAccountRuntimeBlocker(s)
	s.rateLimitService = rates
	ctx := context.WithValue(context.Background(), openAICredentialHealthOwnerKey{}, frozenOpenAICredentialOwner(a.ID, a))
	handled, changed := rates.handleOpenAICredentialHealth(ctx, a, nil, []byte(`{"error":{"code":"token_revoked"}}`))
	require.True(t, handled)
	require.False(t, changed)
	require.Zero(t, repo.setErrorCalls)
	require.Zero(t, repo.tempCalls)
	require.False(t, s.isOpenAIAccountRuntimeBlocked(a))
}

func (r *credentialHealthTestRepo) SetOpenAICredentialHealthIfUnchanged(ctx context.Context, expected *Account, mutation OpenAICredentialHealthMutation) (bool, error) {
	r.calls++
	if r.writeErr != nil {
		return false, r.writeErr
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if r.row.UpdatedAt != expected.UpdatedAt || !reflect.DeepEqual(r.row.Credentials, expected.Credentials) ||
		!reflect.DeepEqual(r.row.ProxyID, expected.ProxyID) || r.row.Status != expected.Status || r.row.Schedulable != expected.Schedulable {
		return false, nil
	}
	r.applied++
	r.mutation = mutation
	return true, nil
}

func TestIssue1126CredentialHandshakeHealthUsesSnapshotAndEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		header     http.Header
		want       int
		permanent  bool
	}{
		{"revoked", `{"error":{"code":"token_revoked"}}`, nil, 1, true},
		{"normalized revocation", `{"error":{"code":" TOKEN_REVOKED "}}`, nil, 1, true},
		{"refreshable", `{"error":{"code":"invalid_token"}}`, nil, 1, false},
		{"invalid credentials", `{"error":{"code":"invalid_credentials"}}`, nil, 1, true},
		{"credential invalid", `{"error":{"code":"credential_invalid"}}`, nil, 1, true},
		{"invalid API key", `{"error":{"code":"invalid_api_key"}}`, nil, 1, true},
		{"disabled API key", `{"error":{"code":"api_key_disabled"}}`, nil, 1, true},
		{"proxy header", `{"error":{"code":"token_revoked"}}`, http.Header{"Proxy-Authenticate": {"fixture"}}, 0, false},
		{"proxy code", `{"error":{"code":"proxy_authentication_required"}}`, nil, 0, false},
		{"generic", `{"error":{"type":"authentication_error"}}`, nil, 0, false},
		{"html", `<html>Unauthorized</html>`, nil, 0, false},
		{"duplicate", `{"error":{"code":"invalid_token","code":"token_revoked"}}`, nil, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := wsSSETestAccount()
			a.Credentials["refresh_token"] = "synthetic-refresh"
			a.UpdatedAt = time.Now()
			repo := &credentialHealthTestRepo{row: a}
			s := &OpenAIGatewayService{cfg: &config.Config{}}
			rates := NewRateLimitService(repo, nil, s.cfg, nil, nil)
			rates.SetAccountRuntimeBlocker(s)
			s.rateLimitService = rates
			ctx, cancel := context.WithCancel(context.Background())
			ctx = context.WithValue(ctx, openAICredentialHealthOwnerKey{}, frozenOpenAICredentialOwner(a.ID, a))
			cancel()
			s.handleOpenAIWSDialTransientFailure(ctx, a, "gpt-5.1", &openAIWSDialError{StatusCode: 401, ResponseHeaders: tc.header, ResponseBody: []byte(tc.body), Err: errors.New("fixture refusal")})
			require.Equal(t, tc.want, repo.applied)
			if tc.want > 0 {
				require.Equal(t, tc.permanent, repo.mutation.Permanent)
				require.True(t, s.isOpenAIAccountRuntimeBlocked(a))
			}
		})
	}
}

func TestIssue1126CredentialHealthIgnoresChangedSnapshot(t *testing.T) {
	for _, change := range []string{"credentials", "proxy", "manual pause", "new error", "new version"} {
		t.Run(change, func(t *testing.T) {
			a := wsSSETestAccount()
			a.UpdatedAt = time.Now()
			latest := *a
			latest.Credentials = maps.Clone(a.Credentials)
			switch change {
			case "credentials":
				latest.Credentials["access_token"] = "new"
			case "proxy":
				id := int64(12)
				latest.ProxyID = &id
			case "manual pause":
				latest.Schedulable = false
			case "new error":
				latest.Status = StatusError
			case "new version":
				latest.UpdatedAt = latest.UpdatedAt.Add(time.Second)
			}
			repo := &credentialHealthTestRepo{row: &latest}
			s := &OpenAIGatewayService{cfg: &config.Config{}}
			rates := NewRateLimitService(repo, nil, s.cfg, nil, nil)
			rates.SetAccountRuntimeBlocker(s)
			s.rateLimitService = rates
			ctx := context.WithValue(context.Background(), openAICredentialHealthOwnerKey{}, frozenOpenAICredentialOwner(a.ID, a))
			s.handleOpenAIWSDialTransientFailure(ctx, a, "gpt-5.1", &openAIWSDialError{StatusCode: 401, ResponseBody: []byte(`{"error":{"code":"token_revoked"}}`)})
			require.Equal(t, 1, repo.calls)
			require.Zero(t, repo.applied)
			require.False(t, s.isOpenAIAccountRuntimeBlocked(a), "late refusal cannot overwrite current runtime state")
		})
	}
}

func TestIssue1126ShadowHealthUsesFrozenCredentialOwner(t *testing.T) {
	for _, change := range []string{"current", "new credentials", "missing snapshot", "next selected account"} {
		t.Run(change, func(t *testing.T) {
			owner := wsSSETestAccount()
			owner.Credentials["refresh_token"] = "fixture-refresh"
			owner.UpdatedAt = time.Now()
			shadow := &Account{ID: 501, Platform: PlatformOpenAI, Type: AccountTypeOAuth, ParentAccountID: &owner.ID, Status: StatusActive, Schedulable: true}
			repo := &credentialHealthTestRepo{row: owner}
			s := &OpenAIGatewayService{cfg: &config.Config{}, accountRepo: repo}
			rates := NewRateLimitService(repo, nil, s.cfg, nil, nil)
			invalidator := &tokenCacheInvalidatorRecorder{}
			rates.SetTokenCacheInvalidator(invalidator)
			rates.SetAccountRuntimeBlocker(s)
			s.rateLimitService = rates
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			token, _, err := s.GetRequestCredential(context.Background(), c, shadow)
			require.NoError(t, err)
			require.Equal(t, owner.GetOpenAIAccessToken(), token)
			ctx := withOpenAICredentialOwnerFromGin(context.Background(), c, shadow)
			switch change {
			case "new credentials":
				latest := *owner
				latest.Credentials = maps.Clone(owner.Credentials)
				latest.Credentials["access_token"] = "new"
				latest.UpdatedAt = owner.UpdatedAt.Add(time.Second)
				repo.row = &latest
			case "missing snapshot":
				ctx = context.Background()
			case "next selected account":
				different := *shadow
				different.ID++
				ctx = withOpenAICredentialOwnerFromGin(context.Background(), c, &different)
			}
			s.handleOpenAIWSDialTransientFailure(ctx, shadow, "gpt-5.1", &openAIWSDialError{StatusCode: 401, ResponseBody: []byte(`{"error":{"code":"invalid_token"}}`)})
			if change == "current" {
				require.Equal(t, 1, repo.applied)
				require.False(t, repo.mutation.Permanent)
				require.Len(t, invalidator.accounts, 1)
				require.Equal(t, owner.ID, invalidator.accounts[0].ID)
				require.True(t, s.isOpenAIAccountRuntimeBlocked(owner))
			} else {
				require.Zero(t, repo.applied)
				require.Empty(t, invalidator.accounts)
			}
			require.False(t, s.isOpenAIAccountRuntimeBlocked(shadow), "调度/用量仍属于shadow，凭据健康不得写shadow")
		})
	}
}
