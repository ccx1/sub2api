//go:build unit

package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAPIKeyAccountCatalogEmptyDoesNotRestorePlatformDefaults(t *testing.T) {
	for _, platform := range []string{service.PlatformOpenAI, service.PlatformAnthropic, service.PlatformGemini, service.PlatformGrok, service.PlatformComposite} {
		t.Run(platform, func(t *testing.T) {
			groupID := int64(42)
			repo := &gatewayModelsAccountRepoStub{byGroup: map[int64][]service.Account{groupID: {{ID: 8, Platform: service.PlatformOpenAI, GroupIDs: []int64{groupID},
				Credentials: map[string]any{"model_mapping": map[string]any{"outside-model": "outside-model"}}}}}}
			h := newGatewayModelsHandlerForTest(repo)
			key := &service.APIKey{ID: 1, AllowedAccountIDs: []int64{7}, GroupID: &groupID, Group: &service.Group{ID: groupID, Platform: platform}}
			for _, codex := range []bool{false, true} {
				recorder := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(recorder)
				c.Request = httptest.NewRequest(http.MethodGet, "/v1/models", nil)
				c.Request = c.Request.WithContext(service.WithAPIKeyAccountConstraint(c.Request.Context(), key))
				c.Set(string(middleware.ContextKeyAPIKey), key)
				if codex {
					h.CodexModels(c)
				} else {
					h.Models(c)
				}
				require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
				var body struct {
					Data   []json.RawMessage `json:"data"`
					Models []json.RawMessage `json:"models"`
				}
				require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
				require.Empty(t, body.Data, recorder.Body.String())
				require.Empty(t, body.Models, recorder.Body.String())
			}
		})
	}
}
