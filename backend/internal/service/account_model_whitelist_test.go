package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type whitelistRepo struct {
	AccountRepository
	applied map[string]string
	calls   int
}

func (r *whitelistRepo) ApplyAccountModelWhitelist(_ context.Context, _ *Account, mapping map[string]string) error {
	r.calls++
	r.applied = mapping
	return nil
}

func TestWhitelistCallerUsesCompleteAuthenticatedCatalogAndPreservesAliases(t *testing.T) {
	for _, body := range []string{`{"data":[{"id":"new-model"}]}`, `{"data":[{"id":"new-model"}],"has_more":true}`, `{"data":[]}`} {
		repo := &whitelistRepo{}
		upstream := &httpUpstreamRecorder{responses: []*http.Response{{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}}}
		svc := &AccountTestService{accountRepo: repo, httpUpstream: upstream, cfg: upstreamModelSyncTestConfig()}
		account := &Account{ID: 20, Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "synthetic", "base_url": "https://example.test", "model_mapping": map[string]any{"public-alias": "new-model"}}}
		result, err := svc.SyncUpstreamModelWhitelist(context.Background(), account)
		if strings.Contains(body, "has_more") || strings.Contains(body, "[]") {
			require.Error(t, err)
			require.Zero(t, repo.calls)
		} else {
			require.NoError(t, err)
			require.NotNil(t, result.Applied)
			require.True(t, *result.Applied)
			require.NotNil(t, result.Changed)
			require.True(t, *result.Changed)
			require.Equal(t, 1, repo.calls)
			require.Equal(t, "new-model", repo.applied["public-alias"])
		}
	}
}
