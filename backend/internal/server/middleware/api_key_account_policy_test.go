package middleware

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAPIKeyAccountPolicyQueueAndWSTurnRequiresNewAdmission(t *testing.T) {
	initial := queueAuthTestKey(service.StatusActive, 1)
	initial.AllowedAccountIDs = []int64{7, 8}
	identity := captureAPIKeyQueueIdentity(initial)
	current := queueAuthTestKey(service.StatusActive, 1)
	current.AllowedAccountIDs = []int64{8, 7}
	require.False(t, apiKeyQueueCoreIdentityChanged(identity, current))
	repo := &stubApiKeyRepo{getByKey: func(context.Context, string) (*service.APIKey, error) { return current, nil }}
	svc := service.NewAPIKeyService(repo, nil, nil, nil, nil, nil, &config.Config{})
	revalidate := newAPIKeyQueueAuthRevalidator(svc, initial.Key, "", initial)
	for _, changed := range [][]int64{{7}, {9}, {}} {
		current.AllowedAccountIDs = changed
		require.True(t, apiKeyQueueCoreIdentityChanged(identity, current))
		_, err := revalidate(context.Background())
		require.Error(t, err)
		var rejected *service.APIKeyQueueAuthRejectedError
		require.ErrorAs(t, err, &rejected)
	}
	initial.AllowedAccountIDs[0] = 99
	require.Equal(t, []int64{7, 8}, identity.allowedAccountIDs)
}
