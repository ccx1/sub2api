//go:build unit

package service

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestGrokBackgroundCatalogSyncKeepsCallerExtra(t *testing.T) {
	account := grokOAuthModelSyncTestAccount("https://cli-chat-proxy.grok.com/v1")
	account.ID = 971235
	account.Extra = map[string]any{"note": "caller"}
	repo := newGrokCatalogMemoryRepo(account)
	upstream := newGrokCatalogUpstream(http.StatusOK, `{"data":[{"id":"grok-4.7"}]}`, http.StatusOK, `{}`)
	svc := &GrokQuotaService{accountRepo: repo, httpUpstream: upstream, cfg: upstreamModelSyncTestConfig()}

	svc.scheduleGrokObservedModelsSync(account)
	require.Eventually(t, func() bool {
		_, active := grokObservedModelsFlight.Load(account.ID)
		return !active
	}, 3*time.Second, time.Millisecond)

	stored, err := repo.GetByID(context.Background(), account.ID)
	require.NoError(t, err)
	require.Equal(t, []string{"grok-4.7"}, parseGrokObservedModels(stored.Extra).Models)
	require.Equal(t, map[string]any{"note": "caller"}, account.Extra)
	require.Len(t, upstream.modelsRequests(), 1)
}
