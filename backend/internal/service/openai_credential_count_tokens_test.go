//go:build unit

package service

import (
	"context"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type credentialCountRotateUpstream struct {
	HTTPUpstream
	repo   *credentialHealthTestRepo
	bearer string
	calls  int
	rotate bool
}

func (u *credentialCountRotateUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	u.calls++
	u.bearer = req.Header.Get("Authorization")
	if u.rotate {
		next := *u.repo.row
		next.Credentials = maps.Clone(next.Credentials)
		next.Credentials["access_token"] = "new-owner-token"
		next.UpdatedAt = next.UpdatedAt.Add(time.Second)
		u.repo.row = &next
	}
	return &http.Response{StatusCode: 401, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"error":{"code":"invalid_token"}}`))}, nil
}
func (u *credentialCountRotateUpstream) DoWithTLS(req *http.Request, p string, id int64, n int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, p, id, n)
}

func TestIssue1126CountTokensFreezesShadowCredentialOwner(t *testing.T) {
	for _, anthropic := range []bool{false, true} {
		for _, rotate := range []bool{false, true} {
			name := "native"
			if anthropic {
				name = "anthropic"
			}
			if rotate {
				name += "/rotated"
			}
			t.Run(name, func(t *testing.T) {
				owner := wsSSETestAccount()
				owner.UpdatedAt = time.Now()
				owner.Credentials["refresh_token"] = "fixture-refresh"
				shadow := &Account{ID: 702, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, ParentAccountID: &owner.ID}
				repo := &credentialHealthTestRepo{row: owner}
				upstream := &credentialCountRotateUpstream{repo: repo, rotate: rotate}
				s := &OpenAIGatewayService{cfg: &config.Config{}, accountRepo: repo, httpUpstream: upstream}
				s.rateLimitService = NewRateLimitService(repo, nil, s.cfg, nil, nil)
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request = httptest.NewRequest(http.MethodPost, "/tokens", nil)
				var err error
				if anthropic {
					err = s.ForwardCountTokensAsAnthropic(context.Background(), c, shadow, []byte(`{"model":"gpt-5.1","messages":[{"role":"user","content":"task"}]}`), "")
				} else {
					err = s.ForwardResponsesInputTokens(context.Background(), c, shadow, []byte(`{"model":"gpt-5.1","input":"task"}`))
				}
				require.Error(t, err)
				require.Equal(t, 1, upstream.calls)
				require.Equal(t, "Bearer "+owner.GetOpenAIAccessToken(), upstream.bearer)
				if rotate {
					require.Zero(t, repo.applied)
				} else {
					require.Equal(t, 1, repo.applied)
					require.False(t, repo.mutation.Permanent)
				}
				require.Equal(t, int64(702), shadow.ID)
				require.Empty(t, shadow.Credentials)
			})
		}
	}
}

func TestIssue1126CredentialHealthNoSnapshotAndWriteFailureAreScoped(t *testing.T) {
	a := wsSSETestAccount()
	a.UpdatedAt = time.Now()
	repo := &credentialHealthTestRepo{row: a}
	s := &OpenAIGatewayService{cfg: &config.Config{}}
	rates := NewRateLimitService(repo, nil, s.cfg, nil, nil)
	rates.SetAccountRuntimeBlocker(s)
	handled, changed := rates.handleOpenAICredentialHealth(context.Background(), a, nil, []byte(`{"error":{"code":"token_revoked"}}`))
	require.True(t, handled)
	require.False(t, changed)
	require.Zero(t, repo.calls)
	repo.writeErr = errors.New("fixture database unavailable")
	ctx := context.WithValue(context.Background(), openAICredentialHealthOwnerKey{}, frozenOpenAICredentialOwner(a.ID, a))
	handled, changed = rates.handleOpenAICredentialHealth(ctx, a, nil, []byte(`{"error":{"code":"token_revoked"}}`))
	require.True(t, handled)
	require.False(t, changed)
	require.True(t, s.isOpenAIAccountRuntimeBlocked(a))
	newer := *a
	newer.Credentials = maps.Clone(a.Credentials)
	newer.Credentials["access_token"] = "newer"
	require.False(t, s.isOpenAIAccountRuntimeBlocked(&newer), "数据库写失败的guard只阻旧凭据指纹")
}
