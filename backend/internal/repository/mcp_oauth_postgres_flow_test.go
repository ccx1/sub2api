//go:build unit

package repository

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type postgresMCPUsers struct {
	service.UserRepository
	db *sql.DB
}

func (r postgresMCPUsers) GetByID(ctx context.Context, id int64) (*service.User, error) {
	user := &service.User{}
	err := r.db.QueryRowContext(ctx, `SELECT id,email,password_hash,status,role,updated_at FROM users WHERE id=$1`, id).
		Scan(&user.ID, &user.Email, &user.PasswordHash, &user.Status, &user.Role, &user.UpdatedAt)
	return user, err
}

type postgresMCPSigning struct {
	service.MCPOAuthRepository
	key []byte
}

func (r postgresMCPSigning) ClientIDKey(context.Context) ([]byte, error) { return r.key, nil }

func TestMCPOAuthPostgresAuthorizationConcurrencyAndRefreshReplay(t *testing.T) {
	db := scopedAdminKeyTestDB(t)
	_, err := db.Exec(`ALTER TABLE users ADD COLUMN deleted_at TIMESTAMPTZ,
		ADD COLUMN email TEXT NOT NULL DEFAULT 'owner@example.test',
		ADD COLUMN password_hash TEXT NOT NULL DEFAULT 'fixture-hash',
		ADD COLUMN status TEXT NOT NULL DEFAULT 'active',
		ADD COLUMN role TEXT NOT NULL DEFAULT 'admin',
		ADD COLUMN updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()`)
	require.NoError(t, err)
	migration, err := os.ReadFile(filepath.Join("..", "..", "migrations", "295_mcp_oauth.sql"))
	require.NoError(t, err)
	_, err = db.Exec(string(migration))
	require.NoError(t, err)
	repo := NewMCPOAuthRepository(nil, db)
	key := make([]byte, 64)
	_, err = rand.Read(key)
	require.NoError(t, err)
	oauth := service.NewMCPOAuthService(postgresMCPSigning{MCPOAuthRepository: repo, key: key}, postgresMCPUsers{db: db})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	const resource = "https://platform.example/api/v1/mcp"
	const callback = "https://client.example/callback"
	client, err := oauth.Register(ctx, service.MCPOAuthRegisterInput{ClientName: "Postgres fixture", RedirectURIs: []string{callback}, TokenEndpointAuthMethod: "none"})
	require.NoError(t, err)
	verifier := strings.Repeat("v", 64)
	challenge := sha256.Sum256([]byte(verifier))
	authorization := service.MCPOAuthAuthorizeInput{ResponseType: "code", ClientID: client.ClientID, RedirectURI: callback, Scope: "mcp", State: "fixture", Resource: resource, CodeChallenge: base64.RawURLEncoding.EncodeToString(challenge[:]), CodeChallengeMethod: "S256"}
	_, err = oauth.Preview(ctx, 9, authorization, resource)
	require.NoError(t, err)
	redirect, err := oauth.Decide(ctx, 9, service.MCPOAuthConsentInput{Authorization: authorization, Approved: true}, resource)
	require.NoError(t, err)
	location, err := url.Parse(redirect)
	require.NoError(t, err)
	input := service.MCPOAuthTokenInput{GrantType: "authorization_code", ClientID: client.ClientID, RedirectURI: callback, Code: location.Query().Get("code"), CodeVerifier: verifier, Resource: resource}
	start := make(chan struct{})
	issued := make(chan *service.MCPOAuthTokenResponse, 4)
	failures := make(chan error, 4)
	var workers sync.WaitGroup
	for range 4 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-start
			tokens, err := oauth.Token(ctx, input, resource)
			if err != nil {
				failures <- err
			} else {
				issued <- tokens
			}
		}()
	}
	close(start)
	workers.Wait()
	close(issued)
	close(failures)
	require.Len(t, issued, 1, "授权码必须只消费一次")
	require.Len(t, failures, 3)
	first := <-issued
	_, err = oauth.Authenticate(ctx, first.AccessToken)
	require.ErrorIs(t, err, service.ErrMCPOAuthInvalidToken, "并发重放也必须撤销获胜事务的凭证")
	grants, err := repo.ListGrants(ctx, 9)
	require.NoError(t, err)
	require.Len(t, grants, 1)
	require.NotNil(t, grants[0].RevokedAt)
	var count int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM mcp_oauth_credentials WHERE grant_id=$1`, grants[0].ID).Scan(&count))
	require.Equal(t, 2, count, "失败事务不能产生额外凭证")
	redirect, err = oauth.Decide(ctx, 9, service.MCPOAuthConsentInput{Authorization: authorization, Approved: true}, resource)
	require.NoError(t, err)
	location, err = url.Parse(redirect)
	require.NoError(t, err)
	input.Code = location.Query().Get("code")
	first, err = oauth.Token(ctx, input, resource)
	require.NoError(t, err)
	principal, err := oauth.Authenticate(ctx, first.AccessToken)
	require.NoError(t, err)
	require.True(t, principal.ReadOnly)
	refresh := service.MCPOAuthTokenInput{GrantType: "refresh_token", ClientID: client.ClientID, RefreshToken: first.RefreshToken}
	next, err := oauth.Token(ctx, refresh, resource)
	require.NoError(t, err)
	_, err = oauth.Authenticate(ctx, next.AccessToken)
	require.NoError(t, err)
	_, err = oauth.Token(ctx, refresh, resource)
	require.Error(t, err)
	grant, err := repo.GetGrant(ctx, principal.GrantID)
	require.NoError(t, err)
	require.NotNil(t, grant.RevokedAt)
	for _, token := range []string{first.AccessToken, next.AccessToken} {
		_, err = oauth.Authenticate(ctx, token)
		require.ErrorIs(t, err, service.ErrMCPOAuthInvalidToken)
	}
}
