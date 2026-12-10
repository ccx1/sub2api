//go:build unit

package middleware

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type runtimeGroupsRepo struct {
	service.GroupRepository
	groups map[int64]*service.Group
}

func (r runtimeGroupsRepo) GetByIDLite(_ context.Context, id int64) (*service.Group, error) {
	g := r.groups[id]
	if g == nil {
		return nil, service.ErrGroupNotFound
	}
	return g, nil
}

type runtimeGroupPolicy struct{ enabled bool }

func (p runtimeGroupPolicy) APIKeyMultiGroupEnabled(context.Context) (bool, error) {
	return p.enabled, nil
}

type runtimeGroupRouter struct{}

func (runtimeGroupRouter) ProbeAPIKeyGroup(context.Context, *service.Group, string, string) (service.APIKeyGroupAvailability, error) {
	return service.APIKeyGroupAvailability{Available: true}, nil
}

func multiGroupAuthFixture(enabled bool) (*service.APIKeyService, *service.APIKey, map[int64]*service.Group, *config.Config) {
	groups := map[int64]*service.Group{1: {ID: 1, Status: service.StatusActive, Platform: service.PlatformOpenAI, RateMultiplier: 1, Hydrated: true},
		2: {ID: 2, Status: service.StatusActive, Platform: service.PlatformOpenAI, RateMultiplier: .2, Hydrated: true}}
	key := &service.APIKey{ID: 7, UserID: 8, Key: "multigroup-auth-fixture", Status: service.StatusActive, GroupID: &groups[1].ID, Group: groups[1],
		GroupIDs: []int64{1, 2}, AllowLongContext: true, User: &service.User{ID: 8, Status: service.StatusActive, Balance: 10}}
	repo := &stubApiKeyRepo{getByKey: func(context.Context, string) (*service.APIKey, error) { copy := *key; return &copy, nil }}
	cfg := &config.Config{}
	svc := service.NewAPIKeyService(repo, nil, runtimeGroupsRepo{groups: groups}, nil, nil, nil, cfg)
	svc.SetGroupPolicy(runtimeGroupPolicy{enabled})
	svc.SetGroupRouter(runtimeGroupRouter{})
	return svc, key, groups, cfg
}

func TestMultiGroupAuthSelectsBeforePrimaryAvailabilityAndRetainsBody(t *testing.T) {
	svc, key, groups, cfg := multiGroupAuthFixture(true)
	groups[1].Status = service.StatusDisabled
	r := gin.New()
	r.Use(gin.HandlerFunc(NewAPIKeyAuthMiddleware(svc, nil, cfg)))
	r.POST("/v1/responses", func(c *gin.Context) {
		selected, ok := GetAPIKeyFromContext(c)
		require.True(t, ok)
		require.EqualValues(t, 2, *selected.GroupID)
		body, err := io.ReadAll(c.Request.Body)
		require.NoError(t, err)
		require.JSONEq(t, `{"model":"gpt-5","input":"hello"}`, string(body))
		c.Status(204)
	})
	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gpt-5","input":"hello"}`))
	req.Header.Set("Authorization", "Bearer "+key.Key)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, 204, w.Code, w.Body.String())
	require.EqualValues(t, 1, *key.GroupID)
}

func TestMultiGroupAuthDisabledUsesPrimaryAndQueuePinCannotSwitch(t *testing.T) {
	svc, key, _, cfg := multiGroupAuthFixture(false)
	r := gin.New()
	r.Use(gin.HandlerFunc(NewAPIKeyAuthMiddleware(svc, nil, cfg)))
	r.POST("/v1/responses", func(c *gin.Context) {
		got, _ := GetAPIKeyFromContext(c)
		require.EqualValues(t, 1, *got.GroupID)
		c.Status(204)
	})
	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gpt-5"}`))
	req.Header.Set("Authorization", "Bearer "+key.Key)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, 204, w.Code, w.Body.String())
	require.Equal(t, []int64{1, 2}, key.GroupIDs)
	svc.SetGroupPolicy(runtimeGroupPolicy{true})
	initial, err := svc.PinAPIKeyGroup(context.Background(), key, 2)
	require.NoError(t, err)
	lookup := pinnedAPIKeyLookup(svc, func(context.Context, string) (*service.APIKey, error) { return key, nil }, initial)
	got, err := lookup(context.Background(), key.Key)
	require.NoError(t, err)
	require.EqualValues(t, 2, *got.GroupID)
	svc.SetGroupPolicy(runtimeGroupPolicy{false})
	_, err = lookup(context.Background(), key.Key)
	require.Error(t, err)
}

type noReadGroupUpload struct{ reads int }

func (r *noReadGroupUpload) Read([]byte) (int, error) { r.reads++; return 0, io.EOF }
func (*noReadGroupUpload) Close() error               { return nil }
func TestMultiGroupAuthDoesNotBufferFilesBeforeAdmission(t *testing.T) {
	svc, key, groups, cfg := multiGroupAuthFixture(true)
	groups[2].Platform = service.PlatformDeepseek
	r := gin.New()
	r.Use(gin.HandlerFunc(NewAPIKeyAuthMiddleware(svc, nil, cfg)))
	r.POST("/v1/files", func(c *gin.Context) {
		got, _ := GetAPIKeyFromContext(c)
		require.EqualValues(t, 2, *got.GroupID)
		c.Status(204)
	})
	body := &noReadGroupUpload{}
	req := httptest.NewRequest(http.MethodPost, "/v1/files", nil)
	req.Body = body
	req.Header.Set("Authorization", "Bearer "+key.Key)
	req.Header.Set("Content-Type", "multipart/form-data; boundary=fixture")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, 204, w.Code, w.Body.String())
	require.Zero(t, body.reads)
}

func TestMultiGroupAuthSkipsGroupsWithoutSpecialEndpoint(t *testing.T) {
	for _, path := range []string{"/v1/tts", "/v1/web_search", "/v1/videos/edits", "/v1/videos/extensions", "/v1/live"} {
		t.Run(path, func(t *testing.T) {
			svc, key, groups, cfg := multiGroupAuthFixture(true)
			groups[1].RateMultiplier = .01
			if path == "/v1/live" {
				groups[1].AllowLive = false
				groups[2].AllowLive = true
			} else {
				groups[2].Platform = service.PlatformGrok
			}
			r := gin.New()
			r.Use(gin.HandlerFunc(NewAPIKeyAuthMiddleware(svc, nil, cfg)))
			r.POST(path, func(c *gin.Context) {
				got, _ := GetAPIKeyFromContext(c)
				require.EqualValues(t, 2, *got.GroupID)
				c.Status(204)
			})
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"model":"gpt-5"}`))
			req.Header.Set("Authorization", "Bearer "+key.Key)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			require.Equal(t, 204, w.Code, w.Body.String())
		})
	}
}

func TestMultiGroupAuthFiltersImageIntentAndMessagesDispatch(t *testing.T) {
	for _, tc := range []struct {
		path, body string
		wantGroup  int64
	}{
		{"/v1/responses", `{"model":"gpt-5","tools":[{"type":"image_generation"}]}`, 2},
		{"/v1/messages", `{"model":"claude-sonnet-4-5"}`, 2},
		{"/v1/images/batches", `{"model":"gemini-2.5-flash-image","items":[{"prompt":"test"}]}`, 2},
		{"/v1/responses", `{"model":"gpt-5","tools":[{"type":"namespace","name":"image_gen","tools":[]}]}`, 1},
	} {
		t.Run(tc.path, func(t *testing.T) {
			svc, key, groups, cfg := multiGroupAuthFixture(true)
			groups[1].RateMultiplier = .01
			groups[2].AllowMessagesDispatch = true
			groups[2].AllowImageGeneration = true
			if tc.path == "/v1/images/batches" {
				groups[2].Platform = service.PlatformGemini
				groups[2].AllowBatchImageGeneration = true
			}
			r := gin.New()
			r.Use(gin.HandlerFunc(NewAPIKeyAuthMiddleware(svc, nil, cfg)))
			r.POST(tc.path, func(c *gin.Context) {
				got, _ := GetAPIKeyFromContext(c)
				require.EqualValues(t, tc.wantGroup, *got.GroupID)
				c.Status(204)
			})
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Authorization", "Bearer "+key.Key)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			require.Equal(t, 204, w.Code, w.Body.String())
		})
	}
}
