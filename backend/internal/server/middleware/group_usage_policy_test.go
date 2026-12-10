//go:build unit

package middleware

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type usagePolicyMiddlewareSettings struct {
	service.SettingRepository
	raw string
	err error
}

func (s *usagePolicyMiddlewareSettings) GetValue(context.Context, string) (string, error) {
	return s.raw, s.err
}

func (s *usagePolicyMiddlewareSettings) set(t *testing.T, cfg service.GroupUsagePolicyConfig) {
	t.Helper()
	raw, err := json.Marshal(cfg)
	require.NoError(t, err)
	s.raw = string(raw)
}

type usagePolicyMiddlewareRepo struct {
	service.GroupUsagePolicyRepository
	usage service.GroupUsagePolicyUsage
	err   error
	calls int
}

func (s *usagePolicyMiddlewareRepo) Usage(context.Context, int64, int64, time.Time) (service.GroupUsagePolicyUsage, error) {
	s.calls++
	return s.usage, s.err
}

func (s *usagePolicyMiddlewareRepo) WindowTokens(context.Context, int64, int64, time.Time, time.Time) (int64, error) {
	return s.usage.Tokens, s.err
}

func (s *usagePolicyMiddlewareRepo) SaveAssessment(_ context.Context, _, _ int64, deadline time.Time, passed bool) error {
	s.usage.AssessedDeadline, s.usage.AssessmentPassed = &deadline, &passed
	return s.err
}

func usagePolicyMiddlewareFixture(t *testing.T, settings *usagePolicyMiddlewareSettings, repo *usagePolicyMiddlewareRepo, limit int) (*service.APIKeyService, *config.Config) {
	t.Helper()
	group := &service.Group{ID: 8, Status: service.StatusActive, Platform: service.PlatformOpenAI, RateMultiplier: 1}
	user := &service.User{ID: 11, Status: service.StatusActive, Role: service.RoleUser, Balance: 10}
	keyRepo := fakeAPIKeyRepo{getByKey: func(_ context.Context, credential string) (*service.APIKey, error) {
		if credential != "usage-policy-test" {
			return nil, service.ErrAPIKeyNotFound
		}
		return &service.APIKey{ID: 105, UserID: user.ID, Key: "usage-policy-test", Status: service.StatusActive,
			ConcurrencyLimit: limit, User: user, Group: group, GroupID: &group.ID}, nil
	}}
	cfg := &config.Config{RunMode: config.RunModeStandard}
	svc := service.NewAPIKeyService(keyRepo, nil, nil, nil, nil, nil, cfg)
	svc.SetGroupUsagePolicy(service.NewGroupUsagePolicyService(settings, nil, repo, nil))
	return svc, cfg
}

func TestGroupUsagePolicyMiddlewareBlocksExistingKeys(t *testing.T) {
	old := time.Now().UTC().Add(-90 * 24 * time.Hour)
	for _, google := range []bool{false, true} {
		for _, assessment := range []bool{false, true} {
			name := map[bool]string{false: "main", true: "google"}[google]
			name += map[bool]string{false: "/inactive", true: "/assessment_failed"}[assessment]
			t.Run(name, func(t *testing.T) {
				settings := &usagePolicyMiddlewareSettings{}
				policy := service.GroupUsagePolicyConfig{Enabled: true, WindowDays: 7,
					ThresholdM: 10, QualifiedRate: 0.5, IdleDays: 30, EnabledAt: &old}
				if assessment {
					policy.AssessmentDays, policy.IdleDays = 30, 0
				}
				settings.set(t, policy)
				repo := &usagePolicyMiddlewareRepo{usage: service.GroupUsagePolicyUsage{UserCreatedAt: old, LastUsedAt: &old}}
				svc, cfg := usagePolicyMiddlewareFixture(t, settings, repo, 0)
				r := gin.New()
				if google {
					r.Use(APIKeyAuthGoogle(svc, cfg))
				} else {
					r.Use(gin.HandlerFunc(NewAPIKeyAuthMiddleware(svc, nil, cfg)))
				}
				forwarded := false
				r.GET("/t", func(c *gin.Context) { forwarded = true; c.Status(http.StatusOK) })
				res := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodGet, "/t", nil)
				req.Header.Set("Authorization", "Bearer usage-policy-test")
				r.ServeHTTP(res, req)
				require.Equal(t, http.StatusForbidden, res.Code, res.Body.String())
				require.False(t, forwarded, "hidden existing keys must not reach the business handler")
				require.Contains(t, res.Body.String(), "管理员恢复")
				require.Positive(t, repo.calls)
			})
		}
	}
}

func TestGroupUsagePolicyMiddlewareDisabledAndAssessmentGrace(t *testing.T) {
	old := time.Now().UTC().Add(-60 * 24 * time.Hour)
	for _, google := range []bool{false, true} {
		for _, enabled := range []bool{false, true} {
			settings := &usagePolicyMiddlewareSettings{}
			settings.set(t, service.GroupUsagePolicyConfig{Enabled: enabled, WindowDays: 7,
				ThresholdM: 10, QualifiedRate: 0.5, IdleDays: 1, AssessmentDays: 90, EnabledAt: &old})
			repo := &usagePolicyMiddlewareRepo{usage: service.GroupUsagePolicyUsage{UserCreatedAt: old, LastUsedAt: &old}}
			svc, cfg := usagePolicyMiddlewareFixture(t, settings, repo, 0)
			r := gin.New()
			if google {
				r.Use(APIKeyAuthGoogle(svc, cfg))
			} else {
				r.Use(gin.HandlerFunc(NewAPIKeyAuthMiddleware(svc, nil, cfg)))
			}
			forwarded := false
			r.GET("/t", func(c *gin.Context) { forwarded = true; c.Status(http.StatusOK) })
			res := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/t", nil)
			req.Header.Set("Authorization", "Bearer usage-policy-test")
			r.ServeHTTP(res, req)
			require.Equal(t, http.StatusOK, res.Code, res.Body.String())
			require.True(t, forwarded)
			if !enabled {
				require.Zero(t, repo.calls, "disabled policy must not require usage storage")
			}
		}
	}
}

func TestGroupUsagePolicyMiddlewareDependencyFailureClosed(t *testing.T) {
	old := time.Now().UTC().Add(-time.Hour)
	for _, google := range []bool{false, true} {
		settings := &usagePolicyMiddlewareSettings{}
		settings.set(t, service.GroupUsagePolicyConfig{Enabled: true, WindowDays: 7,
			ThresholdM: 10, QualifiedRate: 0.5, IdleDays: 30, EnabledAt: &old})
		repo := &usagePolicyMiddlewareRepo{err: errors.New("usage database unavailable")}
		svc, cfg := usagePolicyMiddlewareFixture(t, settings, repo, 0)
		r := gin.New()
		if google {
			r.Use(APIKeyAuthGoogle(svc, cfg))
		} else {
			r.Use(gin.HandlerFunc(NewAPIKeyAuthMiddleware(svc, nil, cfg)))
		}
		forwarded := false
		paths := []string{"/t", "/v1/usage", "/v1/sub2api/billing", "/v1/images/tasks/task-1"}
		for _, path := range paths {
			r.GET(path, func(c *gin.Context) { forwarded = true; c.Status(http.StatusOK) })
		}
		for _, path := range paths {
			res := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.Header.Set("Authorization", "Bearer usage-policy-test")
			r.ServeHTTP(res, req)
			require.Equal(t, http.StatusInternalServerError, res.Code, path)
		}
		require.False(t, forwarded)
	}
}

func TestGroupUsagePolicyMiddlewareRechecksQueueAndWSTurn(t *testing.T) {
	old := time.Now().UTC().Add(-60 * 24 * time.Hour)
	for _, ws := range []bool{false, true} {
		settings := &usagePolicyMiddlewareSettings{}
		policy := service.GroupUsagePolicyConfig{Enabled: true, WindowDays: 7,
			ThresholdM: 10, QualifiedRate: 0.5, IdleDays: 1, EnabledAt: &old}
		settings.set(t, policy)
		now := time.Now().UTC()
		repo := &usagePolicyMiddlewareRepo{usage: service.GroupUsagePolicyUsage{UserCreatedAt: old, LastUsedAt: &now}}
		limit, path := 1, "/t"
		if ws {
			limit, path = 0, "/v1/responses"
		}
		svc, cfg := usagePolicyMiddlewareFixture(t, settings, repo, limit)
		r := gin.New()
		r.Use(gin.HandlerFunc(NewAPIKeyAuthMiddleware(svc, nil, cfg)))
		r.GET(path, func(c *gin.Context) {
			repo.usage.LastUsedAt = &old
			_, installed, err := service.NewConcurrencyService(nil).RevalidateAPIKeyQueueTurn(c.Request.Context())
			require.True(t, installed, "queued requests and unlimited WS must install revalidation")
			require.ErrorIs(t, err, service.ErrGroupUsageInactive)
			c.Status(http.StatusNoContent)
		})
		res := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer usage-policy-test")
		r.ServeHTTP(res, req)
		require.Equal(t, http.StatusNoContent, res.Code)
		require.GreaterOrEqual(t, repo.calls, 2, "revalidation must reload the user usage after ingress")
	}
}

func TestGroupUsagePolicyMiddlewareAllowsOwnedMetadataReads(t *testing.T) {
	old := time.Now().UTC().Add(-90 * 24 * time.Hour)
	for _, assessment := range []bool{false, true} {
		settings := &usagePolicyMiddlewareSettings{}
		policy := service.GroupUsagePolicyConfig{Enabled: true, WindowDays: 7,
			ThresholdM: 10, QualifiedRate: 0.5, IdleDays: 30, EnabledAt: &old}
		if assessment {
			policy.AssessmentDays, policy.IdleDays = 30, 0
		}
		settings.set(t, policy)
		repo := &usagePolicyMiddlewareRepo{usage: service.GroupUsagePolicyUsage{UserCreatedAt: old, LastUsedAt: &old}}
		svc, cfg := usagePolicyMiddlewareFixture(t, settings, repo, 0)
		r := gin.New()
		r.Use(gin.HandlerFunc(NewAPIKeyAuthMiddleware(svc, nil, cfg)))
		forwarded := 0
		read := func(c *gin.Context) { forwarded++; c.Status(http.StatusOK) }
		for _, path := range []string{"/v1/usage", "/v1/sub2api/billing", "/v1/images/tasks/task-1", "/images/tasks/task-1"} {
			r.GET(path, read)
		}
		r.POST("/v1/images/generations", read)
		for _, path := range []string{"/v1/usage", "/v1/sub2api/billing", "/v1/images/tasks/task-1", "/images/tasks/task-1"} {
			res := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.Header.Set("Authorization", "Bearer usage-policy-test")
			r.ServeHTTP(res, req)
			require.Equal(t, http.StatusOK, res.Code, path+res.Body.String())
		}
		require.Equal(t, 4, forwarded)
		res := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/v1/images/generations", nil)
		req.Header.Set("Authorization", "Bearer usage-policy-test")
		r.ServeHTTP(res, req)
		require.Equal(t, http.StatusForbidden, res.Code)
		require.Equal(t, 4, forwarded, "metadata exception must not permit generation")
		res = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodGet, "/v1/usage", nil)
		req.Header.Set("Authorization", "Bearer invalid-key")
		r.ServeHTTP(res, req)
		require.Equal(t, http.StatusUnauthorized, res.Code)
		require.Equal(t, 4, forwarded, "metadata exception must retain authentication")
	}
}
