package admin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type usagePolicyAdminStub struct{ service.AdminService }

func (usagePolicyAdminStub) GetGroup(_ context.Context, id int64) (*service.Group, error) {
	if id != 7 && id != 9 {
		return nil, service.ErrGroupNotFound
	}
	return &service.Group{ID: id, RateMultiplier: 1}, nil
}

func (usagePolicyAdminStub) GetUser(_ context.Context, id int64) (*service.User, error) {
	if id != 1 && id != 2 {
		return nil, service.ErrUserNotFound
	}
	user := &service.User{ID: id}
	if id == 2 {
		user.GroupRates = map[int64]float64{7: 0.2}
	}
	return user, nil
}

type usagePolicyGroupStub struct{ service.GroupRepository }

func (usagePolicyGroupStub) GetByIDLite(ctx context.Context, id int64) (*service.Group, error) {
	return usagePolicyAdminStub{}.GetGroup(ctx, id)
}

type usagePolicyRateStub struct {
	service.UserGroupRateRepository
}

func (usagePolicyRateStub) GetByUserAndGroup(_ context.Context, userID, groupID int64) (*float64, error) {
	if userID == 2 && groupID == 7 {
		rate := 0.2
		return &rate, nil
	}
	return nil, nil
}

type usagePolicyRepoStub struct {
	usage           service.GroupUsagePolicyUsage
	backfills       int
	restores        int
	lastUser        int64
	lastGroup       int64
	backfillErr     error
	usageErr        error
	restoreErr      error
	assessmentErr   error
	assessmentCalls int
	overrides       map[[2]int64]*int
}

func (s *usagePolicyRepoStub) Usage(_ context.Context, userID, groupID int64, _ time.Time) (service.GroupUsagePolicyUsage, error) {
	s.lastUser, s.lastGroup = userID, groupID
	usage := s.usage
	if days, ok := s.overrides[[2]int64{userID, groupID}]; ok {
		usage.AssessmentDays = days
	}
	return usage, s.usageErr
}

func (s *usagePolicyRepoStub) Restore(_ context.Context, userID, groupID int64, at time.Time) error {
	if s.restoreErr != nil {
		return s.restoreErr
	}
	s.restores++
	s.lastUser, s.lastGroup = userID, groupID
	s.usage.RestoredAt = &at
	s.usage.AssessedDeadline, s.usage.AssessmentPassed = nil, nil
	return nil
}

func (s *usagePolicyRepoStub) WindowTokens(_ context.Context, _, _ int64, _, _ time.Time) (int64, error) {
	return s.usage.Tokens, nil
}

func (s *usagePolicyRepoStub) SaveAssessment(_ context.Context, _, _ int64, deadline time.Time, passed bool) error {
	s.usage.AssessedDeadline, s.usage.AssessmentPassed = &deadline, &passed
	return nil
}

func (s *usagePolicyRepoStub) SetAssessmentDays(_ context.Context, userID, groupID int64, days *int) error {
	if s.assessmentErr != nil {
		return s.assessmentErr
	}
	if s.overrides == nil {
		s.overrides = make(map[[2]int64]*int)
	}
	s.overrides[[2]int64{userID, groupID}] = days
	s.assessmentCalls++
	s.lastUser, s.lastGroup = userID, groupID
	s.usage.AssessedDeadline, s.usage.AssessmentPassed = nil, nil
	return nil
}

func (s *usagePolicyRepoStub) Backfill(_ context.Context, _ int64, _ time.Time) error {
	s.backfills++
	return s.backfillErr
}

func usagePolicyRouter(s *usagePolicyRepoStub, simple bool) (*gin.Engine, *groupProtectionSettings) {
	gin.SetMode(gin.TestMode)
	settings := &groupProtectionSettings{values: map[string]string{}}
	policy := service.NewGroupUsagePolicyService(settings, usagePolicyGroupStub{}, s, usagePolicyRateStub{})
	cfg := &config.Config{}
	if simple {
		cfg.RunMode = config.RunModeSimple
	}
	h := NewGroupHandlerWithConfig(usagePolicyAdminStub{}, nil, nil, cfg)
	h.SetGroupUsagePolicyService(policy)
	r := gin.New()
	r.GET("/groups/:id/usage-policy", h.GetUsagePolicy)
	r.PUT("/groups/:id/usage-policy", h.SaveUsagePolicy)
	r.GET("/groups/:id/usage-policy/users/:user_id", h.GetUsagePolicyUser)
	r.PUT("/groups/:id/usage-policy/users/:user_id", h.SetUsagePolicyUserAssessment)
	r.POST("/groups/:id/usage-policy/restore", h.RestoreUsagePolicyUser)
	return r, settings
}

func TestGroupUsagePolicyConfigHTTP(t *testing.T) {
	repo := &usagePolicyRepoStub{}
	r, settings := usagePolicyRouter(repo, false)
	res := serveGroupRequest(r, http.MethodGet, "/groups/7/usage-policy", "")
	require.Equal(t, http.StatusOK, res.Code)
	require.Contains(t, res.Body.String(), `"enabled":false`)
	require.Contains(t, res.Body.String(), `"window_days":30`)
	body := `{"enabled":true,"window_days":7,"threshold_m":10,"qualified_rate":0,"idle_days":0,"assessment_days":0}`
	res = serveGroupRequest(r, http.MethodPut, "/groups/7/usage-policy", body)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.Equal(t, 1, repo.backfills)
	require.Contains(t, res.Body.String(), `"qualified_rate":0`)
	res = serveGroupRequest(r, http.MethodGet, "/groups/7/usage-policy", "")
	require.Contains(t, res.Body.String(), `"enabled":true`)
	require.Contains(t, res.Body.String(), `"window_days":7`)
	require.Contains(t, res.Body.String(), `"enabled_at":`)
	res = serveGroupRequest(r, http.MethodGet, "/groups/9/usage-policy", "")
	require.Contains(t, res.Body.String(), `"enabled":false`, "configuration must be group scoped")
	body = `{"enabled":false,"window_days":7,"threshold_m":10,"qualified_rate":0,"idle_days":0,"assessment_days":0}`
	res = serveGroupRequest(r, http.MethodPut, "/groups/7/usage-policy", body)
	require.Equal(t, http.StatusOK, res.Code)
	require.Contains(t, settings.values["group_usage_policy:7"], `"enabled":false`)
	require.Equal(t, 1, repo.backfills, "disabling must not perform a backfill")
}

func TestGroupUsagePolicyRejectsIncompleteAndInvalidHTTP(t *testing.T) {
	r, _ := usagePolicyRouter(&usagePolicyRepoStub{}, false)
	for _, body := range []string{
		`{}`, `null`, `{"enabled":false}`, `{"enabled":null,"window_days":7,"threshold_m":1,"qualified_rate":0.5,"idle_days":0,"assessment_days":0}`,
		`{"enabled":true,"window_days":0,"threshold_m":1,"qualified_rate":0.5,"idle_days":0,"assessment_days":0}`,
		`{"enabled":true,"window_days":366,"threshold_m":1,"qualified_rate":0.5,"idle_days":0,"assessment_days":0}`,
		`{"enabled":true,"window_days":1.5,"threshold_m":1,"qualified_rate":0.5,"idle_days":0,"assessment_days":0}`,
		`{"enabled":true,"window_days":7,"threshold_m":0,"qualified_rate":0.5,"idle_days":0,"assessment_days":0}`,
		`{"enabled":true,"window_days":7,"threshold_m":1,"qualified_rate":1.1,"idle_days":0,"assessment_days":0}`,
		`{"enabled":true,"window_days":7,"threshold_m":1,"qualified_rate":-1,"idle_days":0,"assessment_days":0}`,
		`{"enabled":true,"window_days":7,"threshold_m":1,"qualified_rate":0.5,"idle_days":-1,"assessment_days":0}`,
	} {
		res := serveGroupRequest(r, http.MethodPut, "/groups/7/usage-policy", body)
		require.Equal(t, http.StatusBadRequest, res.Code, body)
	}
	for _, body := range []string{`{}`, `null`, `{"user_id":null}`, `{"user_id":0}`, `{"user_id":-1}`, `{"user_id":"1"}`} {
		res := serveGroupRequest(r, http.MethodPost, "/groups/7/usage-policy/restore", body)
		require.Equal(t, http.StatusBadRequest, res.Code, body)
	}
}

func TestGroupUsagePolicyUserStateAndRestoreHTTP(t *testing.T) {
	now := time.Now().UTC()
	old := now.Add(-60 * 24 * time.Hour)
	repo := &usagePolicyRepoStub{usage: service.GroupUsagePolicyUsage{Tokens: 20_000_000, UserCreatedAt: old, LastUsedAt: &old}}
	r, settings := usagePolicyRouter(repo, false)
	cfg := service.GroupUsagePolicyConfig{Enabled: true, WindowDays: 7, ThresholdM: 10, QualifiedRate: 0.5, IdleDays: 30, EnabledAt: &old}
	raw, err := json.Marshal(cfg)
	require.NoError(t, err)
	settings.values["group_usage_policy:7"] = string(raw)
	res := serveGroupRequest(r, http.MethodGet, "/groups/7/usage-policy/users/1", "")
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.Contains(t, res.Body.String(), `"qualified":true`)
	require.Contains(t, res.Body.String(), `"hidden":true`)
	require.Contains(t, res.Body.String(), `"rate_multiplier":0.5`)
	res = serveGroupRequest(r, http.MethodGet, "/groups/7/usage-policy/users/2", "")
	require.Contains(t, res.Body.String(), `"rate_multiplier":0.2`, "a lower user override must not be raised")
	res = serveGroupRequest(r, http.MethodPost, "/groups/7/usage-policy/restore", `{"user_id":1}`)
	require.Equal(t, http.StatusOK, res.Code)
	require.Contains(t, res.Body.String(), `"restored":true`)
	require.Equal(t, int64(1), repo.lastUser)
	require.Equal(t, int64(7), repo.lastGroup)
	require.Equal(t, 1, repo.restores)
	res = serveGroupRequest(r, http.MethodGet, "/groups/7/usage-policy/users/1", "")
	require.Contains(t, res.Body.String(), `"hidden":false`)
	require.Contains(t, res.Body.String(), `"tokens":20000000`, "restore must preserve usage history")
}

func TestGroupUsagePolicyHTTPErrors(t *testing.T) {
	r, _ := usagePolicyRouter(&usagePolicyRepoStub{}, false)
	for _, path := range []string{"/groups/0/usage-policy", "/groups/bad/usage-policy", "/groups/7/usage-policy/users/0"} {
		res := serveGroupRequest(r, http.MethodGet, path, "")
		require.Equal(t, http.StatusBadRequest, res.Code, path)
	}
	for _, path := range []string{"/groups/8/usage-policy", "/groups/7/usage-policy/users/99"} {
		res := serveGroupRequest(r, http.MethodGet, path, "")
		require.Equal(t, http.StatusNotFound, res.Code, path)
	}
	res := serveGroupRequest(r, http.MethodPost, "/groups/7/usage-policy/restore", `{"user_id":99}`)
	require.Equal(t, http.StatusNotFound, res.Code)
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodGet, "/groups/7/usage-policy", ""},
		{http.MethodPut, "/groups/7/usage-policy", `{}`},
		{http.MethodGet, "/groups/7/usage-policy/users/1", ""},
		{http.MethodPost, "/groups/7/usage-policy/restore", `{"user_id":1}`},
	} {
		simple, _ := usagePolicyRouter(&usagePolicyRepoStub{}, true)
		res = serveGroupRequest(simple, tc.method, tc.path, tc.body)
		require.Equal(t, http.StatusForbidden, res.Code, tc.path)
	}
}

func TestGroupUsagePolicyHTTPBackfillFailureKeepsDisabled(t *testing.T) {
	repo := &usagePolicyRepoStub{backfillErr: errors.New("backfill unavailable")}
	r, settings := usagePolicyRouter(repo, false)
	res := serveGroupRequest(r, http.MethodPut, "/groups/7/usage-policy", `{"enabled":true,"window_days":7,"threshold_m":10,"qualified_rate":0.5,"idle_days":30,"assessment_days":0}`)
	require.Equal(t, http.StatusInternalServerError, res.Code)
	require.Empty(t, settings.values)
}

func TestGroupUsagePolicyHTTPDependenciesUnavailable(t *testing.T) {
	h := NewGroupHandlerWithConfig(usagePolicyAdminStub{}, nil, nil, &config.Config{})
	r := gin.New()
	r.GET("/groups/:id/usage-policy", h.GetUsagePolicy)
	res := serveGroupRequest(r, http.MethodGet, "/groups/7/usage-policy", "")
	require.Equal(t, http.StatusServiceUnavailable, res.Code)

	failure := errors.New("usage unavailable")
	repo := &usagePolicyRepoStub{usageErr: failure, restoreErr: failure}
	r, settings := usagePolicyRouter(repo, false)
	old := time.Now().Add(-24 * time.Hour)
	raw, err := json.Marshal(service.GroupUsagePolicyConfig{
		Enabled: true, WindowDays: 7, ThresholdM: 10, QualifiedRate: 0.5, IdleDays: 30, EnabledAt: &old,
	})
	require.NoError(t, err)
	settings.values["group_usage_policy:7"] = string(raw)
	res = serveGroupRequest(r, http.MethodGet, "/groups/7/usage-policy/users/1", "")
	require.Equal(t, http.StatusInternalServerError, res.Code)
	res = serveGroupRequest(r, http.MethodPost, "/groups/7/usage-policy/restore", `{"user_id":1}`)
	require.Equal(t, http.StatusInternalServerError, res.Code)
	require.Zero(t, repo.restores)
}
