//go:build unit

package routes

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

const videoFeatureTaskID = "1489f9a5-08cb-408e-9549-5ca9a0842ee0"

type videoFeatureSettingsRepo struct {
	service.SettingRepository
	value string
	err   error
}

func (r *videoFeatureSettingsRepo) GetValue(_ context.Context, key string) (string, error) {
	if key != service.SettingKeyVideoTasksEnabled {
		return "", service.ErrSettingNotFound
	}
	return r.value, r.err
}

type videoFeatureTaskRepo struct {
	service.VideoTaskRepository
	calls int
}

func (r *videoFeatureTaskRepo) List(context.Context, service.VideoTaskFilter) ([]service.VideoTask, int64, error) {
	r.calls++
	return []service.VideoTask{}, 0, nil
}

func (r *videoFeatureTaskRepo) Get(context.Context, int64, string) (*service.VideoTask, error) {
	r.calls++
	return &service.VideoTask{ID: videoFeatureTaskID, UserID: 42}, nil
}

func (r *videoFeatureTaskRepo) KeyOptions(context.Context, int64) ([]service.VideoTaskKeyOption, error) {
	r.calls++
	return []service.VideoTaskKeyOption{}, nil
}

func videoFeatureRouter(settings *service.SettingService, repo *videoFeatureTaskRepo) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	group := router.Group("/api/v1", func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 42})
	})
	registerVideoTaskRoutes(group, handler.NewVideoTaskHandler(repo), nil, settings)
	return router
}

func videoFeatureRequests() []string {
	return []string{"/api/v1/video-tasks", "/api/v1/video-tasks/keys", "/api/v1/video-tasks/" + videoFeatureTaskID,
		"/api/v1/video-tasks/" + videoFeatureTaskID + "/outputs/content/content"}
}

func TestVideoTaskFeatureGateFailsClosedBeforeTaskReads(t *testing.T) {
	for _, state := range []videoFeatureSettingsRepo{{}, {value: "false"}, {value: "TRUE"}, {value: "1"},
		{value: "true", err: errors.New("settings unavailable")}} {
		repo := &videoFeatureTaskRepo{}
		settings := service.NewSettingService(&state, &config.Config{})
		router := videoFeatureRouter(settings, repo)
		for _, path := range videoFeatureRequests() {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			require.Equal(t, http.StatusNotFound, rec.Code, path)
			require.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
		}
		require.Zero(t, repo.calls)
	}
	repo := &videoFeatureTaskRepo{}
	router := videoFeatureRouter(nil, repo)
	for _, path := range videoFeatureRequests() {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusNotFound, rec.Code)
	}
	require.Zero(t, repo.calls)
}

func TestVideoTaskFeatureGateTracksToggleWithoutRestart(t *testing.T) {
	state := &videoFeatureSettingsRepo{}
	repo := &videoFeatureTaskRepo{}
	router := videoFeatureRouter(service.NewSettingService(state, &config.Config{}), repo)
	for _, enabled := range []bool{false, true, false} {
		state.value = "false"
		if enabled {
			state.value = "true"
		}
		repo.calls = 0
		for i, path := range videoFeatureRequests() {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			want := http.StatusNotFound
			if enabled {
				want = http.StatusOK
				if i == 3 {
					want = http.StatusServiceUnavailable
				}
			}
			require.Equal(t, want, rec.Code, rec.Body.String())
		}
		if enabled {
			require.Equal(t, 4, repo.calls)
		} else {
			require.Zero(t, repo.calls)
		}
	}
}
