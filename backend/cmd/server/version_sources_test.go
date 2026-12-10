package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type offlineBuildReleaseClient struct{ service.GitHubReleaseClient }

func (offlineBuildReleaseClient) FetchLatestRelease(context.Context, string) (*service.GitHubRelease, error) {
	return nil, errors.New("offline build-version fixture")
}

func TestEmbeddedVersionSourcesReachVersionAPI(t *testing.T) {
	local, ranxi := strings.TrimSpace(embeddedVersion), strings.TrimSpace(embeddedRanxiVersion)
	require.Regexp(t, `^\d+\.\d+\.\d+\.\d+$`, local)
	require.Regexp(t, `^\d+\.\d+\.\d+$`, ranxi)
	info := provideServiceBuildInfo(handler.BuildInfo{Version: local, RanxiVersion: ranxi, BuildType: BuildType})
	update := service.ProvideUpdateService(nil, offlineBuildReleaseClient{}, info)
	h := admin.NewSystemHandler(update, nil)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/version", h.GetVersion)
	r.GET("/check-updates", h.CheckUpdates)
	for _, path := range []string{"/version", "/check-updates"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusOK, w.Code)
		var response struct {
			Data struct {
				Version        string                     `json:"version"`
				CurrentVersion string                     `json:"current_version"`
				HasUpdate      bool                       `json:"has_update"`
				Ranxi          *service.VersionSourceInfo `json:"ranxi"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
		if path == "/version" {
			require.Equal(t, local, response.Data.Version)
			continue
		}
		require.Equal(t, local, response.Data.CurrentVersion)
		require.NotNil(t, response.Data.Ranxi)
		require.Equal(t, ranxi, response.Data.Ranxi.CurrentVersion)
		require.False(t, response.Data.HasUpdate)
	}
}
