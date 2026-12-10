//go:build unit

package bepusdt

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/v03413/bepusdt/app/model"
)

func TestCollectionSecretsEncryptedAndMasked(t *testing.T) {
	cleanup, err := InitializeForTest(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(cleanup)
	const secret = "private-test-rpc-key"
	require.NoError(t, SaveSettings(context.Background(), map[string]string{"rpc_endpoint_tron_grid_api_key": secret}))
	var stored model.Conf
	require.NoError(t, model.Db.Where("k = ?", model.RpcEndpointTronGridApiKey).First(&stored).Error)
	require.NotContains(t, stored.V, secret)
	require.Contains(t, stored.V, "bep-secret-v1:")
	require.Equal(t, secret, model.GetC(model.RpcEndpointTronGridApiKey))
	values, configured, err := PublicSettings()
	require.NoError(t, err)
	require.True(t, configured["rpc_endpoint_tron_grid_api_key"])
	require.NotContains(t, values, "rpc_endpoint_tron_grid_api_key")
	var token model.Conf
	require.NoError(t, model.Db.Where("k = ?", model.ApiAuthToken).First(&token).Error)
	require.Contains(t, token.V, "bep-secret-v1:")
}

func TestCollectionMissingEncryptionRejectsSecretWrite(t *testing.T) {
	cleanup, err := InitializeForTest(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(cleanup)
	secretStore.Lock()
	old := secretStore.encryptor
	secretStore.encryptor = nil
	secretStore.Unlock()
	t.Cleanup(func() { SetSecretEncryptor(old) })
	err = SaveSettings(context.Background(), map[string]string{"rpc_endpoint_tron_grid_api_key": "private-test-rpc-key"})
	require.ErrorContains(t, err, "encryption is not configured")
}

func TestCollectionPublicDiagnosticsHideNodeSecrets(t *testing.T) {
	require.Equal(t, "request https://rpc.example failed", publicDiagnostic("request https://user:password@rpc.example/private-key?token=secret failed"))
}
