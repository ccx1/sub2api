//go:build unit

package service

import (
	"bytes"
	"context"
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestRecoveryPluginCannotInheritNativeOwnership(t *testing.T) {
	svc := &OpenAIGatewayService{cfg: &config.Config{}}
	account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: map[string]any{"access_token": "synthetic"}}
	issue715LearnRoute(t, svc, account, issue715OpaqueBody)
	c, _ := newTurnStateTestContext(t, 715, "fixture-session")
	c.Set("api_key", &APIKey{ID: 715, AllowLongContext: true, GroupID: int64Ptr(715)})
	ctx := svc.WithOpenAIAgentMessageRecovery(context.Background(), c, []byte(issue715OpaqueBody), "fixture-session", "gpt-6-astra")
	require.True(t, openAIAgentRecoveryBound(ctx))
	svc.pluginManager = &PluginManager{}
	svc.pluginManager.route.Store(&pluginRoute{pluginID: 9, rolloutPercent: 100})
	require.Error(t, svc.checkOpenAIAgentRecoveryDispatch(ctx, c, account, []byte(issue715OpaqueBody)))
	req, err := http.NewRequest(http.MethodPost, "https://native.example/v1/responses", bytes.NewBufferString(issue715OpaqueBody))
	require.NoError(t, err)
	_, err = svc.prepareOpenAIAgentRecoveryAttempt(ctx, account, req)
	require.Error(t, err)
	unknown := svc.WithOpenAIAgentMessageRecovery(context.Background(), c, []byte(issue715OpaqueBody), "new-task", "gpt-6-astra")
	finish, err := svc.prepareOpenAIAgentRecoveryAttempt(unknown, account, req)
	require.NoError(t, err)
	finish(true)
	require.Nil(t, openAIAgentRecoveryFromContext(unknown).delivery, "plugin requests cannot mint native delivery evidence")
}
