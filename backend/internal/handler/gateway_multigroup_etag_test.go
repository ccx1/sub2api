package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func multiGroupETagFixture() (*OpenAIGatewayHandler, []*service.APIKey, *codexModelsPinnedHTTPUpstream) {
	upstream := &codexModelsPinnedHTTPUpstream{bodies: map[int64]string{
		2: `{"data":[{"id":"shared","owned_by":"primary"},{"id":"a-only"}]}`,
		3: `{"data":[{"id":"shared","owned_by":"extra"},{"id":"b-only"}]}`,
	}}
	codex := newPinnedCodexTestHandler([]service.Account{
		newPinnedCodexAccount(2, service.StatusActive, true, false),
		newPinnedCodexAccount(3, service.StatusActive, true, false),
	}, upstream, 3)
	keys := make([]*service.APIKey, 0, 2)
	for index, accountID := range []int64{2, 3} {
		group := &service.Group{ID: int64(91 + index), Name: []string{"primary", "extra"}[index], Platform: service.PlatformOpenAI,
			CodexModelsManifestConfig: service.GroupCodexModelsManifestConfig{Enabled: true, AccountIDs: []int64{accountID}}}
		keys = append(keys, &service.APIKey{ID: 50, UserID: 7, GroupID: &group.ID,
			GroupIDs: []int64{91, 92}, Group: group})
	}
	return codex, keys, upstream
}

func TestMultiGroupModelsIgnoresPerGroupETagWithoutMutatingRequest(t *testing.T) {
	codex, keys, upstream := multiGroupETagFixture()
	h := &GatewayHandler{openAIGatewayService: codex.gatewayService, maxAccountSwitches: 3}
	for _, key := range keys {
		first := performOrdinaryPinnedModelsRequest(t, codex, key.Group, "/v1/models", "")
		require.Equal(t, http.StatusOK, first.Code, first.Body.String())
		etag := first.Header().Get("ETag")
		require.NotEmpty(t, etag)
		conditional := performOrdinaryPinnedModelsRequest(t, codex, key.Group, "/v1/models", etag)
		require.Equal(t, http.StatusNotModified, conditional.Code)
		require.Empty(t, conditional.Body.String())
		t.Run(key.Group.Name, func(t *testing.T) {
			c, recorder := newKeyBillingContext(keys[0])
			request := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
			request.Header.Set("If-None-Match", etag)
			request.Header.Set("If-Modified-Since", "Wed, 09 Dec 2026 12:00:00 GMT")
			request.Header["X-Request-Metadata"] = []string{"first", "second"}
			originalHeaders := request.Header.Clone()
			c.Request = request
			h.multiGroupModels(c, []*service.APIKey{keys[1], keys[0]})
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
			require.Equal(t, "no-store", recorder.Header().Get("Cache-Control"))
			require.Empty(t, recorder.Header().Get("ETag"))
			require.Equal(t, []string{"a-only", "b-only", "shared"}, ordinaryPinnedModelIDs(t, recorder))
			var response gatewayModelsResponseForTest
			require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
			require.Equal(t, "primary", response.Data[2].OwnedBy)
			require.Same(t, request, c.Request)
			require.Equal(t, originalHeaders, request.Header)
		})
	}
	require.Equal(t, []int64{2, 3}, upstream.accountIDs(), "conditional aggregation must reuse complete cached catalogues")
}
