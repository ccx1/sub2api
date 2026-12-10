package admin

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestGroupUsagePolicyAssessmentConfigHTTP(t *testing.T) {
	r, _ := usagePolicyRouter(&usagePolicyRepoStub{}, false)
	configPrefix := `{"enabled":true,"window_days":7,"threshold_m":10,"qualified_rate":0.5,"idle_days":0`
	for _, tail := range []string{`}`, `,"assessment_days":null}`, `,"assessment_days":-1}`,
		`,"assessment_days":3651}`, `,"assessment_days":1.5}`, `,"assessment_days":"30"}`} {
		res := serveGroupRequest(r, http.MethodPut, "/groups/7/usage-policy", configPrefix+tail)
		require.Equal(t, http.StatusBadRequest, res.Code, tail)
	}
	for _, days := range []string{"0", "30", "3650"} {
		res := serveGroupRequest(r, http.MethodPut, "/groups/7/usage-policy", configPrefix+`,"assessment_days":`+days+`}`)
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		require.Contains(t, res.Body.String(), `"assessment_days":`+days)
	}
}

func TestGroupUsagePolicyUserAssessmentOverrideHTTP(t *testing.T) {
	old := time.Now().UTC().Add(-60 * 24 * time.Hour)
	repo := &usagePolicyRepoStub{usage: service.GroupUsagePolicyUsage{UserCreatedAt: old}}
	r, settings := usagePolicyRouter(repo, false)
	raw, err := json.Marshal(service.GroupUsagePolicyConfig{Enabled: true, WindowDays: 7,
		ThresholdM: 10, QualifiedRate: 0.5, IdleDays: 0, AssessmentDays: 90, EnabledAt: &old})
	require.NoError(t, err)
	settings.values["group_usage_policy:7"] = string(raw)
	for _, tc := range []struct {
		body     string
		days     int
		inPeriod bool
	}{
		{body: `{"assessment_days":0}`, days: 0},
		{body: `{"assessment_days":120}`, days: 120, inPeriod: true},
		{body: `{"assessment_days":null}`, days: 90, inPeriod: true},
	} {
		res := serveGroupRequest(r, http.MethodPut, "/groups/7/usage-policy/users/1", tc.body)
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		var decoded struct {
			Data service.GroupUsagePolicyState `json:"data"`
		}
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &decoded))
		require.Equal(t, tc.days, decoded.Data.AssessmentDays)
		require.Equal(t, tc.inPeriod, decoded.Data.InAssessment)
		require.WithinDuration(t, old, decoded.Data.GraceStartedAt, time.Millisecond,
			"changing an override must not restart grace")
		if tc.body == `{"assessment_days":null}` {
			require.Nil(t, decoded.Data.AssessmentOverrideDays)
		} else {
			require.NotNil(t, decoded.Data.AssessmentOverrideDays)
			require.Equal(t, tc.days, *decoded.Data.AssessmentOverrideDays)
		}
		res = serveGroupRequest(r, http.MethodGet, "/groups/7/usage-policy/users/2", "")
		require.Equal(t, http.StatusOK, res.Code)
		require.Contains(t, res.Body.String(), `"assessment_days":90`, "other users keep the group duration")
		require.Contains(t, res.Body.String(), `"assessment_override_days":null`)
	}
	require.Equal(t, 3, repo.assessmentCalls)
	require.Zero(t, repo.restores, "saving assessment override must not invoke restore")
	require.NotContains(t, repo.overrides, [2]int64{1, 9}, "other groups must remain unchanged")
}

func TestGroupUsagePolicyUserAssessmentRejectsInvalidHTTP(t *testing.T) {
	repo := &usagePolicyRepoStub{}
	r, _ := usagePolicyRouter(repo, false)
	for _, body := range []string{`{}`, `null`, `{"assessment_days":-1}`, `{"assessment_days":3651}`,
		`{"assessment_days":1.5}`, `{"assessment_days":"30"}`, `{"assessment_days":true}`} {
		res := serveGroupRequest(r, http.MethodPut, "/groups/7/usage-policy/users/1", body)
		require.Equal(t, http.StatusBadRequest, res.Code, body)
	}
	for _, tc := range []struct {
		path string
		code int
	}{
		{path: "/groups/7/usage-policy/users/0", code: http.StatusBadRequest},
		{path: "/groups/7/usage-policy/users/99", code: http.StatusNotFound},
		{path: "/groups/8/usage-policy/users/1", code: http.StatusNotFound},
	} {
		res := serveGroupRequest(r, http.MethodPut, tc.path, `{"assessment_days":30}`)
		require.Equal(t, tc.code, res.Code, tc.path)
	}
	require.Zero(t, repo.assessmentCalls)
	simple, _ := usagePolicyRouter(&usagePolicyRepoStub{}, true)
	res := serveGroupRequest(simple, http.MethodPut, "/groups/7/usage-policy/users/1", `{"assessment_days":30}`)
	require.Equal(t, http.StatusForbidden, res.Code)
}

func TestGroupUsagePolicyUserAssessmentSaveFailureHTTP(t *testing.T) {
	repo := &usagePolicyRepoStub{assessmentErr: errors.New("assessment storage unavailable")}
	r, _ := usagePolicyRouter(repo, false)
	res := serveGroupRequest(r, http.MethodPut, "/groups/7/usage-policy/users/1", `{"assessment_days":30}`)
	require.Equal(t, http.StatusInternalServerError, res.Code)
	require.Zero(t, repo.assessmentCalls)
}

func TestGroupUsagePolicyDisabledUserAssessmentOverrideHTTP(t *testing.T) {
	repo := &usagePolicyRepoStub{usage: service.GroupUsagePolicyUsage{Tokens: 12_000_000}}
	r, _ := usagePolicyRouter(repo, false)
	for _, tc := range []struct {
		body string
		days int
	}{
		{body: `{"assessment_days":15}`, days: 15},
		{body: `{"assessment_days":0}`, days: 0},
		{body: `{"assessment_days":null}`, days: 30},
	} {
		res := serveGroupRequest(r, http.MethodPut, "/groups/7/usage-policy/users/1", tc.body)
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		res = serveGroupRequest(r, http.MethodGet, "/groups/7/usage-policy/users/1", "")
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		var decoded struct {
			Data service.GroupUsagePolicyState `json:"data"`
		}
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &decoded))
		require.Equal(t, tc.days, decoded.Data.AssessmentDays)
		require.EqualValues(t, 12_000_000, decoded.Data.Tokens)
		require.Equal(t, float64(1), decoded.Data.RateMultiplier)
		require.False(t, decoded.Data.Hidden)
		require.False(t, decoded.Data.Qualified)
		if tc.body == `{"assessment_days":null}` {
			require.Nil(t, decoded.Data.AssessmentOverrideDays)
		} else {
			require.Equal(t, &tc.days, decoded.Data.AssessmentOverrideDays)
		}
	}
}
