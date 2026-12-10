//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestRanxiQQIdentityDatabaseContract(t *testing.T) {
	ctx := context.Background()
	tx := testEntTx(t)
	client := tx.Client()
	for _, provider := range []string{"qq", "dingtalk", "google", "github", "oidc", "linuxdo", "wechat", "email"} {
		t.Run(provider, func(t *testing.T) {
			id := uuid.NewString()
			user, err := client.User.Create().SetEmail(id + "@example.test").SetPasswordHash("fixture").SetSignupSource(provider).Save(ctx)
			require.NoError(t, err)
			identity, err := client.AuthIdentity.Create().SetUserID(user.ID).SetProviderType(provider).SetProviderKey("fixture-app").SetProviderSubject(id).Save(ctx)
			require.NoError(t, err)
			_, err = client.AuthIdentityChannel.Create().SetIdentityID(identity.ID).SetProviderType(provider).SetProviderKey("fixture-app").SetChannel("web").SetChannelAppID("fixture-app").SetChannelSubject(id).Save(ctx)
			require.NoError(t, err)
			_, err = client.PendingAuthSession.Create().SetSessionToken(id).SetIntent("login").SetProviderType(provider).SetProviderKey("fixture-app").SetProviderSubject(id).SetExpiresAt(time.Now().Add(time.Minute)).Save(ctx)
			require.NoError(t, err)
		})
	}
}
