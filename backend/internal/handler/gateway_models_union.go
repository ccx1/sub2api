package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	middleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type groupCatalogCapture struct {
	gin.ResponseWriter
	header http.Header
	status int
	bytes.Buffer
}

func (w *groupCatalogCapture) Header() http.Header    { return w.header }
func (w *groupCatalogCapture) WriteHeader(status int) { w.status = status }
func (w *groupCatalogCapture) WriteHeaderNow() {
	if w.status == 0 {
		w.status = http.StatusOK
	}
}
func (w *groupCatalogCapture) Write(data []byte) (int, error) {
	w.WriteHeaderNow()
	return w.Buffer.Write(data)
}
func (w *groupCatalogCapture) WriteString(data string) (int, error) { return w.Write([]byte(data)) }
func (w *groupCatalogCapture) Written() bool                        { return w.Buffer.Len() > 0 }
func (w *groupCatalogCapture) Status() int {
	if w.status == 0 {
		return http.StatusOK
	}
	return w.status
}
func (w *groupCatalogCapture) Size() int { return w.Buffer.Len() }

func (h *GatewayHandler) multiGroupModels(c *gin.Context, groups []*service.APIKey) {
	if key, ok := middleware.GetAPIKeyFromContext(c); ok && key.ConcurrencyLimit > 0 {
		latest, err := h.apiKeyService.GetByKeyUncached(c.Request.Context(), key.Key)
		if err != nil || latest == nil || latest.ID != key.ID || latest.User == nil ||
			!latest.IsActive() || !latest.User.IsActive() || latest.IsExpired() || latest.IsQuotaExhausted() {
			writeOpenAIModelsError(c, http.StatusForbidden, "permission_error", "Model listing authorization changed")
			return
		}
		groups, err = h.apiKeyService.ModelListingGroups(c.Request.Context(), latest, func(candidate *service.APIKey) bool {
			return middleware.AllowsAPIKeyModelListingGroup(c, candidate)
		})
		if err != nil {
			writeOpenAIModelsError(c, http.StatusServiceUnavailable, "api_error", "Model listing authorization unavailable")
			return
		}
	}
	groups = append([]*service.APIKey(nil), groups...)
	sort.Slice(groups, func(i, j int) bool { return groups[i].Group.ID < groups[j].Group.ID })
	entries := make(map[string]json.RawMessage)
	for _, key := range groups {
		capture := &groupCatalogCapture{ResponseWriter: c.Writer, header: make(http.Header)}
		sub := c.Copy()
		sub.Writer = capture
		ctx := service.WithoutCompositeRouteContext(c.Request.Context())
		ctx = service.WithAPIKeyGroupConstraint(ctx, key)
		ctx = context.WithValue(ctx, ctxkey.Group, key.Group)
		ctx = service.WithHeaderOverrideRequestScope(ctx, key.UserID, key.ID, key.GroupID)
		sub.Request = c.Request.Clone(ctx)
		// 分组 ETag 不能验证聚合目录，且清理条件头不得修改原请求。
		sub.Request.Header.Del("If-None-Match")
		sub.Request.Header.Del("If-Modified-Since")
		sub.Set(string(middleware.ContextKeyAPIKey), key)
		h.singleGroupModels(sub)
		var catalog struct {
			Data []json.RawMessage `json:"data"`
		}
		if capture.status != http.StatusOK || json.Unmarshal(capture.Bytes(), &catalog) != nil || catalog.Data == nil {
			writeOpenAIModelsError(c, http.StatusServiceUnavailable, "api_error", "Model discovery is temporarily unavailable")
			return
		}
		for _, raw := range catalog.Data {
			var entry struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(raw, &entry) != nil || strings.TrimSpace(entry.ID) == "" {
				writeOpenAIModelsError(c, http.StatusBadGateway, "upstream_error", "Invalid model catalogue")
				return
			}
			if _, exists := entries[entry.ID]; !exists {
				entries[entry.ID] = raw
			}
		}
	}
	ids := make([]string, 0, len(entries))
	for id := range entries {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	models := make([]json.RawMessage, 0, len(ids))
	for _, id := range ids {
		models = append(models, entries[id])
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"object": "list", "data": models})
}
